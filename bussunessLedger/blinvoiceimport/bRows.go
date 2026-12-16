package blinvoiceimport

import (
	"fmt"
	"math/big"
	"regexp"
	"strings"

	"github.com/milbertk/invsys/bussunessLedger/blinvoicecustomer"
	"github.com/milbertk/invsys/bussunessLedger/blinvoiceissued"
	"github.com/milbertk/invsys/bussunessLedger/blinvoiceproduct"
	"github.com/milbertk/invsys/dataBasesLedger/invoicecustomer"
	"github.com/milbertk/invsys/dataBasesLedger/invoiceproduct"
)

// One row of the file -> the body of POST .../issued-documents (invsys #30).
// The row only fills the document: every rule is checked by
// blinvoiceissued (BValidateDocument now, BIssueDocument when it is issued).

// SourceImport: the source of the imported documents (with the reference as
// external ID, a sale is invoiced only once, #29).
const SourceImport = "IMPORT"

// lookups: what a row needs from the database (replaced in tests).
type lookups struct {
	electronic    bool
	customerByID  func(idType, idNumber string) (*invoicecustomer.CustomerS, error)
	productByCode func(code string) (*invoiceproduct.ProductS, error)
	cabysCheck    func(code string) (blinvoiceproduct.CabysCheck, error)
	// brandByName (invsys #45): the id of an active brand of the company by
	// its name (upper / lower case and spaces ignored); multiBrand false =
	// the Brand column can not be used. nil = no brands.
	brandByName func(name string) (int64, bool)
	multiBrand  bool
}

// rowResult: the document of a row and what the import adds to the answer.
type rowResult struct {
	Input        blinvoiceissued.IssueInput
	SavedCustom  bool   // a customer of Customers
	NewCustomer  bool   // the customer of the row will be saved in Customers
	CustomerName string // for the table of the screen
	CustomerID   string
	Description  string
	Warnings     []string
}

// rowError: a problem of the row (shown in the table, the row is not issued).
type rowError struct{ message string }

func (e rowError) Error() string { return e.message }

func rowFail(format string, args ...any) error {
	return rowError{message: fmt.Sprintf(format, args...)}
}

// buildRow turns the values of a row into a document (values by column key).
func buildRow(values map[string]string, lk lookups, saveCustomers bool) (*rowResult, error) {
	r := &rowResult{}
	in := &r.Input
	in.Source = SourceImport
	in.ExternalID = values[colReference]
	if in.ExternalID == "" {
		return nil, rowFail("write the reference (your number of the sale)")
	}

	// Customer.
	idNumber := values[colID]
	var err error
	if idNumber != "" {
		if err = r.setCustomer(values, lk, saveCustomers); err != nil {
			return nil, err
		}
	} else {
		name, email := values[colName], values[colEmail]
		switch {
		case !lk.electronic && name != "":
			in.Receiver = &blinvoicecustomer.CustomerInput{Name: name, Email: email, Phone: cleanPhone(values[colPhone])}
			r.CustomerName = name
		case email != "":
			in.ReceiptEmail = email
		}
		if lk.electronic && name != "" {
			r.Warnings = append(r.Warnings, "without the customer ID the document has no customer (the name is not used)")
		}
	}

	// Document type.
	typ, warning, err := documentTypeOf(values[colDocumentType], lk.electronic, idNumber != "")
	if err != nil {
		return nil, err
	}
	in.DocumentType = typ
	if warning != "" {
		r.Warnings = append(r.Warnings, warning)
	}

	// Conditions.
	in.Currency = currencyOf(values[colCurrency])
	if in.ExchangeRate, err = numberOf(values[colExchangeRate], "exchange rate"); err != nil {
		return nil, err
	}
	in.SaleCondition = codeOf(values[colSaleCondition], saleConditionWords)
	if days := values[colCreditDays]; days != "" {
		n, err := wholeNumber(days, "credit days")
		if err != nil {
			return nil, err
		}
		in.CreditDays = &n
	}
	in.PaymentMethod = codeOf(values[colPaymentMethod], paymentWords)
	in.Notes = values[colNotes]

	// The brand (invsys #45): empty = the brand of the branch, or the company.
	if name := strings.Join(strings.Fields(values[colBrand]), " "); name != "" {
		if !lk.multiBrand || lk.brandByName == nil {
			return nil, rowFail("the column Brand needs Multi-brand on (Settings > Brands)")
		}
		id, ok := lk.brandByName(name)
		if !ok {
			return nil, rowFail("the brand %q is not an active brand of the company (Settings > Brands)", name)
		}
		in.BrandID = &id
	}

	// The line.
	line, err := r.buildLine(values, lk, in.Currency)
	if err != nil {
		return nil, err
	}
	in.Lines = []blinvoiceissued.LineInput{line}
	return r, nil
}

// setCustomer: the saved customer with that ID, or the data of the row.
func (r *rowResult) setCustomer(values map[string]string, lk lookups, saveCustomers bool) error {
	idType := values[colIDType]
	if idType == "" {
		idType = blinvoicecustomer.IdentificationTypeOf(values[colID])
		if idType == "" {
			return rowFail("write the customer ID type (01 física, 02 jurídica, 03 DIMEX, 04 NITE, 05 foreign, 06 not a taxpayer)")
		}
	}
	idType, idNumber, err := blinvoicecustomer.NormalizeIdentification(idType, values[colID], "identification")
	if err != nil {
		return rowFail("%s", identificationProblem(err))
	}
	r.CustomerID = idNumber
	saved, err := lk.customerByID(idType, idNumber)
	if err != nil {
		return err
	}
	if saved != nil {
		id := saved.CustomerID
		r.Input.CustomerID = &id
		r.SavedCustom = true
		r.CustomerName = saved.Name
		return nil
	}
	name := values[colName]
	if name == "" {
		return rowFail("the customer %s is not in Customers: write its name", idNumber)
	}
	r.Input.Receiver = &blinvoicecustomer.CustomerInput{
		IdentificationType:   idType,
		IdentificationNumber: idNumber,
		Name:                 name,
		Email:                values[colEmail],
		Phone:                cleanPhone(values[colPhone]),
		EconomicActivityCode: values[colActivity],
	}
	r.Input.SaveCustomer = saveCustomers
	r.NewCustomer = saveCustomers
	r.CustomerName = name
	return nil
}

// identificationProblem: "invalid identificationNumber: a cédula ..." ->
// "customer ID: a cédula ...".
func identificationProblem(err error) string {
	message := err.Error()
	field := "customer ID"
	if strings.Contains(message, "identificationType") {
		field = "customer ID type"
	}
	if _, rest, ok := strings.Cut(message, ": "); ok {
		message = rest
	} else if strings.Contains(message, "is required") {
		message = "it is required"
	}
	return field + ": " + message
}

// buildLine: the product of the company (by code) and / or the data of the row.
func (r *rowResult) buildLine(values map[string]string, lk lookups, currency string) (blinvoiceissued.LineInput, error) {
	line := blinvoiceissued.LineInput{
		CabysCode:     values[colCabys],
		Description:   values[colDescription],
		UnitOfMeasure: values[colUnit],
	}
	code := values[colProductCode]
	var product *invoiceproduct.ProductS
	if code != "" {
		found, err := lk.productByCode(code)
		if err != nil {
			return line, err
		}
		switch {
		case found == nil && (line.CabysCode == "" && lk.electronic || line.Description == "" || values[colUnitPrice] == ""):
			return line, rowFail("the product %s is not in Products: fix the code, or write the CABYS, the description and the price", code)
		case found == nil:
			r.Warnings = append(r.Warnings, fmt.Sprintf("the product %s is not in Products: the line uses the data of the file", code))
			line.Code = code
		case found.Status != invoiceproduct.StatusActive:
			return line, rowFail("the product %s is inactive (Products)", found.Code)
		default:
			product = found
			id := found.ProductID
			line.ProductID = &id
		}
	} else {
		if line.CabysCode == "" && lk.electronic {
			return line, rowFail("write the CABYS code or a product code")
		}
		if line.Description == "" {
			return line, rowFail("write the description")
		}
	}
	r.Description = line.Description
	if r.Description == "" && product != nil {
		r.Description = product.Description
	}

	// Unit: the product's, else by the CABYS code.
	if line.UnitOfMeasure == "" && product == nil {
		line.UnitOfMeasure = "Unid"
		if line.CabysCode != "" && blinvoiceproduct.IsServiceCabys(line.CabysCode) {
			line.UnitOfMeasure = "Sp"
		}
	}

	var err error
	if line.Quantity, err = numberOf(values[colQuantity], "quantity"); err != nil {
		return line, err
	}
	if line.Quantity == "" {
		line.Quantity = "1"
	}
	if line.Discount, err = numberOf(values[colDiscount], "discount"); err != nil {
		return line, err
	}

	// VAT: the row, the product, or Hacienda's catalog for the CABYS code.
	if vat := values[colVat]; vat != "" {
		if line.TaxRateCode, err = vatCode(vat); err != nil {
			return line, err
		}
	} else if product == nil {
		if line.TaxRateCode, err = catalogVat(line.CabysCode, lk); err != nil {
			return line, err
		}
		if line.TaxRateCode != "" {
			r.Warnings = append(r.Warnings, fmt.Sprintf("VAT %s %% taken from Hacienda's catalog for the CABYS code %s", rateLabel(line.TaxRateCode), line.CabysCode))
		}
	}

	// Price: the row (without VAT, or with it), else the product's.
	price := values[colUnitPrice]
	switch {
	case price != "":
		if line.UnitPrice, err = numberOf(price, "unit price"); err != nil {
			return line, err
		}
		includes, err := yesNo(values[colIncludesVat])
		if err != nil {
			return line, err
		}
		if includes {
			rateCode := line.TaxRateCode
			if rateCode == "" && product != nil && product.IvaRateCode != nil {
				rateCode = strings.TrimSpace(*product.IvaRateCode)
			}
			if line.UnitPrice, err = withoutVat(line.UnitPrice, rateCode); err != nil {
				return line, err
			}
		}
	case product != nil:
		productCurrency := strings.ToUpper(strings.TrimSpace(product.Currency))
		if productCurrency == "" {
			productCurrency = "CRC"
		}
		if productCurrency != currency {
			return line, rowFail("the price of the product %s is in %s and the invoice in %s: write the unit price", product.Code, productCurrency, currency)
		}
		line.UnitPrice = blinvoiceissued.Number(trimZeros(big.NewRat(0, 1).SetFloat64(product.UnitPrice).FloatString(5)))
	default:
		return line, rowFail("write the unit price")
	}
	return line, nil
}

// catalogVat: the VAT code of the rate of the CABYS code in Hacienda's catalog.
func catalogVat(cabys string, lk lookups) (string, error) {
	if cabys == "" || !cabysCodePattern.MatchString(cabys) || lk.cabysCheck == nil {
		return "", rowFail("write the VAT rate")
	}
	check, err := lk.cabysCheck(cabys)
	if err != nil {
		return "", err
	}
	switch {
	case check.Status == blinvoiceproduct.CabysNotFound:
		return "", rowFail("the CABYS code %s is not in Hacienda's catalog (search it with \"Search CABYS\")", cabys)
	case check.TaxRate == nil:
		return "", rowFail("write the VAT rate (Hacienda's catalog did not answer for the CABYS code %s)", cabys)
	}
	rate := new(big.Rat).SetFloat64(*check.TaxRate)
	if rate == nil {
		return "", rowFail("write the VAT rate")
	}
	code, ok := percentCodes[trimZeros(rate.FloatString(2))]
	if !ok {
		return "", rowFail("write the VAT rate (the catalog has %s %% for the CABYS code %s)", trimZeros(rate.FloatString(2)), cabys)
	}
	return code, nil
}

var cabysCodePattern = regexp.MustCompile(`^[0-9]{13}$`)

// ---- values (pure, tested) ----

// documentTypeOf: the type of the row (01, 04 or the internal invoice).
func documentTypeOf(value string, electronic, hasID bool) (string, string, error) {
	key := headerName(value)
	typ := ""
	switch key {
	case "":
	case "1", "01", "fe", "factura", "invoice", "facturaelectronica", "electronicinvoice":
		typ = blinvoiceissued.TypeInvoice
	case "4", "04", "te", "tiquete", "ticket", "tiqueteelectronico", "electronicticket":
		typ = blinvoiceissued.TypeTicket
	case "in", "interna", "internal", "facturainterna", "internalinvoice":
		typ = blinvoiceissued.TypeInternal
	default:
		return "", "", rowFail("document type %q: the import makes invoices (01), tickets (04) and internal invoices; notes, purchase and export invoices are made in their screens", value)
	}
	if !electronic {
		if typ == blinvoiceissued.TypeInvoice || typ == blinvoiceissued.TypeTicket {
			return blinvoiceissued.TypeInternal, "the company has no electronic invoice: it is made as an internal invoice", nil
		}
		return blinvoiceissued.TypeInternal, "", nil
	}
	switch typ {
	case blinvoiceissued.TypeInternal:
		return "", "", rowFail("your company uses electronic invoice: use 01 (invoice) or 04 (ticket)")
	case "":
		if hasID {
			return blinvoiceissued.TypeInvoice, "", nil
		}
		return blinvoiceissued.TypeTicket, "", nil
	}
	return typ, "", nil
}

// currencyOf: CRC / USD from the usual ways to write them ("" = CRC).
func currencyOf(value string) string {
	switch strings.ToLower(strings.ReplaceAll(strings.TrimSpace(value), " ", "")) {
	case "", "crc", "colones", "colon", "₡", "¢":
		return "CRC"
	case "usd", "us$", "$", "dolares", "dólares", "dolar", "dólar", "dollars", "dollar":
		return "USD"
	}
	return strings.ToUpper(strings.TrimSpace(value))
}

var saleConditionWords = map[string]string{
	"contado": "01", "cash": "01", "credito": "02", "credit": "02",
}

var paymentWords = map[string]string{
	"efectivo": "01", "cash": "01", "tarjeta": "02", "card": "02", "cheque": "03", "check": "03",
	"transferencia": "04", "transfer": "04", "deposito": "04", "depositobancario": "04",
	"recaudadoporterceros": "05", "sinpe": "06", "sinpemovil": "06", "plataformadigital": "07", "digitalplatform": "07",
}

var digitsOnly = regexp.MustCompile(`^[0-9]{1,2}$`)

// codeOf: "1" -> "01", a known word -> its code, anything else as written.
func codeOf(value string, words map[string]string) string {
	value = strings.TrimSpace(value)
	if digitsOnly.MatchString(value) {
		if len(value) == 1 {
			return "0" + value
		}
		return value
	}
	if code, ok := words[headerName(value)]; ok {
		return code
	}
	return value
}

// percentCodes: VAT % -> Hacienda's code (0 % has several codes: the row
// must write the code).
var percentCodes = map[string]string{"13": "08", "8": "07", "4": "04", "2": "03", "1": "02", "0.5": "09"}

var codeRates = map[string]string{
	"01": "0", "02": "1", "03": "2", "04": "4", "05": "0", "06": "4", "07": "8", "08": "13", "09": "0.5", "10": "0", "11": "0",
}

var vatCodePattern = regexp.MustCompile(`^(0[1-9]|1[01])$`)

// vatCode: a code with 2 digits (01-11) or a percentage (13, 13 %, 0.13 of
// an Excel cell with format %).
func vatCode(value string) (string, error) {
	value = strings.TrimSpace(value)
	if vatCodePattern.MatchString(value) {
		return value, nil
	}
	text, err := decimalText(strings.TrimSuffix(strings.TrimSpace(value), "%"))
	if err != nil {
		return "", rowFail("VAT rate %q: write a percentage (13, 4, 2, 1, 0.5, 8) or Hacienda's code (01-11)", value)
	}
	rate, _ := new(big.Rat).SetString(text)
	one := big.NewRat(1, 1)
	if rate.Sign() > 0 && rate.Cmp(one) < 0 && rate.Cmp(big.NewRat(1, 2)) != 0 {
		rate.Mul(rate, big.NewRat(100, 1)) // 0.13 = 13 %
	}
	if rate.Sign() == 0 {
		return "", rowFail("VAT 0 %%: write Hacienda's code (01 tarifa 0 %%, 05 transitorio 0 %%, 10 exenta or 11 0 %% sin derecho a crédito)")
	}
	code, ok := percentCodes[trimZeros(rate.FloatString(2))]
	if !ok {
		return "", rowFail("VAT rate %q does not exist: use 13, 8, 4, 2, 1 or 0.5 (or Hacienda's code)", value)
	}
	return code, nil
}

// rateLabel: "08" -> "13".
func rateLabel(code string) string { return codeRates[code] }

// withoutVat: a price with VAT -> without it (5 decimals).
func withoutVat(price blinvoiceissued.Number, rateCode string) (blinvoiceissued.Number, error) {
	rateText, ok := codeRates[rateCode]
	if !ok {
		return "", rowFail("\"Price includes VAT\" needs the VAT rate")
	}
	value, ok := new(big.Rat).SetString(string(price))
	if !ok {
		return "", rowFail("the unit price is not a number")
	}
	rate, _ := new(big.Rat).SetString(rateText)
	divisor := new(big.Rat).Add(big.NewRat(1, 1), new(big.Rat).Quo(rate, big.NewRat(100, 1)))
	return blinvoiceissued.Number(trimZeros(new(big.Rat).Quo(value, divisor).FloatString(5))), nil
}

// yesNo: sí / si / yes / y / s / true / 1 / x -> true; no / n / false / 0 / "" -> false.
func yesNo(value string) (bool, error) {
	switch headerName(value) {
	case "si", "s", "yes", "y", "true", "1", "x", "verdadero":
		return true, nil
	case "", "no", "n", "false", "0", "falso":
		return false, nil
	}
	return false, rowFail("\"Price includes VAT\": write yes or no")
}

// numberOf: a number of the file -> the text of blinvoiceissued.Number.
func numberOf(value, field string) (blinvoiceissued.Number, error) {
	if strings.TrimSpace(value) == "" {
		return "", nil
	}
	text, err := decimalText(value)
	if err != nil {
		return "", rowFail("%s: %q is not a number", field, value)
	}
	return blinvoiceissued.Number(text), nil
}

// wholeNumber: a whole number (credit days).
func wholeNumber(value, field string) (int, error) {
	text, err := decimalText(value)
	if err != nil {
		return 0, rowFail("%s: %q is not a number", field, value)
	}
	rate, _ := new(big.Rat).SetString(text)
	if !rate.IsInt() || !rate.Num().IsInt64() || rate.Num().Int64() > 99999 || rate.Num().Int64() < 0 {
		return 0, rowFail("%s: write a whole number of days", field)
	}
	return int(rate.Num().Int64()), nil
}

var (
	decimalPattern   = regexp.MustCompile(`^-?[0-9]+(\.[0-9]+)?$`)
	thousandsPattern = map[byte]*regexp.Regexp{
		'.': regexp.MustCompile(`^-?[0-9]{1,3}(\.[0-9]{3})+$`),
		',': regexp.MustCompile(`^-?[0-9]{1,3}(,[0-9]{3})+$`),
	}
)

// decimalText reads 1234.5, 1234,5, 1.234,50, 1,234.50, ₡ 1 234 -> "1234.5"
// style text: the last of . and , is the decimal mark; a mark repeated is a
// thousands separator (groups of 3 digits) (pure, tested).
func decimalText(value string) (string, error) {
	clean := strings.NewReplacer(" ", "", "\u00A0", "", "₡", "", "¢", "", "$", "", "'", "").Replace(strings.TrimSpace(value))
	dots, commas := strings.Count(clean, "."), strings.Count(clean, ",")
	var decimal, thousands byte
	switch {
	case dots > 0 && commas > 0:
		if strings.LastIndex(clean, ",") > strings.LastIndex(clean, ".") {
			decimal, thousands = ',', '.'
		} else {
			decimal, thousands = '.', ','
		}
	case commas == 1:
		decimal = ','
	case commas > 1:
		thousands = ','
	case dots == 1:
		decimal = '.'
	case dots > 1:
		thousands = '.'
	}
	whole, fraction := clean, ""
	if decimal != 0 {
		i := strings.LastIndexByte(clean, decimal)
		whole, fraction = clean[:i], clean[i+1:]
	}
	if thousands != 0 && strings.IndexByte(whole, thousands) >= 0 {
		if !thousandsPattern[thousands].MatchString(whole) {
			return "", fmt.Errorf("%q is not a number", value)
		}
		whole = strings.ReplaceAll(whole, string(thousands), "")
	}
	clean = whole
	if decimal != 0 {
		clean += "." + fraction
	}
	if !decimalPattern.MatchString(clean) {
		return "", fmt.Errorf("%q is not a number", value)
	}
	return clean, nil
}

// trimZeros: "13.00" -> "13", "0.50" -> "0.5".
func trimZeros(text string) string {
	if !strings.Contains(text, ".") {
		return text
	}
	text = strings.TrimRight(text, "0")
	return strings.TrimSuffix(text, ".")
}

// cleanPhone: digits only, without the 506 of Costa Rica.
func cleanPhone(value string) string {
	var b strings.Builder
	for _, r := range value {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	phone := b.String()
	if len(phone) == 11 && strings.HasPrefix(phone, "506") {
		phone = phone[3:]
	}
	return phone
}
