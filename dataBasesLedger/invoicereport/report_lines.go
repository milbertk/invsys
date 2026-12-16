package invoicereport

import (
	"fmt"
	"strings"
	"time"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
)

// ProductSaleS is what was sold of one product (or free line) in one
// currency, exchange rate and direction (amounts are exact texts in the
// document currency; the business layer converts and merges them).
type ProductSaleS struct {
	ProductKey   string // P<product id> or C<code>|<description> for free lines
	ProductID    *int64
	Code         *string
	Description  string
	Currency     string
	ExchangeRate string
	Sign         int
	Quantity     string
	Net          string // subtotal (after discount, without tax)
	Tax          string // net tax
	Total        string // line total
	Documents    int
}

// SelectProductSales groups the lines of the documents of the filter by
// product, currency, exchange rate and direction.
func SelectProductSales(exec dbmanager.Executor, companyID string, f ReportFilter) ([]ProductSaleS, error) {
	where, args := f.where(companyID)
	rows, err := exec.Query(`
		SELECT COALESCE('P' || l.product_id::text, 'C' || upper(COALESCE(btrim(l.code), '')) || '|' || lower(btrim(l.description))),
		       l.product_id, max(COALESCE(p.code, l.code)), max(COALESCE(p.description, l.description)),
		       d.currency, d.exchange_rate::text, `+signSQL+`,
		       sum(l.quantity)::text, sum(l.subtotal)::text, sum(l.net_tax)::text, sum(l.line_total)::text,
		       count(DISTINCT d.issued_id)
		FROM public.tbl_inv_issued_line l
		JOIN public.tbl_inv_issued_document d ON d.issued_id = l.issued_id
		LEFT JOIN public.tbl_inv_product p ON p.product_id = l.product_id`+where+`
		GROUP BY 1, 2, 5, 6, 7
		ORDER BY 1, 5, 6, 7
		LIMIT 200000`, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to select the products of the report: %w", err)
	}
	defer rows.Close()
	list := []ProductSaleS{}
	for rows.Next() {
		var s ProductSaleS
		if err := rows.Scan(&s.ProductKey, &s.ProductID, &s.Code, &s.Description, &s.Currency, &s.ExchangeRate,
			&s.Sign, &s.Quantity, &s.Net, &s.Tax, &s.Total, &s.Documents); err != nil {
			return nil, fmt.Errorf("failed to read a product of the report: %w", err)
		}
		list = append(list, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read the products of the report: %w", err)
	}
	return list, nil
}

// TaxLineS is the sum of the lines of one tax rate, goods or services,
// currency, exchange rate and direction (exact texts, document currency).
type TaxLineS struct {
	TaxCode      string
	RateCode     string
	Rate         string
	IsService    bool
	Currency     string
	ExchangeRate string
	Sign         int
	Net          string // subtotal
	TaxBase      string
	Tax          string // tax amount
	NetTax       string // after exonerations
	Lines        int
}

// SelectTaxLines groups the lines of the documents of the filter by tax.
func SelectTaxLines(exec dbmanager.Executor, companyID string, f ReportFilter) ([]TaxLineS, error) {
	where, args := f.where(companyID)
	rows, err := exec.Query(`
		SELECT l.tax_code, l.iva_rate_code, l.tax_rate::text, l.is_service, d.currency, d.exchange_rate::text, `+signSQL+`,
		       sum(l.subtotal)::text, sum(l.tax_base)::text, sum(l.tax_amount)::text, sum(l.net_tax)::text, count(*)
		FROM public.tbl_inv_issued_line l
		JOIN public.tbl_inv_issued_document d ON d.issued_id = l.issued_id`+where+`
		GROUP BY 1, 2, 3, 4, 5, 6, 7
		ORDER BY 1, 2, 3, 4, 5, 6, 7`, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to select the taxes of the report: %w", err)
	}
	defer rows.Close()
	list := []TaxLineS{}
	for rows.Next() {
		var t TaxLineS
		if err := rows.Scan(&t.TaxCode, &t.RateCode, &t.Rate, &t.IsService, &t.Currency, &t.ExchangeRate, &t.Sign,
			&t.Net, &t.TaxBase, &t.Tax, &t.NetTax, &t.Lines); err != nil {
			return nil, fmt.Errorf("failed to read a tax of the report: %w", err)
		}
		list = append(list, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read the taxes of the report: %w", err)
	}
	return list, nil
}

// CatalogRowS is one product of the catalog for the report.
type CatalogRowS struct {
	ProductID        int64
	Code             string
	Description      string
	ProductType      string
	Category         *string
	UnitOfMeasure    string
	CabysCode        *string
	Currency         string
	SalePrice        string
	PriceIncludesTax bool
	TaxRate          string
	Status           string
	PosQuick         bool
	UpdatedAt        time.Time
}

// SelectCatalog returns the products of the company by code (status "" = all),
// at most limit + 1 rows.
func SelectCatalog(exec dbmanager.Executor, companyID, status string, limit int) ([]CatalogRowS, error) {
	args := []any{strings.TrimSpace(companyID)}
	where := "company_id = $1"
	if status != "" {
		args = append(args, status)
		where += " AND status = $2"
	}
	rows, err := exec.Query(`
		SELECT product_id, code, description, product_type, category, unit_of_measure, cabys_code, currency,
		       sale_price::text, price_includes_tax, tax_rate::text, status, pos_quick, updated_at
		FROM public.tbl_inv_product
		WHERE `+where+`
		ORDER BY upper(code), product_id
		LIMIT `+fmt.Sprint(limit+1), args...)
	if err != nil {
		return nil, fmt.Errorf("failed to select the catalog: %w", err)
	}
	defer rows.Close()
	list := []CatalogRowS{}
	for rows.Next() {
		var c CatalogRowS
		if err := rows.Scan(&c.ProductID, &c.Code, &c.Description, &c.ProductType, &c.Category, &c.UnitOfMeasure,
			&c.CabysCode, &c.Currency, &c.SalePrice, &c.PriceIncludesTax, &c.TaxRate, &c.Status, &c.PosQuick,
			&c.UpdatedAt); err != nil {
			return nil, fmt.Errorf("failed to read a product of the catalog: %w", err)
		}
		list = append(list, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read the catalog: %w", err)
	}
	return list, nil
}
