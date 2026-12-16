package invoiceproduct

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
)

// Products and services of each company (invsys #10, 2026-11-26).
// Table in sql/06_migration_products.sql.

// Status of a product (tbl_inv_product.status).
const (
	StatusActive   = "ACTIVE"
	StatusInactive = "INACTIVE" // kept, but not offered in new invoices
)

// ErrDuplicateCode: another product of the company already uses that code
// (unique index ux_inv_product_code, not case sensitive).
var ErrDuplicateCode = errors.New("duplicate product code")

// ProductS represents one row of public.tbl_inv_product.
type ProductS struct {
	ProductID        int64     `json:"productId"`
	CompanyID        string    `json:"companyId"`
	Code             string    `json:"code"`
	Description      string    `json:"description"`
	ProductType      string    `json:"productType"` // GOOD | SERVICE
	Category         *string   `json:"category,omitempty"`
	UnitOfMeasure    string    `json:"unitOfMeasure"`
	CommercialUnit   *string   `json:"commercialUnit,omitempty"`
	CabysCode        *string   `json:"cabysCode,omitempty"`
	TariffCode       *string   `json:"tariffCode,omitempty"`
	Currency         string    `json:"currency"`
	SalePrice        float64   `json:"salePrice"` // as typed
	PriceIncludesTax bool      `json:"priceIncludesTax"`
	UnitPrice        float64   `json:"unitPrice"` // without tax
	TaxCode          *string   `json:"taxCode,omitempty"`
	IvaRateCode      *string   `json:"ivaRateCode,omitempty"`
	TaxRate          float64   `json:"taxRate"`
	Status           string    `json:"status"`
	PosQuick         bool      `json:"posQuick"` // quick button on the point of sale (sql/18, invsys #28)
	CreatedBy        *string   `json:"-"`
	UpdatedBy        *string   `json:"-"`
	CreatedAt        time.Time `json:"createdAt"`
	UpdatedAt        time.Time `json:"updatedAt"`
}

// ProductFilter: options of SelectProducts.
type ProductFilter struct {
	Term   string // code, description or CABYS (contains, not case sensitive)
	Status string // ACTIVE | INACTIVE | "" (all)
	Limit  int    // 1..500 (default 200)
}

const productColumns = `
	product_id, company_id, code, description, product_type, category, unit_of_measure,
	commercial_unit, cabys_code, tariff_code, currency, sale_price::float8, price_includes_tax,
	unit_price::float8, tax_code, iva_rate_code, tax_rate::float8, status, pos_quick, created_by, updated_by,
	created_at, updated_at
`

type scanner interface {
	Scan(dest ...any) error
}

func scanProduct(row scanner, p *ProductS) error {
	return row.Scan(
		&p.ProductID, &p.CompanyID, &p.Code, &p.Description, &p.ProductType, &p.Category, &p.UnitOfMeasure,
		&p.CommercialUnit, &p.CabysCode, &p.TariffCode, &p.Currency, &p.SalePrice, &p.PriceIncludesTax,
		&p.UnitPrice, &p.TaxCode, &p.IvaRateCode, &p.TaxRate, &p.Status, &p.PosQuick, &p.CreatedBy, &p.UpdatedBy,
		&p.CreatedAt, &p.UpdatedAt,
	)
}

// isUniqueViolation: the code is already used (same check by index name as
// blinvoiceplan.isPendingConflict).
func isUniqueViolation(err error) bool {
	return err != nil && strings.Contains(err.Error(), "ux_inv_product_code")
}

// likePattern escapes % and _ so the term is searched literally.
func likePattern(term string) string {
	term = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(term)
	return "%" + term + "%"
}

// SelectProducts returns the products of a company ordered by description.
func SelectProducts(companyID string, filter ProductFilter) ([]ProductS, error) {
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
		SELECT `+productColumns+`
		FROM public.tbl_inv_product
		WHERE company_id = $1
		  AND ($2 = '' OR status = $2)
		  AND ($3 = '' OR code ILIKE $4 OR description ILIKE $4 OR COALESCE(cabys_code, '') LIKE $4)
		ORDER BY lower(description), lower(code)
		LIMIT $5
	`, companyID, status, term, likePattern(term), limit)
	if err != nil {
		return nil, fmt.Errorf("failed to select products: %w", err)
	}
	defer rows.Close()

	products := []ProductS{}
	for rows.Next() {
		var p ProductS
		if err := scanProduct(rows, &p); err != nil {
			return nil, fmt.Errorf("failed to read product: %w", err)
		}
		products = append(products, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read products: %w", err)
	}
	return products, nil
}

// Select loads one product of the company (ProductID + CompanyID). Returns
// sql.ErrNoRows (wrapped) when it does not exist in that company.
func (p *ProductS) Select() error {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return fmt.Errorf("database connection error: %w", err)
	}
	if err := scanProduct(db.QueryRow(`
		SELECT `+productColumns+`
		FROM public.tbl_inv_product
		WHERE product_id = $1 AND company_id = $2
	`, p.ProductID, strings.TrimSpace(p.CompanyID)), p); err != nil {
		return fmt.Errorf("failed to select product: %w", err)
	}
	return nil
}

// SelectByCode loads the product of the company with that code (not case
// sensitive, like the unique index ux_inv_product_code); nil when there is
// none (the import of invoices, invsys #30).
func SelectByCode(companyID, code string) (*ProductS, error) {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, fmt.Errorf("database connection error: %w", err)
	}
	var p ProductS
	err = scanProduct(db.QueryRow(`
		SELECT `+productColumns+`
		FROM public.tbl_inv_product
		WHERE company_id = $1 AND lower(code) = lower($2)
	`, strings.TrimSpace(companyID), strings.TrimSpace(code)), &p)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to select product by code: %w", err)
	}
	return &p, nil
}

// Insert creates the product and fills ProductID and the dates.
// ErrDuplicateCode when the code is already used in the company.
func (p *ProductS) Insert() error {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return fmt.Errorf("database connection error: %w", err)
	}
	err = scanProduct(db.QueryRow(`
		INSERT INTO public.tbl_inv_product (
			company_id, code, description, product_type, category, unit_of_measure,
			commercial_unit, cabys_code, tariff_code, currency, sale_price, price_includes_tax,
			unit_price, tax_code, iva_rate_code, tax_rate, status, created_by, updated_by, pos_quick
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $18, $19)
		RETURNING `+productColumns,
		p.CompanyID, p.Code, p.Description, p.ProductType, p.Category, p.UnitOfMeasure,
		p.CommercialUnit, p.CabysCode, p.TariffCode, p.Currency, p.SalePrice, p.PriceIncludesTax,
		p.UnitPrice, p.TaxCode, p.IvaRateCode, p.TaxRate, p.Status, p.CreatedBy, p.PosQuick,
	), p)
	if isUniqueViolation(err) {
		return ErrDuplicateCode
	}
	if err != nil {
		return fmt.Errorf("failed to insert product: %w", err)
	}
	return nil
}

// Update saves every editable field of the product (ProductID + CompanyID).
// sql.ErrNoRows (wrapped) when it does not exist in that company;
// ErrDuplicateCode when the new code is already used.
func (p *ProductS) Update() error {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return fmt.Errorf("database connection error: %w", err)
	}
	err = scanProduct(db.QueryRow(`
		UPDATE public.tbl_inv_product SET
			code = $3, description = $4, product_type = $5, category = $6, unit_of_measure = $7,
			commercial_unit = $8, cabys_code = $9, tariff_code = $10, currency = $11, sale_price = $12,
			price_includes_tax = $13, unit_price = $14, tax_code = $15, iva_rate_code = $16,
			tax_rate = $17, status = $18, updated_by = $19, pos_quick = $20, updated_at = now()
		WHERE product_id = $1 AND company_id = $2
		RETURNING `+productColumns,
		p.ProductID, p.CompanyID,
		p.Code, p.Description, p.ProductType, p.Category, p.UnitOfMeasure,
		p.CommercialUnit, p.CabysCode, p.TariffCode, p.Currency, p.SalePrice,
		p.PriceIncludesTax, p.UnitPrice, p.TaxCode, p.IvaRateCode,
		p.TaxRate, p.Status, p.UpdatedBy, p.PosQuick,
	), p)
	if isUniqueViolation(err) {
		return ErrDuplicateCode
	}
	if err != nil {
		return fmt.Errorf("failed to update product: %w", err)
	}
	return nil
}

// Delete removes the product (ProductID + CompanyID). sql.ErrNoRows (wrapped)
// when it does not exist in that company.
func (p *ProductS) Delete() error {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return fmt.Errorf("database connection error: %w", err)
	}
	result, err := db.Exec(`
		DELETE FROM public.tbl_inv_product
		WHERE product_id = $1 AND company_id = $2
	`, p.ProductID, strings.TrimSpace(p.CompanyID))
	if err != nil {
		return fmt.Errorf("failed to delete product: %w", err)
	}
	if n, _ := result.RowsAffected(); n == 0 {
		return fmt.Errorf("failed to delete product: %w", sql.ErrNoRows)
	}
	return nil
}
