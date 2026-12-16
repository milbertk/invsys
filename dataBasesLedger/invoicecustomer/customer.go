package invoicecustomer

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
)

// Customers (receivers) of each company; a row can also be a supplier for
// purchase invoices (invsys #11, 2026-11-27). Table in
// sql/07_migration_customers_charges.sql.

// Status of a customer (tbl_inv_customer.status).
const (
	StatusActive   = "ACTIVE"
	StatusInactive = "INACTIVE" // kept, but not offered in new documents
)

// ErrDuplicateIdentification: another customer of the company already has
// that ID type and number (unique index ux_inv_customer_identification).
var ErrDuplicateIdentification = errors.New("duplicate customer identification")

// CustomerS represents one row of public.tbl_inv_customer.
type CustomerS struct {
	CustomerID           int64     `json:"customerId"`
	CompanyID            string    `json:"companyId"`
	IdentificationType   *string   `json:"identificationType,omitempty"`
	IdentificationNumber *string   `json:"identificationNumber,omitempty"`
	Name                 string    `json:"name"`
	CommercialName       *string   `json:"commercialName,omitempty"`
	Email                *string   `json:"email,omitempty"`
	CopyEmail            *string   `json:"copyEmail,omitempty"`
	PhoneCountryCode     *string   `json:"phoneCountryCode,omitempty"`
	Phone                *string   `json:"phone,omitempty"`
	ProvinceCode         *string   `json:"provinceCode,omitempty"`
	CantonCode           *string   `json:"cantonCode,omitempty"`
	DistrictCode         *string   `json:"districtCode,omitempty"`
	Neighborhood         *string   `json:"neighborhood,omitempty"`
	OtherAddress         *string   `json:"otherAddress,omitempty"`
	ForeignAddress       *string   `json:"foreignAddress,omitempty"`
	EconomicActivityCode *string   `json:"economicActivityCode,omitempty"`
	DefaultSaleCondition string    `json:"defaultSaleCondition"`
	DefaultCreditDays    *int      `json:"defaultCreditDays,omitempty"`
	IsSupplier           bool      `json:"isSupplier"`
	Status               string    `json:"status"`
	CreatedBy            *string   `json:"-"`
	UpdatedBy            *string   `json:"-"`
	CreatedAt            time.Time `json:"createdAt"`
	UpdatedAt            time.Time `json:"updatedAt"`
}

// CustomerFilter: options of SelectCustomers.
type CustomerFilter struct {
	Term         string // name, commercial name, ID, email or phone (contains, not case sensitive)
	Status       string // ACTIVE | INACTIVE | "" (all)
	OnlySupplier bool   // only rows marked as supplier
	Limit        int    // 1..500 (default 200)
}

const customerColumns = `
	customer_id, company_id, identification_type, identification_number, name, commercial_name,
	email, copy_email, phone_country_code, phone, province_code, canton_code, district_code,
	neighborhood, other_address, foreign_address, economic_activity_code, default_sale_condition,
	default_credit_days, is_supplier, status, created_by, updated_by, created_at, updated_at
`

type scanner interface {
	Scan(dest ...any) error
}

func scanCustomer(row scanner, c *CustomerS) error {
	return row.Scan(
		&c.CustomerID, &c.CompanyID, &c.IdentificationType, &c.IdentificationNumber, &c.Name, &c.CommercialName,
		&c.Email, &c.CopyEmail, &c.PhoneCountryCode, &c.Phone, &c.ProvinceCode, &c.CantonCode, &c.DistrictCode,
		&c.Neighborhood, &c.OtherAddress, &c.ForeignAddress, &c.EconomicActivityCode, &c.DefaultSaleCondition,
		&c.DefaultCreditDays, &c.IsSupplier, &c.Status, &c.CreatedBy, &c.UpdatedBy, &c.CreatedAt, &c.UpdatedAt,
	)
}

// isUniqueViolation: the ID is already used (same check by index name as
// invoiceproduct.isUniqueViolation).
func isUniqueViolation(err error) bool {
	return err != nil && strings.Contains(err.Error(), "ux_inv_customer_identification")
}

// likePattern escapes % and _ so the term is searched literally.
func likePattern(term string) string {
	term = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(term)
	return "%" + term + "%"
}

// SelectCustomers returns the customers of a company ordered by name.
func SelectCustomers(companyID string, filter CustomerFilter) ([]CustomerS, error) {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, fmt.Errorf("database connection error: %w", err)
	}
	companyID = strings.TrimSpace(companyID)
	if companyID == "" {
		return nil, fmt.Errorf("companyId is required")
	}
	limit := filter.Limit
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	term := strings.TrimSpace(filter.Term)
	status := strings.ToUpper(strings.TrimSpace(filter.Status))

	rows, err := db.Query(`
		SELECT `+customerColumns+`
		FROM public.tbl_inv_customer
		WHERE company_id = $1
		  AND ($2 = '' OR status = $2)
		  AND (NOT $3 OR is_supplier)
		  AND ($4 = '' OR name ILIKE $5 OR COALESCE(commercial_name, '') ILIKE $5
		       OR COALESCE(identification_number, '') ILIKE $5 OR COALESCE(email, '') ILIKE $5
		       OR COALESCE(phone, '') LIKE $5)
		ORDER BY lower(name), customer_id
		LIMIT $6
	`, companyID, status, filter.OnlySupplier, term, likePattern(term), limit)
	if err != nil {
		return nil, fmt.Errorf("failed to select customers: %w", err)
	}
	defer rows.Close()

	customers := []CustomerS{}
	for rows.Next() {
		var c CustomerS
		if err := scanCustomer(rows, &c); err != nil {
			return nil, fmt.Errorf("failed to read customer: %w", err)
		}
		customers = append(customers, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read customers: %w", err)
	}
	return customers, nil
}

// Select loads one customer of the company (CustomerID + CompanyID). Returns
// sql.ErrNoRows (wrapped) when it does not exist in that company.
func (c *CustomerS) Select() error {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return fmt.Errorf("database connection error: %w", err)
	}
	if err := scanCustomer(db.QueryRow(`
		SELECT `+customerColumns+`
		FROM public.tbl_inv_customer
		WHERE customer_id = $1 AND company_id = $2
	`, c.CustomerID, strings.TrimSpace(c.CompanyID)), c); err != nil {
		return fmt.Errorf("failed to select customer: %w", err)
	}
	return nil
}

// SelectByIdentification returns the customer of the company with that ID
// type and number (locked when exec is a transaction and forUpdate), or
// (nil, nil) (invsys #29).
func SelectByIdentification(exec dbmanager.Executor, companyID, idType, idNumber string, forUpdate bool) (*CustomerS, error) {
	lock := ""
	if forUpdate {
		lock = " FOR UPDATE"
	}
	var c CustomerS
	err := scanCustomer(exec.QueryRow(`
		SELECT `+customerColumns+`
		FROM public.tbl_inv_customer
		WHERE company_id = $1 AND identification_type = $2 AND upper(identification_number) = upper($3)`+lock,
		strings.TrimSpace(companyID), idType, idNumber), &c)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to select customer by identification: %w", err)
	}
	return &c, nil
}

// Insert creates the customer and fills CustomerID and the dates.
// ErrDuplicateIdentification when the ID is already used in the company.
func (c *CustomerS) Insert() error {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return fmt.Errorf("database connection error: %w", err)
	}
	return c.InsertWith(db)
}

// InsertWith is Insert inside a transaction (a document that saves its
// customer, invsys #29).
func (c *CustomerS) InsertWith(exec dbmanager.Executor) error {
	err := scanCustomer(exec.QueryRow(`
		INSERT INTO public.tbl_inv_customer (
			company_id, identification_type, identification_number, name, commercial_name,
			email, copy_email, phone_country_code, phone, province_code, canton_code, district_code,
			neighborhood, other_address, foreign_address, economic_activity_code, default_sale_condition,
			default_credit_days, is_supplier, status, created_by, updated_by
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $21)
		RETURNING `+customerColumns,
		c.CompanyID, c.IdentificationType, c.IdentificationNumber, c.Name, c.CommercialName,
		c.Email, c.CopyEmail, c.PhoneCountryCode, c.Phone, c.ProvinceCode, c.CantonCode, c.DistrictCode,
		c.Neighborhood, c.OtherAddress, c.ForeignAddress, c.EconomicActivityCode, c.DefaultSaleCondition,
		c.DefaultCreditDays, c.IsSupplier, c.Status, c.CreatedBy,
	), c)
	if isUniqueViolation(err) {
		return ErrDuplicateIdentification
	}
	if err != nil {
		return fmt.Errorf("failed to insert customer: %w", err)
	}
	return nil
}

// Update saves every editable field of the customer (CustomerID + CompanyID).
// sql.ErrNoRows (wrapped) when it does not exist in that company;
// ErrDuplicateIdentification when the new ID is already used.
func (c *CustomerS) Update() error {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return fmt.Errorf("database connection error: %w", err)
	}
	return c.UpdateWith(db)
}

// UpdateWith is Update inside a transaction (invsys #29).
func (c *CustomerS) UpdateWith(exec dbmanager.Executor) error {
	err := scanCustomer(exec.QueryRow(`
		UPDATE public.tbl_inv_customer SET
			identification_type = $3, identification_number = $4, name = $5, commercial_name = $6,
			email = $7, copy_email = $8, phone_country_code = $9, phone = $10, province_code = $11,
			canton_code = $12, district_code = $13, neighborhood = $14, other_address = $15,
			foreign_address = $16, economic_activity_code = $17, default_sale_condition = $18,
			default_credit_days = $19, is_supplier = $20, status = $21, updated_by = $22, updated_at = now()
		WHERE customer_id = $1 AND company_id = $2
		RETURNING `+customerColumns,
		c.CustomerID, c.CompanyID,
		c.IdentificationType, c.IdentificationNumber, c.Name, c.CommercialName,
		c.Email, c.CopyEmail, c.PhoneCountryCode, c.Phone, c.ProvinceCode,
		c.CantonCode, c.DistrictCode, c.Neighborhood, c.OtherAddress,
		c.ForeignAddress, c.EconomicActivityCode, c.DefaultSaleCondition,
		c.DefaultCreditDays, c.IsSupplier, c.Status, c.UpdatedBy,
	), c)
	if isUniqueViolation(err) {
		return ErrDuplicateIdentification
	}
	if err != nil {
		return fmt.Errorf("failed to update customer: %w", err)
	}
	return nil
}

// Delete removes the customer (CustomerID + CompanyID). sql.ErrNoRows
// (wrapped) when it does not exist in that company.
func (c *CustomerS) Delete() error {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return fmt.Errorf("database connection error: %w", err)
	}
	result, err := db.Exec(`
		DELETE FROM public.tbl_inv_customer
		WHERE customer_id = $1 AND company_id = $2
	`, c.CustomerID, strings.TrimSpace(c.CompanyID))
	if err != nil {
		return fmt.Errorf("failed to delete customer: %w", err)
	}
	if n, _ := result.RowsAffected(); n == 0 {
		return fmt.Errorf("failed to delete customer: %w", sql.ErrNoRows)
	}
	return nil
}
