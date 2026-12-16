package invoicecompany

import (
	"fmt"
	"strings"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
)

// SelectSourceCompany reads the company from public.companies of usersAK
// (the source of the copy). Returns sql.ErrNoRows (wrapped) when it does not
// exist or was deleted.
func SelectSourceCompany(companyID string) (*InvCompanyS, error) {
	db, err := dbmanager.GetUsersDB()
	if err != nil {
		return nil, fmt.Errorf("users database connection error: %w", err)
	}

	c := &InvCompanyS{}
	err = db.QueryRow(`
		SELECT
			company_id::text,
			COALESCE(company_name, ''),
			NULLIF(btrim(legal_name), ''),
			NULLIF(btrim(identification_type), ''),
			NULLIF(btrim(identification_number), ''),
			NULLIF(btrim(email), ''),
			NULLIF(btrim(phone), ''),
			NULLIF(btrim(country_code), '')
		FROM public.companies
		WHERE company_id::text = $1
		  AND deleted_at IS NULL
	`, strings.TrimSpace(companyID)).Scan(
		&c.CompanyID,
		&c.CompanyName,
		&c.LegalName,
		&c.IdentificationType,
		&c.IdentificationNumber,
		&c.Email,
		&c.Phone,
		&c.CountryCode,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to read company from usersAK: %w", err)
	}
	return c, nil
}
