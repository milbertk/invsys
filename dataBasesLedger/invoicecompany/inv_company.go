package invoicecompany

import (
	"database/sql"
	"fmt"
	"strings"
	"time"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
)

// InvCompanyS represents one row of public.tbl_inv_company (invsys #1): the
// COPY of the usersAK company, plus the invoicing country.
type InvCompanyS struct {
	CompanyID            string    `json:"companyId"`
	CompanyName          string    `json:"companyName"`
	LegalName            *string   `json:"legalName,omitempty"`
	IdentificationType   *string   `json:"identificationType,omitempty"`
	IdentificationNumber *string   `json:"identificationNumber,omitempty"`
	Email                *string   `json:"email,omitempty"`
	Phone                *string   `json:"phone,omitempty"`
	CountryCode          *string   `json:"countryCode,omitempty"`
	InvoicingCountry     *string   `json:"invoicingCountry,omitempty"` // CR | US
	HaciendaEnabled      bool      `json:"haciendaEnabled"`
	LegalRepresentative  *string   `json:"legalRepresentative,omitempty"` // invsys #5
	Active               bool      `json:"active"`
	CopiedAt             time.Time `json:"copiedAt"`
	CreatedAt            time.Time `json:"createdAt"`
	UpdatedAt            time.Time `json:"updatedAt"`
}

const companyColumns = `
	company_id,
	company_name,
	legal_name,
	identification_type,
	identification_number,
	email,
	phone,
	country_code,
	invoicing_country,
	hacienda_enabled,
	legal_representative,
	active,
	copied_at,
	created_at,
	updated_at
`

// Select loads the company copy by company_id. Returns sql.ErrNoRows
// (wrapped) when the company has not turned on invoicing yet.
func (c *InvCompanyS) Select() error {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return fmt.Errorf("database connection error: %w", err)
	}
	companyID := strings.TrimSpace(c.CompanyID)
	if companyID == "" {
		return fmt.Errorf("companyId is required")
	}

	err = db.QueryRow(`
		SELECT `+companyColumns+`
		FROM public.tbl_inv_company
		WHERE company_id = $1
	`, companyID).Scan(
		&c.CompanyID,
		&c.CompanyName,
		&c.LegalName,
		&c.IdentificationType,
		&c.IdentificationNumber,
		&c.Email,
		&c.Phone,
		&c.CountryCode,
		&c.InvoicingCountry,
		&c.HaciendaEnabled,
		&c.LegalRepresentative,
		&c.Active,
		&c.CopiedAt,
		&c.CreatedAt,
		&c.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("failed to select invoicing company: %w", err)
	}
	return nil
}

// UpsertCopy creates the copy or refreshes the copied fields (name,
// identification, contact). It never changes the invoicing country.
func (c *InvCompanyS) UpsertCopy(exec dbmanager.Executor) error {
	err := exec.QueryRow(`
		INSERT INTO public.tbl_inv_company (
			company_id,
			company_name,
			legal_name,
			identification_type,
			identification_number,
			email,
			phone,
			country_code
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		ON CONFLICT (company_id) DO UPDATE SET
			company_name          = EXCLUDED.company_name,
			legal_name            = EXCLUDED.legal_name,
			identification_type   = EXCLUDED.identification_type,
			identification_number = EXCLUDED.identification_number,
			email                 = EXCLUDED.email,
			phone                 = EXCLUDED.phone,
			country_code          = EXCLUDED.country_code,
			updated_at            = now()
		RETURNING invoicing_country, hacienda_enabled, active, copied_at, created_at, updated_at
	`,
		c.CompanyID,
		c.CompanyName,
		c.LegalName,
		c.IdentificationType,
		c.IdentificationNumber,
		c.Email,
		c.Phone,
		c.CountryCode,
	).Scan(
		&c.InvoicingCountry,
		&c.HaciendaEnabled,
		&c.Active,
		&c.CopiedAt,
		&c.CreatedAt,
		&c.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("failed to save invoicing company copy: %w", err)
	}
	return nil
}

// UpdateCountry sets the invoicing country (CR | US) and the Hacienda switch.
func UpdateCountry(exec dbmanager.Executor, companyID, country string, haciendaEnabled bool) error {
	result, err := exec.Exec(`
		UPDATE public.tbl_inv_company
		SET invoicing_country = $2,
		    hacienda_enabled  = $3,
		    updated_at        = now()
		WHERE company_id = $1
	`, strings.TrimSpace(companyID), country, haciendaEnabled)
	if err != nil {
		return fmt.Errorf("failed to update invoicing country: %w", err)
	}
	if rows, _ := result.RowsAffected(); rows == 0 {
		return fmt.Errorf("failed to update invoicing country: %w", sql.ErrNoRows)
	}
	return nil
}

// UpdateCompanyProfile saves the company configuration of a Costa Rica
// company (invsys #5): country CR, billing mode (haciendaEnabled = electronic
// invoices; false = invoices without Hacienda) and the legal representative.
func UpdateCompanyProfile(exec dbmanager.Executor, companyID string, haciendaEnabled bool, legalRepresentative *string) error {
	result, err := exec.Exec(`
		UPDATE public.tbl_inv_company
		SET invoicing_country    = 'CR',
		    hacienda_enabled     = $2,
		    legal_representative = $3,
		    updated_at           = now()
		WHERE company_id = $1
	`, strings.TrimSpace(companyID), haciendaEnabled, legalRepresentative)
	if err != nil {
		return fmt.Errorf("failed to update company configuration: %w", err)
	}
	if rows, _ := result.RowsAffected(); rows == 0 {
		return fmt.Errorf("failed to update company configuration: %w", sql.ErrNoRows)
	}
	return nil
}

// What the point of sale does after a sale (tbl_inv_company.pos_ticket_output,
// sql/18, invsys #28).
const (
	PosTicketPrint80mm = "PRINT_80MM" // print the ticket on an 80 mm printer
	PosTicketPDFEmail  = "PDF_EMAIL"  // show the PDF; the customer gets the e-mail
)

// SelectPosTicketOutput returns the point of sale ticket output of the
// company; found=false when the company has no invoicing row.
func SelectPosTicketOutput(exec dbmanager.Executor, companyID string) (output string, found bool, err error) {
	err = exec.QueryRow(`
		SELECT pos_ticket_output FROM public.tbl_inv_company WHERE company_id = $1
	`, strings.TrimSpace(companyID)).Scan(&output)
	if err == sql.ErrNoRows {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("failed to read the point of sale settings: %w", err)
	}
	return output, true, nil
}

// UpdatePosTicketOutput saves the point of sale ticket output; false when
// the company has no invoicing row.
func UpdatePosTicketOutput(exec dbmanager.Executor, companyID, output string) (bool, error) {
	result, err := exec.Exec(`
		UPDATE public.tbl_inv_company SET pos_ticket_output = $2, updated_at = now() WHERE company_id = $1
	`, strings.TrimSpace(companyID), output)
	if err != nil {
		return false, fmt.Errorf("failed to save the point of sale settings: %w", err)
	}
	n, _ := result.RowsAffected()
	return n > 0, nil
}

// FiscalSettingsS is the VAT proportionality of the company (invsys #40, sql/25).
type FiscalSettingsS struct {
	ProportionalityPercent *float64 `json:"proportionalityPercent"` // default % of condition 05
	ProportionalityYear    *int     `json:"proportionalityYear"`
}

// SelectFiscalSettings returns the fiscal settings; found = false when the
// company has no invoicing row.
func SelectFiscalSettings(exec dbmanager.Executor, companyID string) (settings FiscalSettingsS, found bool, err error) {
	err = exec.QueryRow(`
		SELECT vat_proportionality_percent::float8, vat_proportionality_year FROM public.tbl_inv_company WHERE company_id = $1
	`, strings.TrimSpace(companyID)).Scan(&settings.ProportionalityPercent, &settings.ProportionalityYear)
	if err == sql.ErrNoRows {
		return FiscalSettingsS{}, false, nil
	}
	if err != nil {
		return FiscalSettingsS{}, false, fmt.Errorf("failed to read the fiscal settings: %w", err)
	}
	return settings, true, nil
}

// UpdateFiscalSettings saves the fiscal settings (percent: decimal text or
// nil); false when the company has no invoicing row.
func UpdateFiscalSettings(exec dbmanager.Executor, companyID string, percent *string, year *int) (bool, error) {
	result, err := exec.Exec(`
		UPDATE public.tbl_inv_company
		SET vat_proportionality_percent = $2::numeric(9,5), vat_proportionality_year = $3, updated_at = now()
		WHERE company_id = $1
	`, strings.TrimSpace(companyID), percent, year)
	if err != nil {
		return false, fmt.Errorf("failed to save the fiscal settings: %w", err)
	}
	n, _ := result.RowsAffected()
	return n > 0, nil
}
