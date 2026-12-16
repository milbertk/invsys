package blinvoiceissued

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/milbertk/invsys/bussunessLedger/blinvoicebrand"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicecashregister"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicecompany"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicecustomer"
	"github.com/milbertk/invsys/bussunessLedger/blinvoiceproduct"
	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
	"github.com/milbertk/invsys/dataBasesLedger/invoicecustomer"
	"github.com/milbertk/invsys/dataBasesLedger/invoiceissued"
	"github.com/milbertk/invsys/dataBasesLedger/invoiceothercharge"
	"github.com/milbertk/invsys/dataBasesLedger/invoiceproduct"
)

// Issue a document (invsys #21, 2026-12-02): the server checks everything,
// calculates the amounts, gives the internal number, the consecutive and the
// key, makes the v4.4 XML and saves it all in ONE transaction. An electronic
// document is then signed and sent to Hacienda in the background (#24,
// bSend.go): the save does not wait for Hacienda.

// Issuer is the signed-in user who issues (validated by the security
// middleware): the role decides the cash registers he can use (#26).
type Issuer struct {
	UID   string
	Email string
	Role  string
}

// IssueInput is the body of POST .../issued-documents.
type IssueInput struct {
	DocumentType   string `json:"documentType"`
	CashRegisterID *int64 `json:"cashRegisterId"` // null = the suggested register (#26); required for another system (#43)
	Channel        string `json:"channel"`        // "" | POS: the point of sale (#28, needs the open shift) | VOICE: Invoice by voice (#43)
	ReceiptEmail   string `json:"receiptEmail"`   // POS: e-mail for the PDF / XML when the document has none (#28)
	CustomerID     *int64 `json:"customerId"`
	// Receiver: the customer data sent with the document instead of a saved
	// customer (other systems, #29); SaveCustomer also saves it in Customers.
	Receiver     *blinvoicecustomer.CustomerInput `json:"receiver"`
	SaveCustomer bool                             `json:"saveCustomer"`
	// Source: the system that sends the document ("" = INVSYS, the screens);
	// ExternalID: its ID of the sale, invoiced only once (#29).
	Source             string          `json:"source"`
	ExternalID         string          `json:"externalId"`
	SaleCondition      string          `json:"saleCondition"`
	SaleConditionOther string          `json:"saleConditionOther"`
	CreditDays         *int            `json:"creditDays"`
	PaymentMethod      string          `json:"paymentMethod"` // one payment (before #27; ignored with payments)
	PaymentMethodOther string          `json:"paymentMethodOther"`
	Payments           []PaymentInput  `json:"payments"` // up to 4 (#27, bPayments.go)
	Currency           string          `json:"currency"`
	ExchangeRate       Number          `json:"exchangeRate"`
	Lines              []LineInput     `json:"lines"`
	OtherCharges       []ChargeInput   `json:"otherCharges"`
	Reference          *ReferenceInput `json:"reference"`
	Notes              string          `json:"notes"`
	// ExonerationID: an exoneration document of the customer (Customers ->
	// Exonerations, invsys #41) for every line with VAT.
	ExonerationID *int64 `json:"exonerationId"`
	// BrandID: a brand of the company (Brands, invsys #44; needs Multi-brand).
	// null = the default brand of the branch of the register, or the company.
	BrandID *int64 `json:"brandId"`
	// ConfirmSecondShift (invsys #52): the user confirmed that this sale opens
	// a second register (a register that controls shifts, while he has one open).
	ConfirmSecondShift bool `json:"confirmSecondShift"`
}

// LineInput is one line typed on the screen.
type LineInput struct {
	ProductID     *int64 `json:"productId"`
	Code          string `json:"code"`
	CabysCode     string `json:"cabysCode"`
	Description   string `json:"description"`
	Quantity      Number `json:"quantity"`
	UnitOfMeasure string `json:"unitOfMeasure"`
	UnitPrice     Number `json:"unitPrice"` // without tax
	Discount      Number `json:"discount"`  // amount
	TaxRateCode   string `json:"taxRateCode"`
	TariffCode    string `json:"tariffCode"` // PartidaArancelaria, 12 digits (export; empty = the product's) (#23)
	// SourceLine: a credit note that credits this line of the referenced
	// document (Choose items, #23): only the quantity is used, everything
	// else comes from that line.
	SourceLine *int `json:"sourceLine"`
}

// ChargeInput is one other charge (chargeId = from the catalog).
type ChargeInput struct {
	ChargeID    *int64 `json:"chargeId"`
	ChargeType  string `json:"chargeType"`
	Description string `json:"description"`
	Percentage  Number `json:"percentage"` // > 0: percentage of the net sale
	Amount      Number `json:"amount"`     // used when there is no percentage
	// SourceCharge: a credit note that credits this other charge of the
	// referenced document (#23): a percentage keeps its percentage, a fixed
	// amount credits the amount typed.
	SourceCharge *int `json:"sourceCharge"`
}

// ReferenceInput points to another document: one of invsys (issuedId) or a
// typed one (type, number and date).
type ReferenceInput struct {
	IssuedID          *int64 `json:"issuedId"`
	DocumentType      string `json:"documentType"`      // TipoDocIR (typed reference)
	DocumentTypeOther string `json:"documentTypeOther"` // TipoDocRefOTRO (99)
	Number            string `json:"number"`
	IssueDate         string `json:"issueDate"` // YYYY-MM-DD
	Code              string `json:"code"`
	CodeOther         string `json:"codeOther"` // CodigoReferenciaOTRO (99)
	Reason            string `json:"reason"`
}

// prepared is a document ready to save.
type prepared struct {
	CompanyID    string
	UserID       string
	UserEmail    string
	Type         string
	Electronic   bool
	Category     string
	Purpose      string
	Company      *companyData
	CustomerID   *int64
	Counterpart  *party
	Condition    string
	ConditionTxt string
	CreditDays   *int
	Payment      string
	PaymentTxt   string
	Payments     []paymentData // #27: up to 4 (amounts checked in save)
	// paymentsOf: a cancellation note takes the payments of its document in
	// proportion to its own total (#27).
	paymentsOf   *paymentsOfDocument
	Currency     string
	ExchangeRate int64
	Lines        []lineData
	Charges      []chargeData
	Reference    *referenceData
	Referenced   *invoiceissued.IssuedDocumentS // the document of invsys it points to
	Notes        string
	Now          time.Time
	// Register: the cash register (branch + terminal of the consecutive) and
	// the open shift of the user on it (#26).
	Register *blinvoicecashregister.RegisterChoice
	// ReceiptEmail: the e-mail typed at the point of sale (#28).
	ReceiptEmail string
	// #29: the system that sends the document and its ID of the sale; the
	// receiver sent with the document (saved in Customers when asked); the
	// warnings of the answer (the document is saved anyway).
	SourceSystem   string
	ExternalID     string
	InlineReceiver bool
	// Channel: where the document was made, FORM | POS | VOICE | IMPORT |
	// EXTERNAL (with SourceSystem: its origin, #43).
	Channel        string
	receiverToSave *invoicecustomer.CustomerS
	Warnings       []string

	// The referenced document, for the lines and charges of a credit note
	// linked to it (#23, loaded once by loadSource).
	sourceLines   map[int]invoiceissued.IssuedLineS
	sourceCharges map[int]invoiceissued.IssuedChargeS
	sourceBalance *balanceData
	// reactivatedID: the document that is active again when a debit note
	// cancels the credit note that cancelled it (#23).
	reactivatedID *int64
	// ExonerationID: the exoneration of the customer used by the lines (#41).
	ExonerationID *int64
	// Brand: the brand of the company the document is issued with (#44; nil
	// = the company itself). Its trade name goes in Emisor/NombreComercial.
	Brand *blinvoicebrand.Snapshot
}

var (
	cabysPattern  = regexp.MustCompile(`^[0-9]{13}$`)
	tariffPattern = regexp.MustCompile(`^[0-9]{12}$`)
	datePattern   = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}$`)
)

// BIssueDocument checks and saves a new document of the company.
func BIssueDocument(companyID string, user Issuer, input IssueInput) (*DocumentView, error) {
	p, err := prepareDocument(companyID, user, input)
	if err != nil {
		return nil, err
	}
	return p.save()
}

// prepareDocument checks a new document and leaves it ready to save (also
// used by BValidateDocument, the import of invoices, #30).
func prepareDocument(companyID string, user Issuer, input IssueInput) (*prepared, error) {
	documentType := NormalizeType(input.DocumentType)
	rule, ok := typeRules[documentType]
	if !ok {
		return nil, invalid("unknown document type %q", input.DocumentType)
	}
	// #43: a document of another system uses the cash register of its
	// cashier (copied from Aleph Invoicing) and no Aleph Invoicing shift.
	source, _, err := normalizeSource(input.Source, input.ExternalID)
	if err != nil {
		return nil, err
	}
	fromSystem := invoiceissued.ChannelOf(source, "") == invoiceissued.ChannelExternal
	if fromSystem && strings.TrimSpace(input.Channel) != "" {
		return nil, invalid("channel: a document sent by another system has no channel (its origin is the source %s)", source)
	}
	if fromSystem && (input.CashRegisterID == nil || *input.CashRegisterID <= 0) {
		return nil, invalid("cashRegisterId: a document sent by another system needs the cash register of its cashier (copy the cash registers of Aleph Invoicing: GET .../invoicing/cash-registers)")
	}
	p, err := prepareHeaderFor(companyID, user, documentType, input.CashRegisterID, fromSystem)
	if err != nil {
		return nil, err
	}
	if p.Register != nil {
		p.Register.ConfirmSecondShift = input.ConfirmSecondShift // #52
	}
	if err := p.setChannel(input); err != nil { // #28
		return nil, err
	}
	if err := p.setSource(input); err != nil { // #29
		return nil, err
	}
	if err := p.setOrigin(); err != nil { // #43
		return nil, err
	}

	// Customer / supplier.
	if input.CustomerID != nil {
		customer, counterpart, err := loadCustomer(companyID, *input.CustomerID)
		if err != nil {
			return nil, err
		}
		if documentType == TypePurchase && !customer.IsSupplier {
			return nil, invalid("%s is not marked as a supplier (Customers)", customer.Name)
		}
		p.CustomerID, p.Counterpart = &customer.CustomerID, counterpart
	}
	if err := p.setInlineReceiver(input); err != nil { // #29
		return nil, err
	}

	// Reference (it may also give the customer of a note).
	if err := p.resolveReference(input.Reference, rule); err != nil {
		return nil, err
	}
	if err := p.sameCustomerAsReferenced(); err != nil {
		return nil, err
	}
	if err := p.setBrand(input.BrandID); err != nil { // #44
		return nil, err
	}
	if err := p.checkCounterpart(rule); err != nil {
		return nil, err
	}

	if err := p.setConditions(input, rule); err != nil {
		return nil, err
	}
	if err := p.setLines(input.Lines); err != nil {
		return nil, err
	}
	if err := p.setExoneration(input.ExonerationID); err != nil { // #41
		return nil, err
	}
	if err := p.setCharges(input.OtherCharges); err != nil {
		return nil, err
	}
	p.Notes = strings.TrimSpace(input.Notes)
	if len([]rune(p.Notes)) > 500 {
		return nil, invalid("notes: maximum 500 characters")
	}
	return p, nil
}

// prepareHeader checks the billing mode, loads the company and chooses the
// cash register (its branch and terminal go in the consecutive, #26).
func prepareHeader(companyID string, user Issuer, documentType string, registerID *int64) (*prepared, error) {
	return prepareHeaderFor(companyID, user, documentType, registerID, false)
}

// prepareHeaderFor: fromSystem = the document is sent by another system
// (#43): the register asked is used and no shift of Aleph Invoicing.
func prepareHeaderFor(companyID string, user Issuer, documentType string, registerID *int64, fromSystem bool) (*prepared, error) {
	companyID = strings.TrimSpace(companyID)
	mode, err := blinvoicecompany.CompanyBillingMode(companyID)
	if errors.Is(err, blinvoicecompany.ErrNoInvoicingSetup) {
		return nil, setupMissing("the company has no invoicing setup")
	}
	if err != nil {
		return nil, err
	}
	if !typeAllowed(mode, documentType) {
		return nil, ErrTypeNotAllowed
	}
	electronic := mode == modeHacienda
	company, err := loadCompany(companyID, electronic)
	if err != nil {
		return nil, err
	}
	requester := blinvoicecashregister.Requester{UID: user.UID, Email: user.Email, Role: user.Role}
	var register *blinvoicecashregister.RegisterChoice
	if fromSystem && registerID != nil { // #43
		register, err = blinvoicecashregister.ResolveRegisterForSystem(companyID, requester, *registerID)
	} else {
		register, err = blinvoicecashregister.ResolveRegister(companyID, requester, registerID)
	}
	if err != nil {
		return nil, err
	}
	company.Branch, company.Terminal = register.BranchCode, register.TerminalCode
	return &prepared{
		CompanyID:  companyID,
		UserID:     strings.TrimSpace(user.UID),
		UserEmail:  strings.TrimSpace(user.Email),
		Register:   register,
		Type:       documentType,
		Electronic: electronic,
		Company:    company,
		Category:   categoryFor(documentType, nil, ""),
		Purpose:    invoiceissued.PurposeNormal,
		Channel:    invoiceissued.ChannelForm,
		Now:        time.Now(),
	}, nil
}

// checkCounterpart: the customer rules of the type.
func (p *prepared) checkCounterpart(rule typeRule) error {
	c := p.Counterpart
	if c == nil {
		if rule.ReceiverNeeded {
			if p.Type == TypePurchase {
				return invalid("choose the supplier")
			}
			return invalid("choose the customer")
		}
		return nil
	}
	if !p.Electronic {
		return nil
	}
	// v4.4: identification type 06 "No contribuyente" is only the seller of
	// used goods in a purchase invoice (and its notes) (#23).
	if c.IDType == "06" && p.Category != CategoryPurchase {
		return invalid("identification type 06 (not a taxpayer) is only for the supplier of a purchase invoice")
	}
	name := len([]rune(c.Name))
	if p.Category == CategoryPurchase {
		// The supplier is the XML Emisor: name 5 to 100 and an identification.
		if name < 5 || name > 100 {
			return invalid("the supplier name must have 5 to 100 characters")
		}
		if c.ID == "" {
			return invalid("the supplier needs an identification")
		}
		return nil
	}
	if name < 3 || name > 100 {
		return invalid("the customer name must have 3 to 100 characters")
	}
	if p.Type == TypeInvoice && c.ID == "" {
		return invalid("an electronic invoice needs a customer with identification (use a ticket for a final consumer)")
	}
	return nil
}

// setConditions checks sale condition, payment and currency.
func (p *prepared) setConditions(input IssueInput, rule typeRule) error {
	p.Condition = strings.TrimSpace(input.SaleCondition)
	if p.Condition == "" {
		p.Condition = "01"
	}
	if !listHas(rule.SaleConditions, p.Condition) {
		return invalid("sale condition %s is not valid for this document", p.Condition)
	}
	if p.Condition == "99" {
		p.ConditionTxt = strings.TrimSpace(input.SaleConditionOther)
		if n := len([]rune(p.ConditionTxt)); n < 5 || n > 100 {
			return invalid("describe the sale condition (5 to 100 characters)")
		}
	}
	if creditCondition(p.Condition) {
		if input.CreditDays == nil || *input.CreditDays < 1 || *input.CreditDays > 99999 {
			return invalid("write the credit term in days")
		}
		days := *input.CreditDays
		p.CreditDays = &days
	}

	// Payments (#27): up to 4, or the single payment method of before.
	payments, err := readPayments(input.Payments, input.PaymentMethod, input.PaymentMethodOther, p.Condition)
	if err != nil {
		return err
	}
	p.Payments = payments
	p.Payment, p.PaymentTxt = "", ""
	if len(payments) > 0 {
		p.Payment, p.PaymentTxt = payments[0].Method, payments[0].Other
	}

	p.Currency = strings.ToUpper(strings.TrimSpace(input.Currency))
	exchangeRate := input.ExchangeRate
	// A note uses the currency of its document and, unless another rate is
	// typed, its exchange rate (the amounts in colones match) (#23).
	if original := p.Referenced; original != nil && (p.Type == TypeCreditNote || p.Type == TypeDebitNote) {
		if p.Currency == "" {
			p.Currency = original.Currency
		}
		if p.Currency != original.Currency {
			return invalid("a note uses the currency of its document (%s)", original.Currency)
		}
		if exchangeRate.isEmpty() {
			exchangeRate = Number(original.ExchangeRate)
		}
	}
	switch p.Currency {
	case "", "CRC":
		p.Currency, p.ExchangeRate = "CRC", moneyScale
	case "USD":
		rate, err := exchangeRate.units(moneyDecimals)
		if err != nil || rate <= 0 {
			return invalid("write the exchange rate of %s", p.Currency)
		}
		p.ExchangeRate = rate
	default:
		return invalid("currency %s is not available (CRC or USD)", p.Currency)
	}
	return nil
}

// setLines checks the lines and applies the products of the catalog.
func (p *prepared) setLines(inputs []LineInput) error {
	if len(inputs) == 0 {
		return invalid("add at least one line")
	}
	if len(inputs) > 1000 {
		return invalid("maximum 1000 lines")
	}
	products := map[int64]*invoiceproduct.ProductS{}
	p.Lines = make([]lineData, 0, len(inputs))
	for i, in := range inputs {
		label := lineLabel(i)
		if in.SourceLine != nil {
			line, err := p.lineFromSource(label, *in.SourceLine, in.Quantity)
			if err != nil {
				return err
			}
			p.Lines = append(p.Lines, line)
			continue
		}
		line := lineData{
			Code:        strings.TrimSpace(in.Code),
			Cabys:       strings.TrimSpace(in.CabysCode),
			Description: strings.Join(strings.Fields(in.Description), " "),
			Unit:        strings.TrimSpace(in.UnitOfMeasure),
			RateCode:    strings.TrimSpace(in.TaxRateCode),
		}
		if in.ProductID != nil {
			product := products[*in.ProductID]
			if product == nil {
				product = &invoiceproduct.ProductS{ProductID: *in.ProductID, CompanyID: p.CompanyID}
				if err := product.Select(); err != nil {
					if errors.Is(err, sql.ErrNoRows) {
						return invalid("%s: the product does not exist", label)
					}
					return err
				}
				if product.Status != invoiceproduct.StatusActive {
					return invalid("%s: the product %s is inactive", label, product.Code)
				}
				products[*in.ProductID] = product
			}
			id := product.ProductID
			line.ProductID = &id
			line.IsService = product.ProductType == "SERVICE"
			line.CommercialUnit = trimPtr(product.CommercialUnit)
			line.Tariff = trimPtr(product.TariffCode)
			if line.Code == "" {
				line.Code = product.Code
			}
			if line.Cabys == "" {
				line.Cabys = trimPtr(product.CabysCode)
			}
			if line.Description == "" {
				line.Description = product.Description
			}
			if line.Unit == "" {
				line.Unit = product.UnitOfMeasure
			}
			if line.RateCode == "" {
				line.RateCode = trimPtr(product.IvaRateCode)
			}
		} else {
			line.IsService = serviceUnits[line.Unit]
		}

		if n := len([]rune(line.Description)); n < 3 || n > 200 {
			return invalid("%s: the description must have 3 to 200 characters", label)
		}
		if len(line.Code) > 20 {
			return invalid("%s: the code has more than 20 characters", label)
		}
		if len([]rune(line.CommercialUnit)) > 20 {
			line.CommercialUnit = string([]rune(line.CommercialUnit)[:20])
		}
		if tariff := strings.TrimSpace(in.TariffCode); tariff != "" {
			if !tariffPattern.MatchString(tariff) {
				return invalid("%s: the tariff code must have 12 digits", label)
			}
			line.Tariff = tariff
		} else if !tariffPattern.MatchString(line.Tariff) {
			line.Tariff = ""
		}
		if line.Unit == "" || len(line.Unit) > 15 {
			return invalid("%s: choose the unit of measure", label)
		}
		if p.Electronic {
			if !cabysPattern.MatchString(line.Cabys) {
				return invalid("%s: the CABYS code must have 13 digits", label)
			}
			if !blinvoiceproduct.IsHaciendaUnit(line.Unit) {
				return invalid("%s: %q is not a unit of measure of Hacienda", label, line.Unit)
			}
		}
		if _, ok := ivaRates[line.RateCode]; !ok {
			return invalid("%s: choose the VAT rate", label)
		}
		var err error
		if line.Quantity, err = in.Quantity.units(quantityDecimals); err != nil || line.Quantity <= 0 {
			return invalid("%s: the quantity must be more than 0 (up to 3 decimals)", label)
		}
		if line.UnitPrice, err = in.UnitPrice.units(moneyDecimals); err != nil || line.UnitPrice < 0 {
			return invalid("%s: the unit price must be 0 or more", label)
		}
		if line.Discount, err = in.Discount.units(moneyDecimals); err != nil || line.Discount < 0 {
			return invalid("%s: the discount must be 0 or more", label)
		}
		p.Lines = append(p.Lines, line)
	}
	return p.checkCabys() // #29: Hacienda's catalog, goods / services, VAT
}

// setCharges checks the other charges (types from tbl_inv_other_charge_type).
func (p *prepared) setCharges(inputs []ChargeInput) error {
	if len(inputs) == 0 {
		return nil
	}
	if len(inputs) > 15 {
		return invalid("maximum 15 other charges")
	}
	types, err := invoiceothercharge.SelectChargeTypes()
	if err != nil {
		return err
	}
	typeOf := map[string]invoiceothercharge.OtherChargeTypeS{}
	for _, t := range types {
		typeOf[t.TypeCode] = t
	}
	for i, in := range inputs {
		label := fmt.Sprintf("other charge %d", i+1)
		if in.SourceCharge != nil {
			c, err := p.chargeFromSource(label, *in.SourceCharge, in.Amount)
			if err != nil {
				return err
			}
			p.Charges = append(p.Charges, c)
			continue
		}
		c := chargeData{Type: strings.TrimSpace(in.ChargeType), Description: strings.Join(strings.Fields(in.Description), " ")}
		if in.ChargeID != nil {
			stored := &invoiceothercharge.OtherChargeS{ChargeID: *in.ChargeID, CompanyID: p.CompanyID}
			if err := stored.Select(); err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					return invalid("%s: the charge does not exist", label)
				}
				return err
			}
			id := stored.ChargeID
			c.ChargeID = &id
			c.Type = stored.ChargeType
			c.TypeName = trimPtr(stored.OtherTypeName)
			c.ThirdIDType = trimPtr(stored.ThirdPartyIDType)
			c.ThirdID = trimPtr(stored.ThirdPartyIDNumber)
			c.ThirdName = trimPtr(stored.ThirdPartyName)
			if c.Description == "" {
				c.Description = stored.Name
			}
		}
		chargeType, ok := typeOf[c.Type]
		if !ok || (chargeType.Status != "ACTIVE" && c.ChargeID == nil) {
			return invalid("%s: unknown or inactive type %q", label, c.Type)
		}
		if chargeType.NeedsTypeName && c.TypeName == "" {
			c.TypeName = c.Description
		}
		if chargeType.NeedsTypeName {
			if n := len([]rune(c.TypeName)); n < 5 || n > 100 {
				return invalid("%s: describe the charge (5 to 100 characters)", label)
			}
		} else {
			c.TypeName = ""
		}
		if chargeType.NeedsThirdParty && (c.ThirdID == "" || len([]rune(c.ThirdName)) < 5) {
			return invalid("%s: this type needs the third party; choose the charge from the catalog (Other charges)", label)
		}
		if n := len([]rune(c.Description)); n < 1 || n > 160 {
			return invalid("%s: the description must have 1 to 160 characters", label)
		}
		percent, err := in.Percentage.units(percentDecimals)
		if err != nil || percent < 0 || percent > 100*percentScale {
			return invalid("%s: the percentage must be between 0 and 100", label)
		}
		if chargeType.FixedRate != nil {
			fixed, _ := Number(fmt.Sprintf("%g", *chargeType.FixedRate)).units(percentDecimals)
			if percent != fixed {
				return invalid("%s: this type is always %s %%", label, percentText(fixed))
			}
		}
		if percent > 0 {
			c.Percent = &percent
		} else if c.Amount, err = in.Amount.units(moneyDecimals); err != nil || c.Amount < 0 {
			return invalid("%s: the amount must be 0 or more", label)
		}
		p.Charges = append(p.Charges, c)
	}
	return nil
}

// save numbers, builds and saves the document in one transaction.
func (p *prepared) save() (*DocumentView, error) {
	lines, charges, totals, err := calculate(p.Lines, p.Charges)
	if err != nil {
		return nil, err
	}
	payments, err := p.finalPayments(totals.Total) // #27
	if err != nil {
		return nil, err
	}
	p.Payment, p.PaymentTxt = "", ""
	if len(payments) > 0 {
		p.Payment, p.PaymentTxt = payments[0].Method, payments[0].Other
	}
	if p.Category == "" {
		p.Category = categoryFor(p.Type, nil, "")
	}
	parties := partiesView{Company: p.Company.Party, Counterpart: p.Counterpart, Brand: p.Brand}
	if p.Brand != nil { // #44: the trade name of the brand
		parties.Company.CommercialName = p.Brand.Name
	}
	partiesJSON, _ := json.Marshal(parties)
	summaryJSON, _ := json.Marshal(totals.view())

	doc := &invoiceissued.IssuedDocumentS{
		CompanyID:          p.CompanyID,
		DocumentType:       p.Type,
		Electronic:         p.Electronic,
		Category:           p.Category,
		Purpose:            p.Purpose,
		BranchCode:         p.Company.Branch,
		TerminalCode:       p.Company.Terminal,
		IssuedAt:           p.Now,
		CustomerID:         p.CustomerID,
		Parties:            partiesJSON,
		SaleCondition:      p.Condition,
		Currency:           p.Currency,
		ExchangeRate:       invoiceissued.Decimal(money(p.ExchangeRate)),
		TotalSale:          invoiceissued.Decimal(money(totals.Sale)),
		TotalDiscount:      invoiceissued.Decimal(money(totals.Discount)),
		TotalNet:           invoiceissued.Decimal(money(totals.Net)),
		TotalTax:           invoiceissued.Decimal(money(totals.Tax)),
		TotalOtherCharges:  invoiceissued.Decimal(money(totals.OtherCharges)),
		Total:              invoiceissued.Decimal(money(totals.Total)),
		Summary:            summaryJSON,
		CreditDays:         p.CreditDays,
		SaleConditionOther: optional(p.ConditionTxt),
		PaymentMethod:      optional(p.Payment),
		PaymentMethodOther: optional(p.PaymentTxt),
		Notes:              optional(p.Notes),
		HaciendaStatus:     invoiceissued.HaciendaNA,
		CreatedBy:          p.UserID,
	}
	// #43: where the document was made (its origin, with the source).
	doc.Channel = invoiceissued.ChannelOf(p.SourceSystem, p.Channel)
	doc.SourceSystem = p.SourceSystem // #29
	// #44: the brand of the company.
	if p.Brand != nil {
		brandID := p.Brand.BrandID
		doc.BrandID = &brandID
	}
	doc.ExternalID = optional(p.ExternalID)
	doc.ExonerationID = p.ExonerationID // #41
	if p.Register != nil {              // #26
		registerID := p.Register.RegisterID
		doc.CashRegisterID = &registerID
		doc.ShiftID = p.Register.ShiftID
	}
	if p.Electronic {
		doc.HaciendaStatus = invoiceissued.HaciendaNotSent
		doc.Environment = optional(p.Company.Environment)
		now := p.Now
		doc.NextAttemptAt = &now // sent right after the save (#24); the job if that stops
	}
	issuerActivity := p.Company.Party.Activity
	doc.ActivityCode = optional(issuerActivity)
	if c := p.Counterpart; c != nil {
		doc.ReceiverIDType = optional(c.IDType)
		doc.ReceiverID = optional(c.ID)
		doc.ReceiverName = optional(c.Name)
		if len(c.Emails) > 0 {
			doc.ReceiverEmail = optional(c.Emails[0])
		}
		doc.ReceiverActivityCode = optional(c.Activity)
	}
	if doc.ReceiverEmail == nil && p.ReceiptEmail != "" { // #28: the e-mail typed at the point of sale
		doc.ReceiverEmail = optional(p.ReceiptEmail)
	}
	if r := p.Reference; r != nil {
		date := r.Date
		doc.ReferenceType = optional(r.Type)
		doc.ReferenceTypeOther = optional(r.TypeOther)
		doc.ReferenceNumber = optional(r.Number)
		doc.ReferenceDate = &date
		doc.ReferenceCode = optional(r.Code)
		doc.ReferenceCodeOther = optional(r.CodeOther)
		doc.ReferenceReason = optional(r.Reason)
	}
	if p.Referenced != nil {
		id := p.Referenced.IssuedID
		doc.ReferenceIssuedID = &id
	}

	typeDigits, sequence := consecutiveType(p.Type, p.Electronic)
	err = dbmanager.WithTx(func(tx *sql.Tx) error {
		// 1. Internal number: locks the company until the end (plan limit, numbers).
		number, err := invoiceissued.NextNumber(tx, p.CompanyID, "INTERNAL", "000", "00000")
		if err != nil {
			return err
		}
		doc.InternalNumber = number
		if err := checkPlan(tx, p.CompanyID, p.Now); err != nil {
			return err
		}
		// The register is still active and the shift still open (#26).
		if p.Register != nil {
			if err := blinvoicecashregister.ConfirmChoice(tx, p.CompanyID, p.Register); err != nil {
				return err
			}
			// #51: a register that controls shifts opens the shift of the
			// user now (or stops when another user has it).
			issuer := blinvoicecashregister.Requester{UID: p.UserID, Email: p.UserEmail}
			if err := blinvoicecashregister.ClaimShiftForIssue(tx, p.CompanyID, issuer, p.Register); err != nil {
				return err
			}
			doc.ShiftID = p.Register.ShiftID
		}

		// 2. The document it points to: lock it and check it can still be used.
		if p.Referenced != nil {
			original, err := invoiceissued.SelectDocument(tx, p.CompanyID, p.Referenced.IssuedID, true)
			if err != nil {
				return err
			}
			if original == nil {
				return invalid("the referenced document does not exist")
			}
			switch {
			case p.Purpose == invoiceissued.PurposeAnnulment && original.CancelledByID != nil:
				return ErrAlreadyCancelled
			case p.Purpose == invoiceissued.PurposeReplacement && original.ReplacedByID != nil:
				return ErrAlreadyReplaced
			}
			// Balance of the document: cancelled / rejected, what is left (#23).
			if err := p.checkNoteBalance(tx, original, lines, charges, totals.Total); err != nil {
				return err
			}
		}

		// 3. Consecutive and key.
		sequenceNumber, err := invoiceissued.NextNumber(tx, p.CompanyID, sequence, p.Company.Branch, p.Company.Terminal)
		if err != nil {
			return err
		}
		if doc.Consecutive, err = buildConsecutive(p.Company.Branch, p.Company.Terminal, typeDigits, sequenceNumber); err != nil {
			return err
		}
		var xmlContent []byte
		if p.Electronic {
			security, err := newSecurityCode()
			if err != nil {
				return err
			}
			key, err := buildKey(p.Now, p.Company.Party.ID, doc.Consecutive, security)
			if err != nil {
				return err
			}
			doc.DocumentKey = &key
			xmlContent, err = buildXML(docData{
				Type: p.Type, Category: p.Category, Key: key, Consecutive: doc.Consecutive, IssuedAt: p.Now,
				ProviderID: providerID(p.Company.Party.ID), Parties: parties,
				SaleCondition: p.Condition, SaleConditionOther: p.ConditionTxt, CreditDays: p.CreditDays,
				PaymentMethod: p.Payment, PaymentMethodOther: p.PaymentTxt, Payments: payments,
				Currency: p.Currency, ExchangeRate: p.ExchangeRate,
				Lines: lines, Charges: charges, Summary: totals, Reference: p.Reference, Notes: p.Notes,
			})
			if err != nil {
				return err
			}
		}

		// 4. The customer sent with the document, when it must be saved (#29).
		if p.receiverToSave != nil {
			customerID, _, err := blinvoicecustomer.SaveReceiver(tx, p.CompanyID,
				blinvoicecustomer.Requester{UID: p.UserID, Email: p.UserEmail}, *p.receiverToSave, p.Category == CategoryPurchase)
			if errors.Is(err, blinvoicecustomer.ErrDuplicateIdentification) {
				return ErrReceiverConflict
			}
			if err != nil {
				return err
			}
			doc.CustomerID = &customerID
		}

		// 5. Save.
		if err := doc.Insert(tx); err != nil {
			return err
		}
		if err := invoiceissued.InsertLines(tx, doc.IssuedID, dbLines(lines)); err != nil {
			return err
		}
		if err := invoiceissued.InsertCharges(tx, doc.IssuedID, dbCharges(charges)); err != nil {
			return err
		}
		if err := invoiceissued.InsertPayments(tx, doc.IssuedID, dbPayments(payments)); err != nil { // #27
			return err
		}
		if xmlContent != nil {
			if err := invoiceissued.InsertFile(tx, doc.IssuedID, invoiceissued.FileXML, xmlFileName(*doc.DocumentKey), xmlContent); err != nil {
				return err
			}
		}
		return p.saveHistory(tx, doc)
	})
	if errors.Is(err, invoiceissued.ErrDuplicateExternalID) { // #29: the same sale saved at the same moment
		return nil, p.duplicateAfterSave()
	}
	if err != nil {
		return nil, err
	}
	view, err := BGetIssuedDocument(p.CompanyID, doc.IssuedID)
	if err == nil && doc.Electronic {
		SendAfterSave(p.CompanyID, doc.IssuedID) // after reading: the screen gets "Not sent yet", then the live status
	}
	if view != nil {
		view.Warnings = p.Warnings // #29
	}
	return view, err
}

// saveHistory writes the history of the new document and of the document
// it cancels or replaces.
func (p *prepared) saveHistory(tx *sql.Tx, doc *invoiceissued.IssuedDocumentS) error {
	created := fmt.Sprintf("%s %s", documentName(doc.DocumentType, doc.Electronic), doc.Consecutive)
	if p.SourceSystem != "" && p.SourceSystem != invoiceissued.SourceInvsys { // #29
		created += " · enviado por " + p.SourceSystem
		if p.ExternalID != "" {
			created += " (" + p.ExternalID + ")"
		}
	}
	if p.Reference != nil {
		created += fmt.Sprintf(" · referencia %s (código %s): %s", p.Reference.Number, p.Reference.Code, p.Reference.Reason)
	}
	var related *int64
	if p.Referenced != nil {
		id := p.Referenced.IssuedID
		related = &id
	}
	if err := invoiceissued.InsertEvent(tx, doc.IssuedID, invoiceissued.EventCreated, &created, related, p.UserID); err != nil {
		return err
	}
	if p.Referenced == nil {
		return nil
	}
	newID := doc.IssuedID
	detail := fmt.Sprintf("%s %s · %s", documentName(doc.DocumentType, doc.Electronic), doc.Consecutive, p.Reference.Reason)
	switch p.Purpose {
	case invoiceissued.PurposeAnnulment:
		changed, err := invoiceissued.SetCancelledBy(tx, p.CompanyID, p.Referenced.IssuedID, newID)
		if err != nil {
			return err
		}
		if !changed {
			return ErrAlreadyCancelled
		}
		if err := invoiceissued.InsertEvent(tx, p.Referenced.IssuedID, invoiceissued.EventCancelled, &detail, &newID, p.UserID); err != nil {
			return err
		}
		return p.reactivateCancelled(tx, doc)
	case invoiceissued.PurposeReplacement:
		changed, err := invoiceissued.SetReplacedBy(tx, p.CompanyID, p.Referenced.IssuedID, newID)
		if err != nil {
			return err
		}
		if !changed {
			return ErrAlreadyReplaced
		}
		return invoiceissued.InsertEvent(tx, p.Referenced.IssuedID, invoiceissued.EventReplaced, &detail, &newID, p.UserID)
	}
	return invoiceissued.InsertEvent(tx, p.Referenced.IssuedID, invoiceissued.EventNoteAdded, &detail, &newID, p.UserID)
}

// Channels of a new document (#28).
const channelPOS = "POS"

// posTypes: the documents of the point of sale (ticket, invoice, internal).
const posTypes = "01 04 IN"

// voiceTypes: the documents of Invoice by voice (invoice, ticket, internal, #36).
const voiceTypes = "01 04 IN"

// setOrigin decides the channel with the source (#43): the import and other
// systems have their own channel.
func (p *prepared) setOrigin() error {
	switch invoiceissued.ChannelOf(p.SourceSystem, "") {
	case invoiceissued.ChannelExternal: // a channel was already refused (prepareDocument)
		p.Channel = invoiceissued.ChannelExternal
	case invoiceissued.ChannelImport:
		p.Channel = invoiceissued.ChannelImport
	}
	return nil
}

// IsPosSale: the document comes from the point of sale with a type it can
// issue (the handler then also accepts the option INV_POS_ACCESS).
func IsPosSale(input IssueInput) bool {
	return strings.EqualFold(strings.TrimSpace(input.Channel), channelPOS) && listHas(posTypes, NormalizeType(input.DocumentType))
}

// setChannel checks the point of sale rules: ticket, invoice or internal
// invoice, on the register of the open shift of the cashier; the e-mail
// typed for the receipt (#28).
func (p *prepared) setChannel(input IssueInput) error {
	channel := strings.ToUpper(strings.TrimSpace(input.Channel))
	switch channel {
	case "":
	case channelPOS:
		if !listHas(posTypes, p.Type) {
			return invalid("the point of sale issues tickets and invoices only")
		}
		if p.Register == nil || p.Register.ShiftID == nil {
			return ErrPosShiftRequired
		}
		p.Channel = invoiceissued.ChannelPOS
	case invoiceissued.ChannelVoice: // #43: Invoice by voice
		if !listHas(voiceTypes, p.Type) {
			return invalid("Invoice by voice issues invoices and tickets only")
		}
		p.Channel = invoiceissued.ChannelVoice
	default:
		return invalid("unknown channel %q", input.Channel)
	}
	if text := strings.TrimSpace(input.ReceiptEmail); text != "" {
		emails, err := cleanEmails([]string{text})
		if err != nil || len(emails) != 1 {
			return invalid("the e-mail for the receipt is not valid")
		}
		p.ReceiptEmail = strings.ToLower(emails[0])
	}
	return nil
}

// setBrand chooses the brand of the document (#44). A note of a document of
// Aleph Invoicing always keeps the brand of that document (#45); otherwise the
// brand sent, or the default brand of the branch of the register when the
// company uses brands, or none (the company itself).
func (p *prepared) setBrand(requested *int64) error {
	// A note (02 / 03) ALWAYS keeps the brand of its document (invsys #45):
	// a brandId sent with a note is ignored. Another document that
	// references one (a replacement) keeps it unless a brand is chosen.
	if p.Referenced != nil && (requested == nil || *requested <= 0 || isNoteType(p.Type)) {
		var original partiesView
		if err := json.Unmarshal(p.Referenced.Parties, &original); err == nil && original.Brand != nil {
			p.Brand = original.Brand
		}
		return p.useBrandActivity()
	}
	var registerID *int64
	if p.Register != nil {
		id := p.Register.RegisterID
		registerID = &id
	}
	brand, err := blinvoicebrand.ResolveForDocument(p.CompanyID, requested, registerID)
	if err != nil {
		return err
	}
	p.Brand = brand
	return p.useBrandActivity()
}

// useBrandActivity (invsys #46): a document with a brand that has its own
// economic activity is issued with it (CodigoActividadEmisor, the PDF and the
// column activity_code); without one, the default activity of the company.
// A note or a cancellation gets it from the brand of its document.
// invsys #47: an electronic document needs the 6 characters Hacienda writes
// (the XML leaves CodigoActividadEmisor out otherwise and Hacienda rejects
// it), the same rule as the default activity; no brand name in the message
// (the reason of a refused document is tracked).
func (p *prepared) useBrandActivity() error {
	if p.Brand == nil || p.Company == nil {
		return nil
	}
	code := strings.TrimSpace(p.Brand.ActivityCode)
	if code == "" {
		return nil
	}
	if p.Electronic && len(code) != 6 {
		return setupMissing("the economic activity %s of the brand must have 6 characters, as Hacienda writes it (for example 6209.0): fix it in Company configuration > Economic activities", code)
	}
	p.Company.Party.Activity = code
	return nil
}

// isNoteType: a debit (02) or credit (03) note (invsys #45).
func isNoteType(documentType string) bool {
	return documentType == "02" || documentType == "03"
}
