package invoicecompany

import (
	"fmt"
	"strings"
	"time"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
)

// HaciendaConfigS represents one row of public.tbl_inv_hacienda_config.
// The *Enc fields hold ENCRYPTED values ("v1:..."); they are never sent to
// the frontend (json:"-").
type HaciendaConfigS struct {
	CompanyID            string     `json:"companyId"`
	Environment          string     `json:"environment"`
	IdentificationType   string     `json:"identificationType"`
	IdentificationNumber string     `json:"identificationNumber"`
	LegalName            string     `json:"legalName"`
	CommercialName       *string    `json:"commercialName,omitempty"`
	BranchCode           string     `json:"branchCode"`
	TerminalCode         string     `json:"terminalCode"`
	ProvinceCode         string     `json:"provinceCode"`
	CantonCode           string     `json:"cantonCode"`
	DistrictCode         string     `json:"districtCode"`
	OtherAddress         string     `json:"otherAddress"`
	Email                string     `json:"email"`
	Phone                *string    `json:"phone,omitempty"`
	AtvUsername          *string    `json:"atvUsername,omitempty"`
	AtvPasswordEnc       *string    `json:"-"`
	P12FileEnc           *string    `json:"-"`
	P12PinEnc            *string    `json:"-"`
	P12FileName          *string    `json:"p12FileName,omitempty"`
	P12Subject           *string    `json:"p12Subject,omitempty"`
	P12ValidUntil        *time.Time `json:"p12ValidUntil,omitempty"`
	P12UploadedAt        *time.Time `json:"p12UploadedAt,omitempty"`
	CreatedAt            time.Time  `json:"createdAt"`
	UpdatedAt            time.Time  `json:"updatedAt"`
}

const haciendaColumns = `
	company_id,
	environment,
	identification_type,
	identification_number,
	legal_name,
	commercial_name,
	branch_code,
	terminal_code,
	province_code,
	canton_code,
	district_code,
	other_address,
	email,
	phone,
	atv_username,
	atv_password_enc,
	p12_file_enc,
	p12_pin_enc,
	p12_file_name,
	p12_subject,
	p12_valid_until,
	p12_uploaded_at,
	created_at,
	updated_at
`

// Select loads the Hacienda configuration of a company. Returns
// sql.ErrNoRows (wrapped) when it was never saved.
func (h *HaciendaConfigS) Select() error {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return fmt.Errorf("database connection error: %w", err)
	}
	companyID := strings.TrimSpace(h.CompanyID)
	if companyID == "" {
		return fmt.Errorf("companyId is required")
	}

	err = db.QueryRow(`
		SELECT `+haciendaColumns+`
		FROM public.tbl_inv_hacienda_config
		WHERE company_id = $1
	`, companyID).Scan(
		&h.CompanyID,
		&h.Environment,
		&h.IdentificationType,
		&h.IdentificationNumber,
		&h.LegalName,
		&h.CommercialName,
		&h.BranchCode,
		&h.TerminalCode,
		&h.ProvinceCode,
		&h.CantonCode,
		&h.DistrictCode,
		&h.OtherAddress,
		&h.Email,
		&h.Phone,
		&h.AtvUsername,
		&h.AtvPasswordEnc,
		&h.P12FileEnc,
		&h.P12PinEnc,
		&h.P12FileName,
		&h.P12Subject,
		&h.P12ValidUntil,
		&h.P12UploadedAt,
		&h.CreatedAt,
		&h.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("failed to select Hacienda configuration: %w", err)
	}
	return nil
}

// Upsert saves every column (the business layer keeps the stored secrets
// when the screen does not send new ones).
func (h *HaciendaConfigS) Upsert(exec dbmanager.Executor) error {
	err := exec.QueryRow(`
		INSERT INTO public.tbl_inv_hacienda_config (
			company_id, environment, identification_type, identification_number,
			legal_name, commercial_name, branch_code,
			terminal_code, province_code, canton_code, district_code,
			other_address, email, phone, atv_username,
			atv_password_enc, p12_file_enc, p12_pin_enc, p12_file_name,
			p12_subject, p12_valid_until, p12_uploaded_at
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11,
		        $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22)
		ON CONFLICT (company_id) DO UPDATE SET
			environment            = EXCLUDED.environment,
			identification_type    = EXCLUDED.identification_type,
			identification_number  = EXCLUDED.identification_number,
			legal_name             = EXCLUDED.legal_name,
			commercial_name        = EXCLUDED.commercial_name,
			branch_code            = EXCLUDED.branch_code,
			terminal_code          = EXCLUDED.terminal_code,
			province_code          = EXCLUDED.province_code,
			canton_code            = EXCLUDED.canton_code,
			district_code          = EXCLUDED.district_code,
			other_address          = EXCLUDED.other_address,
			email                  = EXCLUDED.email,
			phone                  = EXCLUDED.phone,
			atv_username           = EXCLUDED.atv_username,
			atv_password_enc       = EXCLUDED.atv_password_enc,
			p12_file_enc           = EXCLUDED.p12_file_enc,
			p12_pin_enc            = EXCLUDED.p12_pin_enc,
			p12_file_name          = EXCLUDED.p12_file_name,
			p12_subject            = EXCLUDED.p12_subject,
			p12_valid_until        = EXCLUDED.p12_valid_until,
			p12_uploaded_at        = EXCLUDED.p12_uploaded_at,
			updated_at             = now()
		RETURNING created_at, updated_at
	`,
		h.CompanyID, h.Environment, h.IdentificationType, h.IdentificationNumber,
		h.LegalName, h.CommercialName, h.BranchCode,
		h.TerminalCode, h.ProvinceCode, h.CantonCode, h.DistrictCode,
		h.OtherAddress, h.Email, h.Phone, h.AtvUsername,
		h.AtvPasswordEnc, h.P12FileEnc, h.P12PinEnc, h.P12FileName,
		h.P12Subject, h.P12ValidUntil, h.P12UploadedAt,
	).Scan(&h.CreatedAt, &h.UpdatedAt)
	if err != nil {
		return fmt.Errorf("failed to save Hacienda configuration: %w", err)
	}
	return nil
}

// ClearP12 removes the saved P12 key of a company (file, PIN, owner, expiry)
// (invsys #5). The other Hacienda data is kept. removed=false when there was
// no key to remove.
func ClearP12(exec dbmanager.Executor, companyID string) (removed bool, err error) {
	result, err := exec.Exec(`
		UPDATE public.tbl_inv_hacienda_config
		SET p12_file_enc    = NULL,
		    p12_pin_enc     = NULL,
		    p12_file_name   = NULL,
		    p12_subject     = NULL,
		    p12_valid_until = NULL,
		    p12_uploaded_at = NULL,
		    updated_at      = now()
		WHERE company_id = $1
		  AND (p12_file_enc IS NOT NULL OR p12_pin_enc IS NOT NULL)
	`, strings.TrimSpace(companyID))
	if err != nil {
		return false, fmt.Errorf("failed to remove the P12 key: %w", err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("failed to remove the P12 key: %w", err)
	}
	return rows > 0, nil
}

// OtherCompanyUsesIdentification tells whether another active company of
// Aleph Invoicing already has this identification number in its Costa Rica
// configuration (invsys #44). electronic = the company being saved sends
// documents to Hacienda: then any other company counts; otherwise only the
// ones that send documents to Hacienda (their consecutive numbers and keys
// would be repeated).
func OtherCompanyUsesIdentification(exec dbmanager.Executor, companyID, identification string, electronic bool) (bool, error) {
	var used bool
	err := exec.QueryRow(`
		SELECT EXISTS (
			SELECT 1
			FROM public.tbl_inv_hacienda_config h
			JOIN public.tbl_inv_company c ON c.company_id = h.company_id
			WHERE h.identification_number = $2
			  AND h.company_id <> $1
			  AND c.active
			  AND ($3 OR c.hacienda_enabled)
		)
	`, strings.TrimSpace(companyID), strings.TrimSpace(identification), electronic).Scan(&used)
	if err != nil {
		return false, fmt.Errorf("failed to check the identification number: %w", err)
	}
	return used, nil
}
