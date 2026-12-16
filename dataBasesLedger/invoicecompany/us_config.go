package invoicecompany

import (
	"fmt"
	"strings"
	"time"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
)

// USConfigS represents one row of public.tbl_inv_us_config: simple invoices
// without a tax authority (United States).
type USConfigS struct {
	CompanyID     string    `json:"companyId"`
	TaxName       string    `json:"taxName"`
	TaxRate       float64   `json:"taxRate"` // percent, e.g. 7.25
	InvoicePrefix string    `json:"invoicePrefix"`
	CreatedAt     time.Time `json:"createdAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

// Select loads the US configuration. Returns sql.ErrNoRows (wrapped) when it
// was never saved.
func (u *USConfigS) Select() error {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return fmt.Errorf("database connection error: %w", err)
	}
	companyID := strings.TrimSpace(u.CompanyID)
	if companyID == "" {
		return fmt.Errorf("companyId is required")
	}

	err = db.QueryRow(`
		SELECT company_id, tax_name, tax_rate::float8, invoice_prefix, created_at, updated_at
		FROM public.tbl_inv_us_config
		WHERE company_id = $1
	`, companyID).Scan(
		&u.CompanyID,
		&u.TaxName,
		&u.TaxRate,
		&u.InvoicePrefix,
		&u.CreatedAt,
		&u.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("failed to select US configuration: %w", err)
	}
	return nil
}

// Upsert creates or updates the US configuration.
func (u *USConfigS) Upsert(exec dbmanager.Executor) error {
	err := exec.QueryRow(`
		INSERT INTO public.tbl_inv_us_config (company_id, tax_name, tax_rate, invoice_prefix)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (company_id) DO UPDATE SET
			tax_name       = EXCLUDED.tax_name,
			tax_rate       = EXCLUDED.tax_rate,
			invoice_prefix = EXCLUDED.invoice_prefix,
			updated_at     = now()
		RETURNING created_at, updated_at
	`, u.CompanyID, u.TaxName, u.TaxRate, u.InvoicePrefix).Scan(&u.CreatedAt, &u.UpdatedAt)
	if err != nil {
		return fmt.Errorf("failed to save US configuration: %w", err)
	}
	return nil
}
