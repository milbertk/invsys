package blinvoicecustomer

import (
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/milbertk/invsys/bussunessLedger/blcrlocation"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicecompany"
	"github.com/milbertk/invsys/dataBasesLedger/invoicecustomer"
)

// Requester is the signed-in user (validated by the security middleware).
type Requester struct {
	UID   string
	Email string
}

// CustomerInput is the body of POST / PUT .../invoicing/customers.
type CustomerInput struct {
	IdentificationType   string `json:"identificationType"`   // 01..06 ("" = no ID, only NO_ELECTRONIC)
	IdentificationNumber string `json:"identificationNumber"` // dashes and spaces are removed (01-04)
	Name                 string `json:"name"`
	CommercialName       string `json:"commercialName"`
	Email                string `json:"email"`
	CopyEmail            string `json:"copyEmail"`
	PhoneCountryCode     string `json:"phoneCountryCode"` // default 506 when a phone is typed
	Phone                string `json:"phone"`
	ProvinceCode         string `json:"provinceCode"`
	CantonCode           string `json:"cantonCode"`
	DistrictCode         string `json:"districtCode"`
	Neighborhood         string `json:"neighborhood"`
	OtherAddress         string `json:"otherAddress"`
	ForeignAddress       string `json:"foreignAddress"` // only with type 05
	EconomicActivityCode string `json:"economicActivityCode"`
	DefaultSaleCondition string `json:"defaultSaleCondition"` // default 01 (contado)
	DefaultCreditDays    *int   `json:"defaultCreditDays"`    // required with 02 (crédito)
	IsSupplier           bool   `json:"isSupplier"`
	Status               string `json:"status"` // ACTIVE | INACTIVE (default ACTIVE)
}

// CustomerView is one customer as the screens receive it.
type CustomerView struct {
	invoicecustomer.CustomerS
	// NeedsIdentification: the company uses electronic invoice and the
	// customer has no ID yet (e.g. created before the company changed its
	// billing mode). It can still receive a tiquete, not a factura.
	NeedsIdentification bool `json:"needsIdentification"`
}

// CustomerListView is the answer of GET .../invoicing/customers.
type CustomerListView struct {
	BillingMode string         `json:"billingMode"` // HACIENDA | NO_ELECTRONIC
	Count       int            `json:"count"`
	Customers   []CustomerView `json:"customers"`
}

// CustomerSaveResult is the answer of create / update.
type CustomerSaveResult struct {
	BillingMode string       `json:"billingMode"`
	Customer    CustomerView `json:"customer"`
}

const (
	maxNameLength           = 100
	minHaciendaNameLength   = 3
	maxCommercialNameLength = 80
	maxEmailLength          = 160
	maxNeighborhoodLength   = 50
	minHaciendaTextLength   = 5
	maxOtherAddressLength   = 250
	maxForeignAddressLength = 300
	maxCreditDays           = 999
	creditSaleCondition     = "02"
	defaultCountryCode      = "506"
)

var (
	// emailPattern is Hacienda's CorreoElectronico pattern (v4.4), without the
	// leading / trailing spaces it allows.
	emailPattern        = regexp.MustCompile(`^\w+([-+.']\w+)*@\w+([-.]\w+)*\.\w+([-.]\w+)*$`)
	countryCodePattern  = regexp.MustCompile(`^[0-9]{1,3}$`)
	phonePattern        = regexp.MustCompile(`^[0-9]{4,20}$`)
	crPhonePattern      = regexp.MustCompile(`^[0-9]{8}$`)
	provincePattern     = regexp.MustCompile(`^[1-7]$`)
	twoDigitsPattern    = regexp.MustCompile(`^[0-9]{2}$`)
	activityPattern     = regexp.MustCompile(`^[0-9][0-9.]{3,9}$`)   // same as the company activities
	saleConditionFormat = regexp.MustCompile(`^(0[1-9]|1[0-5]|99)$`) // CondicionVenta v4.4
)

func hasControlChars(value string) bool {
	for _, r := range value {
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}

// cleanText joins spaces ("  Ana   Mora " -> "Ana Mora").
func cleanText(value string) string {
	return strings.Join(strings.Fields(value), " ")
}

func optionalText(value string) *string {
	value = cleanText(value)
	if value == "" {
		return nil
	}
	return &value
}

func runeCount(value string) int {
	return utf8.RuneCountInString(value)
}

func padCode(value string, size int) string {
	value = strings.TrimSpace(value)
	if value != "" && len(value) < size && digitsPattern.MatchString(value) {
		value = strings.Repeat("0", size-len(value)) + value
	}
	return value
}

// lengthRule: "5 to 250" with Hacienda, "up to 250" without it.
func lengthRule(hacienda bool, min, max int) string {
	if hacienda {
		return fmt.Sprintf("%d to %d", min, max)
	}
	return fmt.Sprintf("up to %d", max)
}

func invalid(format string, args ...any) error {
	return fmt.Errorf("invalid customer: "+format, args...)
}

// normalizeEmail returns nil for an empty value, or the email in lower case.
func normalizeEmail(value, field string) (*string, error) {
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "" {
		return nil, nil
	}
	if len(value) > maxEmailLength || !emailPattern.MatchString(value) {
		return nil, invalid("%s is not a valid email (Hacienda accepts letters, digits and . - _ + ' ; up to %d characters)", field, maxEmailLength)
	}
	return &value, nil
}

// NormalizeCustomer checks the input with the rules of the billing mode and
// returns the row to save (without ids, company or user) (pure, tested).
func NormalizeCustomer(input CustomerInput, billingMode string) (*invoicecustomer.CustomerS, error) {
	hacienda := billingMode == blinvoicecompany.BillingModeHacienda
	c := &invoicecustomer.CustomerS{}

	// Identification.
	idType := strings.TrimSpace(input.IdentificationType)
	idNumber := strings.TrimSpace(input.IdentificationNumber)
	switch {
	case idNumber == "" && hacienda:
		return nil, invalid("the ID is required for electronic invoices (identificationNumber)")
	case idNumber == "":
		// NO_ELECTRONIC without ID: the type alone means nothing.
	case idType == "":
		return nil, invalid("choose the ID type (identificationType)")
	default:
		t, n, err := NormalizeIdentification(idType, idNumber, "identification")
		if err != nil {
			return nil, fmt.Errorf("invalid customer: %w", err)
		}
		c.IdentificationType, c.IdentificationNumber = &t, &n
	}
	foreign := c.IdentificationType != nil && *c.IdentificationType == IDForeign

	// Names.
	c.Name = cleanText(input.Name)
	switch n := runeCount(c.Name); {
	case n == 0:
		return nil, invalid("name is required")
	case n > maxNameLength || hasControlChars(c.Name):
		return nil, invalid("the name can have up to %d characters", maxNameLength)
	case hacienda && n < minHaciendaNameLength:
		return nil, invalid("Hacienda needs a name of %d to %d characters", minHaciendaNameLength, maxNameLength)
	}
	c.CommercialName = optionalText(input.CommercialName)
	if c.CommercialName != nil {
		n := runeCount(*c.CommercialName)
		if n > maxCommercialNameLength || hasControlChars(*c.CommercialName) || (hacienda && n < minHaciendaNameLength) {
			return nil, invalid("the commercial name must have %s characters", lengthRule(hacienda, minHaciendaNameLength, maxCommercialNameLength))
		}
	}

	// Emails (the main one goes in the XML; the copy only receives the PDF/XML).
	var err error
	if c.Email, err = normalizeEmail(input.Email, "email"); err != nil {
		return nil, err
	}
	if c.CopyEmail, err = normalizeEmail(input.CopyEmail, "copyEmail"); err != nil {
		return nil, err
	}
	if c.CopyEmail != nil && c.Email == nil {
		c.Email, c.CopyEmail = c.CopyEmail, nil // only one email: it is the main one
	}
	if c.CopyEmail != nil && c.Email != nil && *c.CopyEmail == *c.Email {
		c.CopyEmail = nil
	}

	// Phone.
	phone := strings.NewReplacer("-", "", " ", "", "(", "", ")", "", "+", "").Replace(input.Phone)
	if phone != "" {
		cc := strings.TrimPrefix(strings.TrimSpace(input.PhoneCountryCode), "+")
		if cc == "" {
			cc = defaultCountryCode
		}
		if !countryCodePattern.MatchString(cc) {
			return nil, invalid("the phone country code has 1 to 3 digits (506 for Costa Rica)")
		}
		if cc == defaultCountryCode && !crPhonePattern.MatchString(phone) {
			return nil, invalid("a Costa Rica phone has 8 digits")
		}
		if !phonePattern.MatchString(phone) {
			return nil, invalid("the phone must have 4 to 20 digits")
		}
		c.PhoneCountryCode, c.Phone = &cc, &phone
	}

	// Address: type 05 has only the foreign address; the others the Costa Rica one.
	if foreign {
		c.ForeignAddress = optionalText(input.ForeignAddress)
		if c.ForeignAddress != nil {
			n := runeCount(*c.ForeignAddress)
			if n > maxForeignAddressLength || hasControlChars(*c.ForeignAddress) || (hacienda && n < minHaciendaTextLength) {
				return nil, invalid("the foreign address must have %s characters", lengthRule(hacienda, minHaciendaTextLength, maxForeignAddressLength))
			}
		}
	} else if err := normalizeCRAddress(input, hacienda, c); err != nil {
		return nil, err
	}

	// Economic activity of the receiver (optional).
	if code := strings.TrimSpace(input.EconomicActivityCode); code != "" {
		if !activityPattern.MatchString(code) {
			return nil, invalid("the economic activity code has 4 to 10 digits (e.g. 561001)")
		}
		c.EconomicActivityCode = &code
	}

	// Sale condition suggested in documents.
	c.DefaultSaleCondition = padCode(input.DefaultSaleCondition, 2)
	if c.DefaultSaleCondition == "" {
		c.DefaultSaleCondition = "01"
	}
	if !saleConditionFormat.MatchString(c.DefaultSaleCondition) {
		return nil, invalid("defaultSaleCondition must be a Hacienda sale condition code (01, 02 ... 99)")
	}
	if c.DefaultSaleCondition == creditSaleCondition {
		if input.DefaultCreditDays == nil || *input.DefaultCreditDays < 1 || *input.DefaultCreditDays > maxCreditDays {
			return nil, invalid("with credit (02) write the credit days (1 to %d)", maxCreditDays)
		}
		days := *input.DefaultCreditDays
		c.DefaultCreditDays = &days
	}

	c.IsSupplier = input.IsSupplier
	c.Status = strings.ToUpper(strings.TrimSpace(input.Status))
	if c.Status == "" {
		c.Status = invoicecustomer.StatusActive
	}
	if c.Status != invoicecustomer.StatusActive && c.Status != invoicecustomer.StatusInactive {
		return nil, invalid("status must be ACTIVE or INACTIVE")
	}
	return c, nil
}

// normalizeCRAddress: province + canton + district (Hacienda codes) + other
// signs. With Hacienda the other signs and the barrio need the codes; the
// other signs are optional (invsys #13, 2026-11-28): when they are empty the
// XML uses DefaultOtherAddress (see OtherAddressForXML). Without Hacienda the
// address can be only text.
func normalizeCRAddress(input CustomerInput, hacienda bool, c *invoicecustomer.CustomerS) error {
	province := strings.TrimSpace(input.ProvinceCode)
	canton := padCode(input.CantonCode, 2)
	district := padCode(input.DistrictCode, 2)
	c.Neighborhood = optionalText(input.Neighborhood)
	c.OtherAddress = optionalText(input.OtherAddress)

	if c.Neighborhood != nil {
		n := runeCount(*c.Neighborhood)
		if n > maxNeighborhoodLength || hasControlChars(*c.Neighborhood) || (hacienda && n < minHaciendaTextLength) {
			return invalid("the barrio must have %s characters", lengthRule(hacienda, minHaciendaTextLength, maxNeighborhoodLength))
		}
	}
	if c.OtherAddress != nil {
		n := runeCount(*c.OtherAddress)
		if n > maxOtherAddressLength || hasControlChars(*c.OtherAddress) || (hacienda && n < minHaciendaTextLength) {
			return invalid("the other signs (exact address) must have %s characters", lengthRule(hacienda, minHaciendaTextLength, maxOtherAddressLength))
		}
	}

	hasCodes := province != "" || canton != "" || district != ""
	if !hasCodes {
		if hacienda && (c.OtherAddress != nil || c.Neighborhood != nil) {
			return invalid("choose the province, canton and district of the address")
		}
		return nil
	}
	if !provincePattern.MatchString(province) {
		return invalid("choose the province of the address (1 to 7)")
	}
	if !twoDigitsPattern.MatchString(canton) || canton == "00" {
		return invalid("choose the canton of the address")
	}
	if !twoDigitsPattern.MatchString(district) || district == "00" {
		return invalid("choose the district of the address")
	}
	if err := blcrlocation.Validate(province, canton, district); err != nil {
		return fmt.Errorf("invalid customer: %w", err)
	}
	c.ProvinceCode, c.CantonCode, c.DistrictCode = &province, &canton, &district
	return nil
}

// DefaultOtherAddress is written in the XML (Receptor/Ubicacion/OtrasSenas)
// when the customer has province, canton and district but no other signs
// (invsys #13, 2026-11-28). Hacienda v4.4 requires OtrasSenas (5..250) inside
// Ubicacion; the Receptor's Ubicacion itself is optional. The database keeps
// the field empty: the default is used only when the XML is built.
const DefaultOtherAddress = "No definido por el usuario"

// OtherAddressForXML returns the OtrasSenas of the customer for the XML: the
// text the user typed, DefaultOtherAddress when it is empty, or "" when the
// customer has no Costa Rica address (then the XML has no Ubicacion).
// The XML builder of the invoices MUST use this function (pure, tested).
func OtherAddressForXML(c invoicecustomer.CustomerS) string {
	if c.ProvinceCode == nil || strings.TrimSpace(*c.ProvinceCode) == "" {
		return ""
	}
	if c.OtherAddress != nil {
		if text := cleanText(*c.OtherAddress); text != "" {
			return text
		}
	}
	return DefaultOtherAddress
}

// viewOf adds the screen flags to a customer.
func viewOf(c invoicecustomer.CustomerS, billingMode string) CustomerView {
	return CustomerView{
		CustomerS:           c,
		NeedsIdentification: billingMode == blinvoicecompany.BillingModeHacienda && (c.IdentificationNumber == nil || *c.IdentificationNumber == ""),
	}
}

// companyBillingMode returns the billing mode, or ErrSetupFirst.
func companyBillingMode(companyID string) (string, error) {
	mode, err := blinvoicecompany.CompanyBillingMode(companyID)
	if errors.Is(err, blinvoicecompany.ErrNoInvoicingSetup) {
		return "", ErrSetupFirst
	}
	return mode, err
}

// BGetCustomers returns the customers of the company (filters optional).
func BGetCustomers(companyID string, filter invoicecustomer.CustomerFilter) (*CustomerListView, error) {
	companyID = strings.TrimSpace(companyID)
	mode, err := companyBillingMode(companyID)
	if err != nil {
		return nil, err
	}
	status := strings.ToUpper(strings.TrimSpace(filter.Status))
	if status == "ALL" {
		status = ""
	}
	if status != "" && status != invoicecustomer.StatusActive && status != invoicecustomer.StatusInactive {
		return nil, fmt.Errorf("invalid status filter: use ACTIVE, INACTIVE or ALL")
	}
	filter.Status = status
	if runeCount(filter.Term) > 100 {
		return nil, fmt.Errorf("invalid search: up to 100 characters")
	}
	rows, err := invoicecustomer.SelectCustomers(companyID, filter)
	if err != nil {
		return nil, err
	}
	view := &CustomerListView{BillingMode: mode, Customers: make([]CustomerView, 0, len(rows))}
	for _, row := range rows {
		view.Customers = append(view.Customers, viewOf(row, mode))
	}
	view.Count = len(view.Customers)
	return view, nil
}

func userLabel(user Requester) *string {
	label := strings.TrimSpace(user.Email)
	if label == "" {
		label = strings.TrimSpace(user.UID)
	}
	if runeCount(label) > 150 {
		label = string([]rune(label)[:150])
	}
	return optionalText(label)
}

// BCreateCustomer validates and creates a customer of the company.
func BCreateCustomer(companyID string, user Requester, input CustomerInput) (*CustomerSaveResult, error) {
	companyID = strings.TrimSpace(companyID)
	mode, err := companyBillingMode(companyID)
	if err != nil {
		return nil, err
	}
	customer, err := NormalizeCustomer(input, mode)
	if err != nil {
		return nil, err
	}
	customer.CompanyID = companyID
	customer.CreatedBy = userLabel(user)
	if err := customer.Insert(); err != nil {
		if errors.Is(err, invoicecustomer.ErrDuplicateIdentification) {
			return nil, ErrDuplicateIdentification
		}
		return nil, err
	}
	return &CustomerSaveResult{BillingMode: mode, Customer: viewOf(*customer, mode)}, nil
}

// BUpdateCustomer validates and saves a customer of the company.
func BUpdateCustomer(companyID string, customerID int64, user Requester, input CustomerInput) (*CustomerSaveResult, error) {
	companyID = strings.TrimSpace(companyID)
	if customerID <= 0 {
		return nil, ErrCustomerNotFound
	}
	mode, err := companyBillingMode(companyID)
	if err != nil {
		return nil, err
	}
	customer, err := NormalizeCustomer(input, mode)
	if err != nil {
		return nil, err
	}
	customer.CustomerID = customerID
	customer.CompanyID = companyID
	customer.UpdatedBy = userLabel(user)
	if err := customer.Update(); err != nil {
		switch {
		case errors.Is(err, invoicecustomer.ErrDuplicateIdentification):
			return nil, ErrDuplicateIdentification
		case errors.Is(err, sql.ErrNoRows):
			return nil, ErrCustomerNotFound
		}
		return nil, err
	}
	return &CustomerSaveResult{BillingMode: mode, Customer: viewOf(*customer, mode)}, nil
}

// BDeleteCustomer deletes a customer of the company. Issued invoices keep
// their own copy of the receiver, so they are not affected.
func BDeleteCustomer(companyID string, customerID int64) (*invoicecustomer.CustomerS, error) {
	companyID = strings.TrimSpace(companyID)
	if customerID <= 0 {
		return nil, ErrCustomerNotFound
	}
	customer := &invoicecustomer.CustomerS{CustomerID: customerID, CompanyID: companyID}
	if err := customer.Select(); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrCustomerNotFound
		}
		return nil, err
	}
	if err := customer.Delete(); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrCustomerNotFound
		}
		return nil, err
	}
	return customer, nil
}
