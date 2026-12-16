package invoicebrand

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
)

// Brands of one company (invsys #44, 2026-12-09). Tables in
// sql/28_migration_brands.sql.
//
// One legal identification number invoices from one company of Aleph
// Invoicing; its other brands are trade names of that company with their own
// logo, e-mail and phone. Brands are never deleted (old documents keep
// them): they are turned off.

// ErrDuplicateName: the company already has a brand with that name.
var ErrDuplicateName = errors.New("duplicate brand name")

type scanner interface {
	Scan(dest ...any) error
}

// BrandS represents one row of public.tbl_inv_brand.
type BrandS struct {
	BrandID   int64     `json:"brandId"`
	CompanyID string    `json:"-"`
	Name      string    `json:"name"`
	Email     *string   `json:"email"`
	Phone     *string   `json:"phone"`
	LogoID    *int64    `json:"logoId"`
	Active    bool      `json:"active"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
	// invsys #46: the economic activity of the brand (nil = the default
	// activity of the company).
	ActivityCode *string `json:"activityCode"`
}

const brandColumns = `brand_id, company_id, name, email, phone, logo_id, active, created_at, updated_at, activity_code`

func scanBrand(row scanner, b *BrandS) error {
	return row.Scan(&b.BrandID, &b.CompanyID, &b.Name, &b.Email, &b.Phone, &b.LogoID, &b.Active, &b.CreatedAt, &b.UpdatedAt,
		&b.ActivityCode)
}

// SelectBrands returns the brands of the company ordered by name.
func SelectBrands(exec dbmanager.Executor, companyID string) ([]BrandS, error) {
	rows, err := exec.Query(`
		SELECT `+brandColumns+`
		FROM public.tbl_inv_brand
		WHERE company_id = $1
		ORDER BY lower(name), brand_id
		LIMIT 500
	`, strings.TrimSpace(companyID))
	if err != nil {
		return nil, fmt.Errorf("failed to select brands: %w", err)
	}
	defer rows.Close()
	list := []BrandS{}
	for rows.Next() {
		var b BrandS
		if err := scanBrand(rows, &b); err != nil {
			return nil, fmt.Errorf("failed to read brand: %w", err)
		}
		list = append(list, b)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read brands: %w", err)
	}
	return list, nil
}

// Select loads one brand of the company (BrandID + CompanyID); sql.ErrNoRows
// (wrapped) when it does not exist there.
func (b *BrandS) Select(exec dbmanager.Executor) error {
	if err := scanBrand(exec.QueryRow(`
		SELECT `+brandColumns+`
		FROM public.tbl_inv_brand
		WHERE brand_id = $1 AND company_id = $2
	`, b.BrandID, strings.TrimSpace(b.CompanyID)), b); err != nil {
		return fmt.Errorf("failed to select brand: %w", err)
	}
	return nil
}

// Insert creates the brand; ErrDuplicateName when the name is taken.
func (b *BrandS) Insert(exec dbmanager.Executor) error {
	err := scanBrand(exec.QueryRow(`
		INSERT INTO public.tbl_inv_brand (company_id, name, email, phone, active, activity_code)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING `+brandColumns,
		strings.TrimSpace(b.CompanyID), b.Name, b.Email, b.Phone, b.Active, b.ActivityCode,
	), b)
	if err != nil && strings.Contains(err.Error(), "ux_inv_brand_name") {
		return ErrDuplicateName
	}
	if err != nil {
		return fmt.Errorf("failed to insert brand: %w", err)
	}
	return nil
}

// Update saves name, e-mail, phone and active (BrandID + CompanyID);
// sql.ErrNoRows (wrapped) when it does not exist; ErrDuplicateName when the
// new name is taken. The logo changes with SetLogo / ClearLogo.
func (b *BrandS) Update(exec dbmanager.Executor) error {
	err := scanBrand(exec.QueryRow(`
		UPDATE public.tbl_inv_brand SET
			name = $3, email = $4, phone = $5, active = $6, activity_code = $7, updated_at = now()
		WHERE brand_id = $1 AND company_id = $2
		RETURNING `+brandColumns,
		b.BrandID, strings.TrimSpace(b.CompanyID), b.Name, b.Email, b.Phone, b.Active, b.ActivityCode,
	), b)
	if err != nil && strings.Contains(err.Error(), "ux_inv_brand_name") {
		return ErrDuplicateName
	}
	if err != nil {
		return fmt.Errorf("failed to update brand: %w", err)
	}
	return nil
}

// ClearLogo makes the brand use the company logo again (its old logos stay
// for the documents that used them).
func ClearLogo(exec dbmanager.Executor, companyID string, brandID int64) error {
	_, err := exec.Exec(`
		UPDATE public.tbl_inv_brand SET logo_id = NULL, updated_at = now()
		WHERE brand_id = $1 AND company_id = $2
	`, brandID, strings.TrimSpace(companyID))
	if err != nil {
		return fmt.Errorf("failed to remove the brand logo: %w", err)
	}
	return nil
}

// LogoS represents one row of public.tbl_inv_brand_logo. A new logo is a new
// row, so a document keeps the logo it was issued with.
type LogoS struct {
	LogoID      int64     `json:"logoId"`
	CompanyID   string    `json:"-"`
	BrandID     int64     `json:"brandId"`
	ContentType string    `json:"contentType"`
	FileName    *string   `json:"fileName,omitempty"`
	Data        []byte    `json:"-"`
	SizeBytes   int       `json:"sizeBytes"`
	CreatedAt   time.Time `json:"createdAt"`
	// invsys #45: a logo uploaded to Firebase Storage (NULL = uploaded to
	// invsys directly). Data is always the copy the documents print.
	StoragePath *string `json:"storagePath,omitempty"`
	LogoURL     *string `json:"-"` // the download URL has a token: never sent back
}

// InsertLogo saves a new logo and makes it the current logo of the brand.
func (l *LogoS) InsertLogo(exec dbmanager.Executor) error {
	l.SizeBytes = len(l.Data)
	err := exec.QueryRow(`
		INSERT INTO public.tbl_inv_brand_logo (company_id, brand_id, content_type, file_name, logo_data, size_bytes,
			storage_path, logo_url)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		RETURNING logo_id, created_at
	`, strings.TrimSpace(l.CompanyID), l.BrandID, l.ContentType, l.FileName, l.Data, l.SizeBytes,
		l.StoragePath, l.LogoURL).Scan(&l.LogoID, &l.CreatedAt)
	if err != nil {
		return fmt.Errorf("failed to insert brand logo: %w", err)
	}
	result, err := exec.Exec(`
		UPDATE public.tbl_inv_brand SET logo_id = $3, updated_at = now()
		WHERE brand_id = $1 AND company_id = $2
	`, l.BrandID, strings.TrimSpace(l.CompanyID), l.LogoID)
	if err != nil {
		return fmt.Errorf("failed to set brand logo: %w", err)
	}
	if n, _ := result.RowsAffected(); n == 0 {
		return fmt.Errorf("failed to set brand logo: %w", sql.ErrNoRows)
	}
	return nil
}

// SelectLogo loads one logo of the company WITH its image (also an old logo
// of a brand: a document prints the logo it was issued with); sql.ErrNoRows
// (wrapped) when it does not exist there.
func SelectLogo(exec dbmanager.Executor, companyID string, logoID int64) (*LogoS, error) {
	l := &LogoS{}
	err := exec.QueryRow(`
		SELECT logo_id, company_id, brand_id, content_type, file_name, logo_data, size_bytes, created_at,
			storage_path, logo_url
		FROM public.tbl_inv_brand_logo
		WHERE logo_id = $1 AND company_id = $2
	`, logoID, strings.TrimSpace(companyID)).Scan(&l.LogoID, &l.CompanyID, &l.BrandID, &l.ContentType,
		&l.FileName, &l.Data, &l.SizeBytes, &l.CreatedAt, &l.StoragePath, &l.LogoURL)
	if err != nil {
		return nil, fmt.Errorf("failed to select brand logo: %w", err)
	}
	return l, nil
}

// SelectMultiBrand tells if the company uses brands
// (tbl_inv_company.multi_brand). false when the company does not exist.
func SelectMultiBrand(exec dbmanager.Executor, companyID string) (bool, error) {
	var value bool
	err := exec.QueryRow(`
		SELECT multi_brand FROM public.tbl_inv_company WHERE company_id = $1
	`, strings.TrimSpace(companyID)).Scan(&value)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("failed to read the brand settings: %w", err)
	}
	return value, nil
}

// UpdateMultiBrand saves the switch; false when the company does not exist.
func UpdateMultiBrand(exec dbmanager.Executor, companyID string, value bool) (bool, error) {
	result, err := exec.Exec(`
		UPDATE public.tbl_inv_company SET multi_brand = $2 WHERE company_id = $1
	`, strings.TrimSpace(companyID), value)
	if err != nil {
		return false, fmt.Errorf("failed to save the brand settings: %w", err)
	}
	n, _ := result.RowsAffected()
	return n > 0, nil
}

// BranchBrandS is the default brand of one branch.
type BranchBrandS struct {
	BranchID   int64  `json:"branchId"`
	BranchCode string `json:"branchCode"`
	Name       string `json:"name"`
	Status     string `json:"status"`
	BrandID    *int64 `json:"brandId"`
}

// SelectBranchBrands returns the branches of the company with their default
// brand, ordered by code.
func SelectBranchBrands(exec dbmanager.Executor, companyID string) ([]BranchBrandS, error) {
	rows, err := exec.Query(`
		SELECT branch_id, branch_code, name, status, brand_id
		FROM public.tbl_inv_branch
		WHERE company_id = $1
		ORDER BY branch_code
		LIMIT 1000
	`, strings.TrimSpace(companyID))
	if err != nil {
		return nil, fmt.Errorf("failed to select the branches: %w", err)
	}
	defer rows.Close()
	list := []BranchBrandS{}
	for rows.Next() {
		var b BranchBrandS
		if err := rows.Scan(&b.BranchID, &b.BranchCode, &b.Name, &b.Status, &b.BrandID); err != nil {
			return nil, fmt.Errorf("failed to read branch: %w", err)
		}
		list = append(list, b)
	}
	return list, rows.Err()
}

// UpdateBranchBrand sets (or clears with nil) the default brand of a branch;
// false when the branch is not of the company.
func UpdateBranchBrand(exec dbmanager.Executor, companyID string, branchID int64, brandID *int64) (bool, error) {
	result, err := exec.Exec(`
		UPDATE public.tbl_inv_branch SET brand_id = $3, updated_at = now()
		WHERE branch_id = $1 AND company_id = $2
	`, branchID, strings.TrimSpace(companyID), brandID)
	if err != nil {
		return false, fmt.Errorf("failed to save the brand of the branch: %w", err)
	}
	n, _ := result.RowsAffected()
	return n > 0, nil
}

// DefaultBrandOfRegister returns the default brand of the branch of a cash
// register (nil = none, or the register is not of the company).
func DefaultBrandOfRegister(exec dbmanager.Executor, companyID string, registerID int64) (*int64, error) {
	var brandID sql.NullInt64
	err := exec.QueryRow(`
		SELECT b.brand_id
		FROM public.tbl_inv_cash_register r
		JOIN public.tbl_inv_branch b ON b.branch_id = r.branch_id AND b.company_id = r.company_id
		WHERE r.cash_register_id = $1 AND r.company_id = $2
	`, registerID, strings.TrimSpace(companyID)).Scan(&brandID)
	if err == sql.ErrNoRows || (err == nil && !brandID.Valid) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to read the brand of the cash register: %w", err)
	}
	id := brandID.Int64
	return &id, nil
}

// BrandActivityS is an active brand with its own economic activity (invsys #46).
type BrandActivityS struct {
	Name         string
	ActivityCode string
}

// SelectActiveBrandActivities returns the active brands that use their own
// economic activity (invsys #46: an activity in use can not be removed).
func SelectActiveBrandActivities(exec dbmanager.Executor, companyID string) ([]BrandActivityS, error) {
	rows, err := exec.Query(`
		SELECT name, btrim(activity_code)
		FROM public.tbl_inv_brand
		WHERE company_id = $1 AND active AND activity_code IS NOT NULL
		ORDER BY lower(name)
	`, strings.TrimSpace(companyID))
	if err != nil {
		return nil, fmt.Errorf("failed to select the activities of the brands: %w", err)
	}
	defer rows.Close()
	list := []BrandActivityS{}
	for rows.Next() {
		var b BrandActivityS
		if err := rows.Scan(&b.Name, &b.ActivityCode); err != nil {
			return nil, fmt.Errorf("failed to read the activities of the brands: %w", err)
		}
		list = append(list, b)
	}
	return list, rows.Err()
}
