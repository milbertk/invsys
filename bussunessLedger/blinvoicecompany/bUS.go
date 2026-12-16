package blinvoicecompany

import (
	"database/sql"
	"errors"
	"math"
	"regexp"
	"strings"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
	"github.com/milbertk/invsys/dataBasesLedger/invoicecompany"
)

// USInput is what the United States step of the wizard sends.
type USInput struct {
	TaxName       string   `json:"taxName"`       // default "Sales tax"
	TaxRate       *float64 `json:"taxRate"`       // percent 0..100, default 0
	InvoicePrefix string   `json:"invoicePrefix"` // default "INV-"
}

var prefixPattern = regexp.MustCompile(`^[A-Za-z0-9-]{1,10}$`)

// ValidateUSInput normalizes and checks the US data (pure, tested).
func ValidateUSInput(input *USInput) error {
	input.TaxName = cleanText(input.TaxName)
	if input.TaxName == "" {
		input.TaxName = "Sales tax"
	}
	if runeCount(input.TaxName) > 40 {
		return errors.New("invalid taxName: maximum 40 characters")
	}
	if input.TaxRate == nil {
		zero := 0.0
		input.TaxRate = &zero
	}
	rate := *input.TaxRate
	if math.IsNaN(rate) || math.IsInf(rate, 0) || rate < 0 || rate > 100 {
		return errors.New("invalid taxRate: a percent between 0 and 100")
	}
	rounded := math.Round(rate*1000) / 1000 // 3 decimals, like the column
	input.TaxRate = &rounded

	input.InvoicePrefix = strings.ToUpper(strings.TrimSpace(input.InvoicePrefix))
	if input.InvoicePrefix == "" {
		input.InvoicePrefix = "INV-"
	}
	if !prefixPattern.MatchString(input.InvoicePrefix) {
		return errors.New("invalid invoicePrefix: 1 to 10 letters, digits or '-'")
	}
	return nil
}

// BSaveUSConfig saves the United States configuration.
func BSaveUSConfig(companyID string, input USInput) (*SetupView, error) {
	companyID = strings.TrimSpace(companyID)
	if err := ValidateUSInput(&input); err != nil {
		return nil, err
	}
	if _, err := requireCountry(companyID, CountryUnitedStates); err != nil {
		return nil, err
	}

	config := invoicecompany.USConfigS{
		CompanyID:     companyID,
		TaxName:       input.TaxName,
		TaxRate:       *input.TaxRate,
		InvoicePrefix: input.InvoicePrefix,
	}
	err := dbmanager.WithTx(func(tx *sql.Tx) error {
		if _, err := copyCompany(tx, companyID); err != nil { // refresh the copy
			return err
		}
		return config.Upsert(tx)
	})
	if err != nil {
		return nil, err
	}
	return BGetSetupStatus(companyID)
}
