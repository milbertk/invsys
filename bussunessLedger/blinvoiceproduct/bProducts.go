package blinvoiceproduct

import (
	"database/sql"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/milbertk/invsys/bussunessLedger/blinvoicecompany"
	"github.com/milbertk/invsys/dataBasesLedger/invoicecompany"
	"github.com/milbertk/invsys/dataBasesLedger/invoiceproduct"
)

// Requester is the signed-in user (validated by the security middleware).
type Requester struct {
	UID   string
	Email string
}

// ProductInput is the body of POST / PUT .../invoicing/products.
type ProductInput struct {
	Code             string   `json:"code"`
	Description      string   `json:"description"`
	ProductType      string   `json:"productType"` // GOOD | SERVICE (default GOOD)
	Category         string   `json:"category"`
	UnitOfMeasure    string   `json:"unitOfMeasure"`
	CommercialUnit   string   `json:"commercialUnit"`
	CabysCode        string   `json:"cabysCode"`
	TariffCode       string   `json:"tariffCode"`
	Currency         string   `json:"currency"` // CRC | USD (default CRC)
	SalePrice        *float64 `json:"salePrice"`
	PriceIncludesTax bool     `json:"priceIncludesTax"`
	IvaRateCode      string   `json:"ivaRateCode"` // HACIENDA: 01..11
	TaxRate          *float64 `json:"taxRate"`     // NO_ELECTRONIC: % typed (0..100)
	Status           string   `json:"status"`      // ACTIVE | INACTIVE (default ACTIVE)
	PosQuick         bool     `json:"posQuick"`    // quick button on the point of sale (invsys #28)
}

// ProductView is one product as the screens receive it.
type ProductView struct {
	invoiceproduct.ProductS
	// NeedsCabys: the company uses electronic invoice and the product has no
	// CABYS yet (e.g. created before the company changed its billing mode).
	NeedsCabys bool `json:"needsCabys"`
}

// ProductListView is the answer of GET .../invoicing/products.
type ProductListView struct {
	BillingMode string        `json:"billingMode"` // HACIENDA | NO_ELECTRONIC
	Count       int           `json:"count"`
	Products    []ProductView `json:"products"`
}

// ProductSaveResult is the answer of create / update.
type ProductSaveResult struct {
	BillingMode string      `json:"billingMode"`
	Product     ProductView `json:"product"`
}

const (
	maxCodeLength        = 20
	maxCategoryLength    = 60
	maxUnitLength        = 20
	maxDescriptionLength = 200
	minDescriptionLength = 3
	maxPrice             = 9999999999999.0 // NUMERIC(18,5)
)

var (
	cabysPattern  = regexp.MustCompile(`^[0-9]{13}$`)
	tariffPattern = regexp.MustCompile(`^[0-9]{12}$`)
)

// BillingModeOf returns HACIENDA for a Costa Rica company with electronic
// invoice; NO_ELECTRONIC for everything else (pure, tested).
func BillingModeOf(invoicingCountry string, haciendaEnabled bool) string {
	if strings.EqualFold(strings.TrimSpace(invoicingCountry), "CR") && haciendaEnabled {
		return blinvoicecompany.BillingModeHacienda
	}
	return blinvoicecompany.BillingModeNoElectronic
}

// NetPrice returns the price without tax, rounded to 5 decimals (pure, tested).
func NetPrice(salePrice float64, includesTax bool, taxRate float64) float64 {
	if !includesTax || taxRate <= 0 {
		return round5(salePrice)
	}
	return round5(salePrice / (1 + taxRate/100))
}

func round5(value float64) float64 {
	return math.Round(value*100000) / 100000
}

// hasControlChars: tabs, new lines and other invisible characters are refused.
func hasControlChars(value string) bool {
	for _, r := range value {
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}

func optional(value string) *string {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	return &value
}

func invalid(format string, args ...any) error {
	return fmt.Errorf("invalid product: "+format, args...)
}

// NormalizeProduct checks the input with the rules of the billing mode and
// returns the row to save (without ids, company or user) (pure, tested).
func NormalizeProduct(input ProductInput, billingMode string) (*invoiceproduct.ProductS, error) {
	hacienda := billingMode == blinvoicecompany.BillingModeHacienda
	p := &invoiceproduct.ProductS{}

	// Code and description.
	p.Code = strings.TrimSpace(input.Code)
	switch {
	case p.Code == "":
		return nil, invalid("code is required")
	case utf8.RuneCountInString(p.Code) > maxCodeLength || hasControlChars(p.Code):
		return nil, invalid("the code can have up to %d characters", maxCodeLength)
	}
	p.Description = strings.Join(strings.Fields(input.Description), " ")
	switch n := utf8.RuneCountInString(p.Description); {
	case n == 0:
		return nil, invalid("description is required")
	case n < minDescriptionLength || n > maxDescriptionLength:
		return nil, invalid("the description must have %d to %d characters", minDescriptionLength, maxDescriptionLength)
	}

	// Type, category, status, currency.
	p.ProductType = strings.ToUpper(strings.TrimSpace(input.ProductType))
	if p.ProductType == "" {
		p.ProductType = "GOOD"
	}
	if p.ProductType != "GOOD" && p.ProductType != "SERVICE" {
		return nil, invalid("productType must be GOOD or SERVICE")
	}
	p.Category = optional(input.Category)
	if p.Category != nil && (utf8.RuneCountInString(*p.Category) > maxCategoryLength || hasControlChars(*p.Category)) {
		return nil, invalid("the category can have up to %d characters", maxCategoryLength)
	}
	p.Status = strings.ToUpper(strings.TrimSpace(input.Status))
	if p.Status == "" {
		p.Status = invoiceproduct.StatusActive
	}
	if p.Status != invoiceproduct.StatusActive && p.Status != invoiceproduct.StatusInactive {
		return nil, invalid("status must be ACTIVE or INACTIVE")
	}
	p.PosQuick = input.PosQuick
	p.Currency = strings.ToUpper(strings.TrimSpace(input.Currency))
	if p.Currency == "" {
		p.Currency = "CRC"
	}
	if p.Currency != "CRC" && p.Currency != "USD" {
		return nil, invalid("currency must be CRC or USD")
	}

	// Price.
	if input.SalePrice == nil {
		return nil, invalid("price is required")
	}
	if math.IsNaN(*input.SalePrice) || *input.SalePrice < 0 || *input.SalePrice > maxPrice {
		return nil, invalid("the price must be between 0 and %.0f", maxPrice)
	}
	p.SalePrice = round5(*input.SalePrice)
	p.PriceIncludesTax = input.PriceIncludesTax

	// Unit of measure.
	unit := strings.TrimSpace(input.UnitOfMeasure)
	if unit == "" {
		unit = "Unid"
	}
	if hacienda && !IsHaciendaUnit(unit) {
		return nil, invalid("unit of measure %q is not in Hacienda's list (codes are case sensitive, e.g. Kg)", unit)
	}
	if utf8.RuneCountInString(unit) > maxUnitLength || hasControlChars(unit) {
		return nil, invalid("the unit of measure can have up to %d characters", maxUnitLength)
	}
	p.UnitOfMeasure = unit
	p.CommercialUnit = optional(input.CommercialUnit)
	if p.CommercialUnit != nil && (utf8.RuneCountInString(*p.CommercialUnit) > maxUnitLength || hasControlChars(*p.CommercialUnit)) {
		return nil, invalid("the commercial unit can have up to %d characters", maxUnitLength)
	}
	if hacienda && unit == UnitOtros && p.CommercialUnit == nil {
		return nil, invalid("with the unit \"Otros\" Hacienda needs the name of the unit (commercial unit)")
	}

	// CABYS and tariff code (format checked in both modes; CABYS required with Hacienda).
	p.CabysCode = optional(input.CabysCode)
	if p.CabysCode == nil && hacienda {
		return nil, invalid("the CABYS code is required for electronic invoices")
	}
	if p.CabysCode != nil && !cabysPattern.MatchString(*p.CabysCode) {
		return nil, invalid("the CABYS code must have 13 digits")
	}
	p.TariffCode = optional(input.TariffCode)
	if p.TariffCode != nil && !tariffPattern.MatchString(*p.TariffCode) {
		return nil, invalid("the tariff code (partida arancelaria) must have 12 digits")
	}

	// Tax.
	if hacienda {
		code := strings.TrimSpace(input.IvaRateCode)
		rate, ok := IvaRates[code]
		if !ok {
			return nil, invalid("the VAT rate code must be one of Hacienda's codes 01 to 11")
		}
		taxCode := TaxCodeIVA
		p.TaxCode = &taxCode
		p.IvaRateCode = &code
		p.TaxRate = rate
	} else {
		if input.TaxRate == nil {
			return nil, invalid("the tax %% is required (write 0 when there is no tax)")
		}
		if math.IsNaN(*input.TaxRate) || *input.TaxRate < 0 || *input.TaxRate > 100 {
			return nil, invalid("the tax %% must be between 0 and 100")
		}
		p.TaxRate = math.Round(*input.TaxRate*10000) / 10000
	}
	p.UnitPrice = NetPrice(p.SalePrice, p.PriceIncludesTax, p.TaxRate)
	return p, nil
}

// viewOf adds the screen flags to a product.
func viewOf(p invoiceproduct.ProductS, billingMode string) ProductView {
	return ProductView{
		ProductS:   p,
		NeedsCabys: billingMode == blinvoicecompany.BillingModeHacienda && (p.CabysCode == nil || *p.CabysCode == ""),
	}
}

// companyBillingMode loads the invoicing company copy and its billing mode.
func companyBillingMode(companyID string) (string, error) {
	company := &invoicecompany.InvCompanyS{CompanyID: strings.TrimSpace(companyID)}
	if err := company.Select(); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", ErrSetupFirst
		}
		return "", err
	}
	if company.InvoicingCountry == nil || strings.TrimSpace(*company.InvoicingCountry) == "" {
		return "", ErrSetupFirst
	}
	return BillingModeOf(*company.InvoicingCountry, company.HaciendaEnabled), nil
}

// BGetProducts returns the products of the company (filters optional).
func BGetProducts(companyID string, filter invoiceproduct.ProductFilter) (*ProductListView, error) {
	companyID = strings.TrimSpace(companyID)
	mode, err := companyBillingMode(companyID)
	if err != nil {
		return nil, err
	}
	status := strings.ToUpper(strings.TrimSpace(filter.Status))
	if status == "ALL" {
		status = ""
	}
	if status != "" && status != invoiceproduct.StatusActive && status != invoiceproduct.StatusInactive {
		return nil, fmt.Errorf("invalid status filter: use ACTIVE, INACTIVE or ALL")
	}
	filter.Status = status
	if utf8.RuneCountInString(filter.Term) > 100 {
		return nil, fmt.Errorf("invalid search: up to 100 characters")
	}
	rows, err := invoiceproduct.SelectProducts(companyID, filter)
	if err != nil {
		return nil, err
	}
	view := &ProductListView{BillingMode: mode, Products: make([]ProductView, 0, len(rows))}
	for _, row := range rows {
		view.Products = append(view.Products, viewOf(row, mode))
	}
	view.Count = len(view.Products)
	return view, nil
}

func userLabel(user Requester) *string {
	label := strings.TrimSpace(user.Email)
	if label == "" {
		label = strings.TrimSpace(user.UID)
	}
	if utf8.RuneCountInString(label) > 150 {
		label = string([]rune(label)[:150])
	}
	return optional(label)
}

// BCreateProduct validates and creates a product of the company.
func BCreateProduct(companyID string, user Requester, input ProductInput) (*ProductSaveResult, error) {
	companyID = strings.TrimSpace(companyID)
	mode, err := companyBillingMode(companyID)
	if err != nil {
		return nil, err
	}
	product, err := NormalizeProduct(input, mode)
	if err != nil {
		return nil, err
	}
	product.CompanyID = companyID
	product.CreatedBy = userLabel(user)
	if err := product.Insert(); err != nil {
		if errors.Is(err, invoiceproduct.ErrDuplicateCode) {
			return nil, ErrDuplicateCode
		}
		return nil, err
	}
	return &ProductSaveResult{BillingMode: mode, Product: viewOf(*product, mode)}, nil
}

// BUpdateProduct validates and saves a product of the company.
func BUpdateProduct(companyID string, productID int64, user Requester, input ProductInput) (*ProductSaveResult, error) {
	companyID = strings.TrimSpace(companyID)
	if productID <= 0 {
		return nil, ErrProductNotFound
	}
	mode, err := companyBillingMode(companyID)
	if err != nil {
		return nil, err
	}
	product, err := NormalizeProduct(input, mode)
	if err != nil {
		return nil, err
	}
	product.ProductID = productID
	product.CompanyID = companyID
	product.UpdatedBy = userLabel(user)
	if err := product.Update(); err != nil {
		switch {
		case errors.Is(err, invoiceproduct.ErrDuplicateCode):
			return nil, ErrDuplicateCode
		case errors.Is(err, sql.ErrNoRows):
			return nil, ErrProductNotFound
		}
		return nil, err
	}
	return &ProductSaveResult{BillingMode: mode, Product: viewOf(*product, mode)}, nil
}

// BDeleteProduct deletes a product of the company. Issued invoices keep their
// own copy of the lines, so they are not affected. invsys #25: a product used
// in issued documents is NOT deleted (ProductInUseError, 409): it is set as
// Inactive instead.
func BDeleteProduct(companyID string, productID int64) (*invoiceproduct.ProductS, error) {
	companyID = strings.TrimSpace(companyID)
	if productID <= 0 {
		return nil, ErrProductNotFound
	}
	product := &invoiceproduct.ProductS{ProductID: productID, CompanyID: companyID}
	if err := product.Select(); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrProductNotFound
		}
		return nil, err
	}
	uses, err := invoiceproduct.CountIssuedUses(companyID, productID)
	if err != nil {
		return nil, err
	}
	if uses > 0 {
		return nil, &ProductInUseError{Documents: uses}
	}
	if err := product.Delete(); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrProductNotFound
		}
		return nil, err
	}
	return product, nil
}
