package blinvoiceothercharge

import (
	"database/sql"
	"errors"
	"fmt"
	"math"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/milbertk/invsys/bussunessLedger/blinvoicecompany"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicecustomer"
	"github.com/milbertk/invsys/dataBasesLedger/invoiceothercharge"
)

// Requester is the signed-in user (validated by the security middleware).
type Requester struct {
	UID   string
	Email string
}

// ChargeInput is the body of POST / PUT .../invoicing/other-charges.
type ChargeInput struct {
	ChargeType         string   `json:"chargeType"`    // HACIENDA: 01..10 / 99 (default 99)
	OtherTypeName      string   `json:"otherTypeName"` // HACIENDA with 99: 5..100
	Name               string   `json:"name"`          // Detalle, up to 160
	Calculation        string   `json:"calculation"`   // PERCENTAGE | AMOUNT (default PERCENTAGE)
	Percentage         *float64 `json:"percentage"`    // PERCENTAGE: more than 0, up to 100
	Amount             *float64 `json:"amount"`        // AMOUNT: 0 or more (0 = typed in each document)
	Currency           string   `json:"currency"`      // CRC | USD (default CRC) of the fixed amount
	ThirdPartyIDType   string   `json:"thirdPartyIdType"`
	ThirdPartyIDNumber string   `json:"thirdPartyIdNumber"`
	ThirdPartyName     string   `json:"thirdPartyName"`
	ApplyByDefault     bool     `json:"applyByDefault"`
	Status             string   `json:"status"` // ACTIVE | INACTIVE (default ACTIVE)
}

// ChargeView is one charge as the screens receive it.
type ChargeView struct {
	invoiceothercharge.OtherChargeS
	// NeedsHaciendaData: the company uses electronic invoice and the charge is
	// missing data Hacienda asks for (e.g. created before the company changed
	// its billing mode).
	NeedsHaciendaData bool `json:"needsHaciendaData"`
}

// ChargeListView is the answer of GET .../invoicing/other-charges.
type ChargeListView struct {
	BillingMode string       `json:"billingMode"` // HACIENDA | NO_ELECTRONIC
	Count       int          `json:"count"`
	Charges     []ChargeView `json:"charges"`
}

// ChargeSaveResult is the answer of create / update.
type ChargeSaveResult struct {
	BillingMode string     `json:"billingMode"`
	Charge      ChargeView `json:"charge"`
}

// TypeOther is the type used when none is given (99 Otros cargos).
// The list of types and their rules (fixed %, type name, third party) come
// from public.tbl_inv_other_charge_type (invsys #12, see bChargeTypes.go).
const TypeOther = "99"

const (
	maxNameLength       = 160
	minHaciendaText     = 5
	maxOtherTypeLength  = 100
	maxThirdPartyLength = 100
	maxAmount           = 9999999999999.0 // NUMERIC(18,5)
)

func hasControlChars(value string) bool {
	for _, r := range value {
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}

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

func round5(value float64) float64 {
	return math.Round(value*100000) / 100000
}

func padType(value string) string {
	value = strings.TrimSpace(value)
	if len(value) == 1 && value[0] >= '0' && value[0] <= '9' {
		return "0" + value
	}
	return value
}

// lengthRule: "5 to 100" with Hacienda, "up to 100" without it.
func lengthRule(hacienda bool, min, max int) string {
	if hacienda {
		return fmt.Sprintf("%d to %d", min, max)
	}
	return fmt.Sprintf("up to %d", max)
}

func invalid(format string, args ...any) error {
	return fmt.Errorf("invalid charge: "+format, args...)
}

// NormalizeCharge checks the input with the rules of the billing mode and
// returns the row to save (without ids, company or user) (tested). The types
// come from tbl_inv_other_charge_type; an INACTIVE type is refused.
func NormalizeCharge(input ChargeInput, billingMode string) (*invoiceothercharge.OtherChargeS, error) {
	return normalizeCharge(input, billingMode, "")
}

// normalizeCharge: keepType is the type the charge already has (update or
// check of a saved charge); that type is accepted even if it is INACTIVE now.
func normalizeCharge(input ChargeInput, billingMode, keepType string) (*invoiceothercharge.OtherChargeS, error) {
	hacienda := billingMode == blinvoicecompany.BillingModeHacienda
	c := &invoiceothercharge.OtherChargeS{}
	catalog, _, err := currentChargeTypes()
	if err != nil {
		return nil, err
	}

	// Type (without Hacienda the type is kept when it exists, 99 otherwise).
	c.ChargeType = padType(input.ChargeType)
	if c.ChargeType == "" {
		c.ChargeType = TypeOther
	}
	chargeType, ok := catalog.byCode[c.ChargeType]
	if hacienda {
		usable := ok && (chargeType.Status == invoiceothercharge.StatusActive || c.ChargeType == keepType)
		if !usable {
			return nil, invalid("chargeType must be one of the active types (%s)", catalog.activeCodes())
		}
	} else if !ok {
		c.ChargeType = TypeOther
		chargeType = catalog.byCode[TypeOther]
	}

	// Name (Detalle).
	c.Name = cleanText(input.Name)
	switch n := utf8.RuneCountInString(c.Name); {
	case n == 0:
		return nil, invalid("name is required")
	case n > maxNameLength || hasControlChars(c.Name):
		return nil, invalid("the name can have up to %d characters", maxNameLength)
	}

	// Calculation.
	c.Calculation = strings.ToUpper(strings.TrimSpace(input.Calculation))
	if c.Calculation == "" {
		c.Calculation = invoiceothercharge.CalculationPercentage
	}
	if hacienda && chargeType.FixedRate != nil {
		// A type with a fixed % (06 service = 10%) is always that %.
		rate := *chargeType.FixedRate
		input.Percentage = &rate
		c.Calculation = invoiceothercharge.CalculationPercentage
	}
	c.Currency = strings.ToUpper(strings.TrimSpace(input.Currency))
	if c.Currency == "" {
		c.Currency = "CRC"
	}
	if c.Currency != "CRC" && c.Currency != "USD" {
		return nil, invalid("currency must be CRC or USD")
	}
	switch c.Calculation {
	case invoiceothercharge.CalculationPercentage:
		if input.Percentage == nil || math.IsNaN(*input.Percentage) || *input.Percentage <= 0 || *input.Percentage > 100 {
			return nil, invalid("the percentage must be more than 0 and up to 100")
		}
		c.Percentage = round5(*input.Percentage)
		c.Currency = "CRC"
	case invoiceothercharge.CalculationAmount:
		if input.Amount == nil || math.IsNaN(*input.Amount) || *input.Amount < 0 || *input.Amount > maxAmount {
			return nil, invalid("the amount must be between 0 and %.0f (0 = typed in each document)", maxAmount)
		}
		c.Amount = round5(*input.Amount)
	default:
		return nil, invalid("calculation must be PERCENTAGE or AMOUNT")
	}

	// Type name (99) and third party (04).
	c.OtherTypeName = optionalText(input.OtherTypeName)
	if c.OtherTypeName != nil {
		n := utf8.RuneCountInString(*c.OtherTypeName)
		if n > maxOtherTypeLength || hasControlChars(*c.OtherTypeName) || (hacienda && n < minHaciendaText) {
			return nil, invalid("the type name must have %s characters", lengthRule(hacienda, minHaciendaText, maxOtherTypeLength))
		}
	}
	if hacienda {
		if !chargeType.NeedsTypeName {
			c.OtherTypeName = nil
		} else if c.OtherTypeName == nil {
			return nil, invalid("with type %s (%s) Hacienda needs the type name (%d to %d characters)", c.ChargeType, chargeType.NameEs, minHaciendaText, maxOtherTypeLength)
		}
	}
	if err := normalizeThirdParty(input, hacienda && chargeType.NeedsThirdParty, hacienda, c); err != nil {
		return nil, err
	}

	c.ApplyByDefault = input.ApplyByDefault
	c.Status = strings.ToUpper(strings.TrimSpace(input.Status))
	if c.Status == "" {
		c.Status = invoiceothercharge.StatusActive
	}
	if c.Status != invoiceothercharge.StatusActive && c.Status != invoiceothercharge.StatusInactive {
		return nil, invalid("status must be ACTIVE or INACTIVE")
	}
	return c, nil
}

// normalizeThirdParty: with Hacienda and a type that needs it (04) the third
// party (ID + name) is required; with other types it is removed. Without
// Hacienda it is kept when typed (checked).
func normalizeThirdParty(input ChargeInput, needed, hacienda bool, c *invoiceothercharge.OtherChargeS) error {
	if hacienda && !needed {
		return nil // not used by this type
	}
	number := strings.TrimSpace(input.ThirdPartyIDNumber)
	name := optionalText(input.ThirdPartyName)
	if number == "" && name == nil {
		if needed {
			return invalid("with type %s (cobro de un tercero) Hacienda needs the ID and the name of the third party", c.ChargeType)
		}
		return nil
	}
	if number == "" {
		return invalid("write the ID of the third party (thirdPartyIdNumber)")
	}
	idType, idNumber, err := blinvoicecustomer.NormalizeIdentification(input.ThirdPartyIDType, number, "thirdPartyId")
	if err != nil {
		return fmt.Errorf("invalid charge: %w", err)
	}
	if name == nil {
		return invalid("write the name of the third party (thirdPartyName)")
	}
	if n := utf8.RuneCountInString(*name); n > maxThirdPartyLength || hasControlChars(*name) || (hacienda && n < minHaciendaText) {
		return invalid("the name of the third party must have %s characters", lengthRule(hacienda, minHaciendaText, maxThirdPartyLength))
	}
	c.ThirdPartyIDType, c.ThirdPartyIDNumber, c.ThirdPartyName = &idType, &idNumber, name
	return nil
}

func textOf(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

// inputOf rebuilds the input of a saved charge (to check it again).
func inputOf(c invoiceothercharge.OtherChargeS) ChargeInput {
	percentage, amount := c.Percentage, c.Amount
	return ChargeInput{
		ChargeType: c.ChargeType, OtherTypeName: textOf(c.OtherTypeName), Name: c.Name,
		Calculation: c.Calculation, Percentage: &percentage, Amount: &amount, Currency: c.Currency,
		ThirdPartyIDType: textOf(c.ThirdPartyIDType), ThirdPartyIDNumber: textOf(c.ThirdPartyIDNumber),
		ThirdPartyName: textOf(c.ThirdPartyName), ApplyByDefault: c.ApplyByDefault, Status: c.Status,
	}
}

// viewOf adds the screen flags to a charge.
func viewOf(c invoiceothercharge.OtherChargeS, billingMode string) ChargeView {
	view := ChargeView{OtherChargeS: c}
	if billingMode == blinvoicecompany.BillingModeHacienda {
		// The saved type is accepted even if it is INACTIVE now.
		checked, err := normalizeCharge(inputOf(c), billingMode, c.ChargeType)
		view.NeedsHaciendaData = err != nil ||
			c.Calculation != checked.Calculation || c.Percentage != checked.Percentage
	}
	return view
}

// companyBillingMode returns the billing mode, or ErrSetupFirst.
func companyBillingMode(companyID string) (string, error) {
	mode, err := blinvoicecompany.CompanyBillingMode(companyID)
	if errors.Is(err, blinvoicecompany.ErrNoInvoicingSetup) {
		return "", ErrSetupFirst
	}
	return mode, err
}

// BGetCharges returns the charges of the company. status: ACTIVE, INACTIVE or ALL / "".
func BGetCharges(companyID, status string) (*ChargeListView, error) {
	companyID = strings.TrimSpace(companyID)
	mode, err := companyBillingMode(companyID)
	if err != nil {
		return nil, err
	}
	status = strings.ToUpper(strings.TrimSpace(status))
	if status == "ALL" {
		status = ""
	}
	if status != "" && status != invoiceothercharge.StatusActive && status != invoiceothercharge.StatusInactive {
		return nil, fmt.Errorf("invalid status filter: use ACTIVE, INACTIVE or ALL")
	}
	rows, err := invoiceothercharge.SelectCharges(companyID, status)
	if err != nil {
		return nil, err
	}
	view := &ChargeListView{BillingMode: mode, Charges: make([]ChargeView, 0, len(rows))}
	for _, row := range rows {
		view.Charges = append(view.Charges, viewOf(row, mode))
	}
	view.Count = len(view.Charges)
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
	return optionalText(label)
}

// BCreateCharge validates and creates a charge of the company.
func BCreateCharge(companyID string, user Requester, input ChargeInput) (*ChargeSaveResult, error) {
	companyID = strings.TrimSpace(companyID)
	mode, err := companyBillingMode(companyID)
	if err != nil {
		return nil, err
	}
	charge, err := NormalizeCharge(input, mode)
	if err != nil {
		return nil, err
	}
	charge.CompanyID = companyID
	charge.CreatedBy = userLabel(user)
	if err := charge.Insert(); err != nil {
		if errors.Is(err, invoiceothercharge.ErrDuplicateName) {
			return nil, ErrDuplicateName
		}
		if errors.Is(err, invoiceothercharge.ErrUnknownChargeType) {
			return nil, ErrUnknownType
		}
		return nil, err
	}
	return &ChargeSaveResult{BillingMode: mode, Charge: viewOf(*charge, mode)}, nil
}

// BUpdateCharge validates and saves a charge of the company.
func BUpdateCharge(companyID string, chargeID int64, user Requester, input ChargeInput) (*ChargeSaveResult, error) {
	companyID = strings.TrimSpace(companyID)
	if chargeID <= 0 {
		return nil, ErrChargeNotFound
	}
	mode, err := companyBillingMode(companyID)
	if err != nil {
		return nil, err
	}
	// The type the charge already has can be kept even if it is INACTIVE now.
	saved := &invoiceothercharge.OtherChargeS{ChargeID: chargeID, CompanyID: companyID}
	if err := saved.Select(); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrChargeNotFound
		}
		return nil, err
	}
	charge, err := normalizeCharge(input, mode, saved.ChargeType)
	if err != nil {
		return nil, err
	}
	charge.ChargeID = chargeID
	charge.CompanyID = companyID
	charge.UpdatedBy = userLabel(user)
	if err := charge.Update(); err != nil {
		switch {
		case errors.Is(err, invoiceothercharge.ErrDuplicateName):
			return nil, ErrDuplicateName
		case errors.Is(err, invoiceothercharge.ErrUnknownChargeType):
			return nil, ErrUnknownType
		case errors.Is(err, sql.ErrNoRows):
			return nil, ErrChargeNotFound
		}
		return nil, err
	}
	return &ChargeSaveResult{BillingMode: mode, Charge: viewOf(*charge, mode)}, nil
}

// BDeleteCharge deletes a charge of the company. Issued invoices keep their
// own copy of each charge, so they are not affected.
func BDeleteCharge(companyID string, chargeID int64) (*invoiceothercharge.OtherChargeS, error) {
	companyID = strings.TrimSpace(companyID)
	if chargeID <= 0 {
		return nil, ErrChargeNotFound
	}
	charge := &invoiceothercharge.OtherChargeS{ChargeID: chargeID, CompanyID: companyID}
	if err := charge.Select(); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrChargeNotFound
		}
		return nil, err
	}
	if err := charge.Delete(); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrChargeNotFound
		}
		return nil, err
	}
	return charge, nil
}
