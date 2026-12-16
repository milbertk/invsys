package invoicecustomer

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
)

// Exoneration documents of the customers (invsys #41, sql/26): a Hacienda
// authorization, a diplomat, a free-trade zone... chosen on an invoice so its
// taxed lines carry the Exoneracion of Hacienda v4.4.

// ErrDuplicateExoneration: the customer already has a document with that number.
var ErrDuplicateExoneration = errors.New("duplicate exoneration document")

// CustomerExonerationS represents one row of public.tbl_inv_customer_exoneration.
type CustomerExonerationS struct {
	ExonerationID     int64      `json:"exonerationId"`
	CompanyID         string     `json:"-"`
	CustomerID        int64      `json:"customerId"`
	DocumentType      string     `json:"documentType"`      // TipoDocumentoEX1 01..11, 99
	DocumentTypeOther *string    `json:"documentTypeOther"` // TipoDocumentoOTRO (99)
	DocumentNumber    string     `json:"documentNumber"`
	Article           *int       `json:"article"`
	Clause            *int       `json:"clause"`
	Institution       string     `json:"institution"` // NombreInstitucion 01..12, 99
	InstitutionOther  *string    `json:"institutionOther"`
	IssuedAt          time.Time  `json:"issuedAt"`  // FechaEmisionEX
	ExpiresOn         *time.Time `json:"expiresOn"` // date (Costa Rica); nil = no expiry
	ExoneratedRate    string     `json:"exoneratedRate"`
	Status            string     `json:"status"` // ACTIVE | INACTIVE
	CreatedBy         *string    `json:"-"`
	UpdatedBy         *string    `json:"-"`
	CreatedAt         time.Time  `json:"createdAt"`
	UpdatedAt         time.Time  `json:"updatedAt"`
}

const exonerationColumns = `
	exoneration_id, company_id, customer_id, document_type, document_type_other, document_number,
	article, clause, institution, institution_other, issued_at, expires_on, exonerated_rate::text,
	status, created_by, updated_by, created_at, updated_at`

func scanExoneration(row scanner, e *CustomerExonerationS) error {
	return row.Scan(&e.ExonerationID, &e.CompanyID, &e.CustomerID, &e.DocumentType, &e.DocumentTypeOther, &e.DocumentNumber,
		&e.Article, &e.Clause, &e.Institution, &e.InstitutionOther, &e.IssuedAt, &e.ExpiresOn, &e.ExoneratedRate,
		&e.Status, &e.CreatedBy, &e.UpdatedBy, &e.CreatedAt, &e.UpdatedAt)
}

// SelectExonerations returns the exoneration documents of a customer of the
// company, the newest first.
func SelectExonerations(exec dbmanager.Executor, companyID string, customerID int64) ([]CustomerExonerationS, error) {
	rows, err := exec.Query(`
		SELECT `+exonerationColumns+`
		FROM public.tbl_inv_customer_exoneration
		WHERE company_id = $1 AND customer_id = $2
		ORDER BY status, issued_at DESC, exoneration_id DESC`, strings.TrimSpace(companyID), customerID)
	if err != nil {
		return nil, fmt.Errorf("failed to select the exonerations: %w", err)
	}
	defer rows.Close()
	list := []CustomerExonerationS{}
	for rows.Next() {
		var e CustomerExonerationS
		if err := scanExoneration(rows, &e); err != nil {
			return nil, fmt.Errorf("failed to read an exoneration: %w", err)
		}
		list = append(list, e)
	}
	return list, rows.Err()
}

// SelectExoneration returns one exoneration of the company, or (nil, nil).
func SelectExoneration(exec dbmanager.Executor, companyID string, exonerationID int64) (*CustomerExonerationS, error) {
	var e CustomerExonerationS
	err := scanExoneration(exec.QueryRow(`
		SELECT `+exonerationColumns+`
		FROM public.tbl_inv_customer_exoneration
		WHERE company_id = $1 AND exoneration_id = $2`, strings.TrimSpace(companyID), exonerationID), &e)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to select the exoneration: %w", err)
	}
	return &e, nil
}

// Insert adds the exoneration and fills its ID and dates.
func (e *CustomerExonerationS) Insert(exec dbmanager.Executor) error {
	err := scanExoneration(exec.QueryRow(`
		INSERT INTO public.tbl_inv_customer_exoneration (
			company_id, customer_id, document_type, document_type_other, document_number, article, clause,
			institution, institution_other, issued_at, expires_on, exonerated_rate, status, created_by, updated_by
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12::numeric(4,2), $13, $14, $14)
		RETURNING `+exonerationColumns,
		strings.TrimSpace(e.CompanyID), e.CustomerID, e.DocumentType, e.DocumentTypeOther, e.DocumentNumber, e.Article, e.Clause,
		e.Institution, e.InstitutionOther, e.IssuedAt, e.ExpiresOn, e.ExoneratedRate, e.Status, e.CreatedBy), e)
	if isDuplicateExoneration(err) {
		return ErrDuplicateExoneration
	}
	if err != nil {
		return fmt.Errorf("failed to insert the exoneration: %w", err)
	}
	return nil
}

// Update saves the exoneration; false when it does not exist in the company.
func (e *CustomerExonerationS) Update(exec dbmanager.Executor) (bool, error) {
	err := scanExoneration(exec.QueryRow(`
		UPDATE public.tbl_inv_customer_exoneration SET
			document_type = $4, document_type_other = $5, document_number = $6, article = $7, clause = $8,
			institution = $9, institution_other = $10, issued_at = $11, expires_on = $12,
			exonerated_rate = $13::numeric(4,2), status = $14, updated_by = $15, updated_at = now()
		WHERE company_id = $1 AND customer_id = $2 AND exoneration_id = $3
		RETURNING `+exonerationColumns,
		strings.TrimSpace(e.CompanyID), e.CustomerID, e.ExonerationID, e.DocumentType, e.DocumentTypeOther, e.DocumentNumber,
		e.Article, e.Clause, e.Institution, e.InstitutionOther, e.IssuedAt, e.ExpiresOn, e.ExoneratedRate, e.Status, e.UpdatedBy), e)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if isDuplicateExoneration(err) {
		return false, ErrDuplicateExoneration
	}
	if err != nil {
		return false, fmt.Errorf("failed to update the exoneration: %w", err)
	}
	return true, nil
}

// isDuplicateExoneration: the customer already has that document number.
func isDuplicateExoneration(err error) bool {
	return err != nil && strings.Contains(err.Error(), "ux_inv_customer_exoneration_number")
}
