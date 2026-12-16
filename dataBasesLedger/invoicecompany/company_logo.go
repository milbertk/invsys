package invoicecompany

import (
	"fmt"
	"strings"
	"time"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
)

// CompanyLogoS represents one row of public.tbl_inv_company_logo (invsys #5):
// the logo of the company (PNG or JPEG). Data is only sent by GET .../logo,
// never inside the setup JSON.
type CompanyLogoS struct {
	CompanyID   string    `json:"companyId"`
	ContentType string    `json:"contentType"`
	FileName    *string   `json:"fileName,omitempty"`
	Data        []byte    `json:"-"`
	SizeBytes   int       `json:"sizeBytes"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// Select loads the logo WITH its image. Returns sql.ErrNoRows (wrapped) when
// the company has no logo.
func (l *CompanyLogoS) Select() error {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return fmt.Errorf("database connection error: %w", err)
	}
	companyID := strings.TrimSpace(l.CompanyID)
	if companyID == "" {
		return fmt.Errorf("companyId is required")
	}
	err = db.QueryRow(`
		SELECT company_id, content_type, file_name, logo_data, size_bytes, created_at, updated_at
		FROM public.tbl_inv_company_logo
		WHERE company_id = $1
	`, companyID).Scan(&l.CompanyID, &l.ContentType, &l.FileName, &l.Data, &l.SizeBytes, &l.CreatedAt, &l.UpdatedAt)
	if err != nil {
		return fmt.Errorf("failed to select company logo: %w", err)
	}
	return nil
}

// SelectInfo loads the logo WITHOUT the image (for the setup screen).
// Returns sql.ErrNoRows (wrapped) when the company has no logo.
func (l *CompanyLogoS) SelectInfo() error {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return fmt.Errorf("database connection error: %w", err)
	}
	companyID := strings.TrimSpace(l.CompanyID)
	if companyID == "" {
		return fmt.Errorf("companyId is required")
	}
	err = db.QueryRow(`
		SELECT company_id, content_type, file_name, size_bytes, created_at, updated_at
		FROM public.tbl_inv_company_logo
		WHERE company_id = $1
	`, companyID).Scan(&l.CompanyID, &l.ContentType, &l.FileName, &l.SizeBytes, &l.CreatedAt, &l.UpdatedAt)
	if err != nil {
		return fmt.Errorf("failed to select company logo: %w", err)
	}
	return nil
}

// Upsert saves (or replaces) the logo of the company.
func (l *CompanyLogoS) Upsert(exec dbmanager.Executor) error {
	l.SizeBytes = len(l.Data)
	err := exec.QueryRow(`
		INSERT INTO public.tbl_inv_company_logo (company_id, content_type, file_name, logo_data, size_bytes)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (company_id) DO UPDATE SET
			content_type = EXCLUDED.content_type,
			file_name    = EXCLUDED.file_name,
			logo_data    = EXCLUDED.logo_data,
			size_bytes   = EXCLUDED.size_bytes,
			updated_at   = now()
		RETURNING created_at, updated_at
	`, strings.TrimSpace(l.CompanyID), l.ContentType, l.FileName, l.Data, l.SizeBytes).Scan(&l.CreatedAt, &l.UpdatedAt)
	if err != nil {
		return fmt.Errorf("failed to save company logo: %w", err)
	}
	return nil
}

// DeleteLogo removes the logo of the company. removed=false when there was none.
func DeleteLogo(exec dbmanager.Executor, companyID string) (removed bool, err error) {
	result, err := exec.Exec(`
		DELETE FROM public.tbl_inv_company_logo
		WHERE company_id = $1
	`, strings.TrimSpace(companyID))
	if err != nil {
		return false, fmt.Errorf("failed to remove company logo: %w", err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("failed to remove company logo: %w", err)
	}
	return rows > 0, nil
}
