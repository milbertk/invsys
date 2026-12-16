package invoiceothercharge

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
)

// Catalog of other charges (OtrosCargos) of each company: 10% service,
// stamps, delivery... (invsys #11, 2026-11-27). Table in
// sql/07_migration_customers_charges.sql.

// Status of a charge (tbl_inv_other_charge.status).
const (
	StatusActive   = "ACTIVE"
	StatusInactive = "INACTIVE" // kept, but not offered in new documents
)

// How the charge is calculated.
const (
	CalculationPercentage = "PERCENTAGE" // % of the sale total
	CalculationAmount     = "AMOUNT"     // fixed amount
)

// ErrDuplicateName: another charge of the company already uses that name
// (unique index ux_inv_other_charge_name, not case sensitive).
var ErrDuplicateName = errors.New("duplicate charge name")

// ErrUnknownChargeType: the type is not in tbl_inv_other_charge_type
// (foreign key fk_inv_other_charge_type, invsys #12).
var ErrUnknownChargeType = errors.New("unknown charge type")

// OtherChargeS represents one row of public.tbl_inv_other_charge.
type OtherChargeS struct {
	ChargeID           int64     `json:"chargeId"`
	CompanyID          string    `json:"companyId"`
	ChargeType         string    `json:"chargeType"` // TipoDocumentoOC 01..10 / 99
	OtherTypeName      *string   `json:"otherTypeName,omitempty"`
	Name               string    `json:"name"`
	Calculation        string    `json:"calculation"`
	Percentage         float64   `json:"percentage"`
	Amount             float64   `json:"amount"`
	Currency           string    `json:"currency"`
	ThirdPartyIDType   *string   `json:"thirdPartyIdType,omitempty"`
	ThirdPartyIDNumber *string   `json:"thirdPartyIdNumber,omitempty"`
	ThirdPartyName     *string   `json:"thirdPartyName,omitempty"`
	ApplyByDefault     bool      `json:"applyByDefault"`
	Status             string    `json:"status"`
	CreatedBy          *string   `json:"-"`
	UpdatedBy          *string   `json:"-"`
	CreatedAt          time.Time `json:"createdAt"`
	UpdatedAt          time.Time `json:"updatedAt"`
}

const chargeColumns = `
	charge_id, company_id, charge_type, other_type_name, name, calculation, percentage::float8,
	amount::float8, currency, third_party_id_type, third_party_id_number, third_party_name,
	apply_by_default, status, created_by, updated_by, created_at, updated_at
`

type scanner interface {
	Scan(dest ...any) error
}

func scanCharge(row scanner, c *OtherChargeS) error {
	return row.Scan(
		&c.ChargeID, &c.CompanyID, &c.ChargeType, &c.OtherTypeName, &c.Name, &c.Calculation, &c.Percentage,
		&c.Amount, &c.Currency, &c.ThirdPartyIDType, &c.ThirdPartyIDNumber, &c.ThirdPartyName,
		&c.ApplyByDefault, &c.Status, &c.CreatedBy, &c.UpdatedBy, &c.CreatedAt, &c.UpdatedAt,
	)
}

func isUniqueViolation(err error) bool {
	return err != nil && strings.Contains(err.Error(), "ux_inv_other_charge_name")
}

func isUnknownType(err error) bool {
	return err != nil && strings.Contains(err.Error(), "fk_inv_other_charge_type")
}

// SelectCharges returns the charges of a company ordered by name.
// status: ACTIVE | INACTIVE | "" (all).
func SelectCharges(companyID, status string) ([]OtherChargeS, error) {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, fmt.Errorf("database connection error: %w", err)
	}
	companyID = strings.TrimSpace(companyID)
	if companyID == "" {
		return nil, fmt.Errorf("companyId is required")
	}
	status = strings.ToUpper(strings.TrimSpace(status))

	rows, err := db.Query(`
		SELECT `+chargeColumns+`
		FROM public.tbl_inv_other_charge
		WHERE company_id = $1
		  AND ($2 = '' OR status = $2)
		ORDER BY lower(name), charge_id
		LIMIT 500
	`, companyID, status)
	if err != nil {
		return nil, fmt.Errorf("failed to select charges: %w", err)
	}
	defer rows.Close()

	charges := []OtherChargeS{}
	for rows.Next() {
		var c OtherChargeS
		if err := scanCharge(rows, &c); err != nil {
			return nil, fmt.Errorf("failed to read charge: %w", err)
		}
		charges = append(charges, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read charges: %w", err)
	}
	return charges, nil
}

// Select loads one charge of the company (ChargeID + CompanyID). Returns
// sql.ErrNoRows (wrapped) when it does not exist in that company.
func (c *OtherChargeS) Select() error {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return fmt.Errorf("database connection error: %w", err)
	}
	if err := scanCharge(db.QueryRow(`
		SELECT `+chargeColumns+`
		FROM public.tbl_inv_other_charge
		WHERE charge_id = $1 AND company_id = $2
	`, c.ChargeID, strings.TrimSpace(c.CompanyID)), c); err != nil {
		return fmt.Errorf("failed to select charge: %w", err)
	}
	return nil
}

// Insert creates the charge and fills ChargeID and the dates.
// ErrDuplicateName when the name is already used in the company.
func (c *OtherChargeS) Insert() error {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return fmt.Errorf("database connection error: %w", err)
	}
	err = scanCharge(db.QueryRow(`
		INSERT INTO public.tbl_inv_other_charge (
			company_id, charge_type, other_type_name, name, calculation, percentage, amount, currency,
			third_party_id_type, third_party_id_number, third_party_name, apply_by_default, status,
			created_by, updated_by
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $14)
		RETURNING `+chargeColumns,
		c.CompanyID, c.ChargeType, c.OtherTypeName, c.Name, c.Calculation, c.Percentage, c.Amount, c.Currency,
		c.ThirdPartyIDType, c.ThirdPartyIDNumber, c.ThirdPartyName, c.ApplyByDefault, c.Status,
		c.CreatedBy,
	), c)
	if isUniqueViolation(err) {
		return ErrDuplicateName
	}
	if isUnknownType(err) {
		return ErrUnknownChargeType
	}
	if err != nil {
		return fmt.Errorf("failed to insert charge: %w", err)
	}
	return nil
}

// Update saves every editable field of the charge (ChargeID + CompanyID).
// sql.ErrNoRows (wrapped) when it does not exist in that company;
// ErrDuplicateName when the new name is already used.
func (c *OtherChargeS) Update() error {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return fmt.Errorf("database connection error: %w", err)
	}
	err = scanCharge(db.QueryRow(`
		UPDATE public.tbl_inv_other_charge SET
			charge_type = $3, other_type_name = $4, name = $5, calculation = $6, percentage = $7,
			amount = $8, currency = $9, third_party_id_type = $10, third_party_id_number = $11,
			third_party_name = $12, apply_by_default = $13, status = $14, updated_by = $15,
			updated_at = now()
		WHERE charge_id = $1 AND company_id = $2
		RETURNING `+chargeColumns,
		c.ChargeID, c.CompanyID,
		c.ChargeType, c.OtherTypeName, c.Name, c.Calculation, c.Percentage,
		c.Amount, c.Currency, c.ThirdPartyIDType, c.ThirdPartyIDNumber,
		c.ThirdPartyName, c.ApplyByDefault, c.Status, c.UpdatedBy,
	), c)
	if isUniqueViolation(err) {
		return ErrDuplicateName
	}
	if isUnknownType(err) {
		return ErrUnknownChargeType
	}
	if err != nil {
		return fmt.Errorf("failed to update charge: %w", err)
	}
	return nil
}

// Delete removes the charge (ChargeID + CompanyID). sql.ErrNoRows (wrapped)
// when it does not exist in that company.
func (c *OtherChargeS) Delete() error {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return fmt.Errorf("database connection error: %w", err)
	}
	result, err := db.Exec(`
		DELETE FROM public.tbl_inv_other_charge
		WHERE charge_id = $1 AND company_id = $2
	`, c.ChargeID, strings.TrimSpace(c.CompanyID))
	if err != nil {
		return fmt.Errorf("failed to delete charge: %w", err)
	}
	if n, _ := result.RowsAffected(); n == 0 {
		return fmt.Errorf("failed to delete charge: %w", sql.ErrNoRows)
	}
	return nil
}
