package blinvoicecompany

import (
	"fmt"
	"math"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
	"github.com/milbertk/invsys/dataBasesLedger/invoicecompany"
)

// Fiscal credits settings of the company (invsys #40, 2026-12-07): the VAT
// proportionality percent (prorrata) the accountant calculates each year.
// The answers to received documents with condition 05 use it when the user
// does not type another percent. Read by any member (the answer form shows
// it); saved by OWNER / MANAGER.

// FiscalSettingsInput is the body of PUT .../invoicing/fiscal-settings.
type FiscalSettingsInput struct {
	ProportionalityPercent *float64 `json:"proportionalityPercent"` // null = none
	ProportionalityYear    *int     `json:"proportionalityYear"`
}

// normalizeFiscal checks the settings (pure, tested): percent 0..100 with 5
// decimals, year 2019..2100 (the year is required with a percent).
func normalizeFiscal(input FiscalSettingsInput) (*string, *int, error) {
	if input.ProportionalityPercent == nil {
		return nil, nil, nil
	}
	p := *input.ProportionalityPercent
	if math.IsNaN(p) || math.IsInf(p, 0) || p < 0 || p > 100 {
		return nil, nil, fmt.Errorf("invalid proportionalityPercent: it must be from 0 to 100")
	}
	if input.ProportionalityYear == nil || *input.ProportionalityYear < 2019 || *input.ProportionalityYear > 2100 {
		return nil, nil, fmt.Errorf("invalid proportionalityYear: write the year of the percent (2019 to 2100)")
	}
	text := fmt.Sprintf("%.5f", math.Round(p*100000)/100000)
	year := *input.ProportionalityYear
	return &text, &year, nil
}

// BGetFiscalSettings returns the fiscal settings of the company.
func BGetFiscalSettings(companyID string) (*invoicecompany.FiscalSettingsS, error) {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, fmt.Errorf("database connection error: %w", err)
	}
	settings, found, err := invoicecompany.SelectFiscalSettings(db, companyID)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, ErrNoInvoicingSetup
	}
	return &settings, nil
}

// BSaveFiscalSettings saves the fiscal settings of the company.
func BSaveFiscalSettings(companyID string, input FiscalSettingsInput) (*invoicecompany.FiscalSettingsS, error) {
	percent, year, err := normalizeFiscal(input)
	if err != nil {
		return nil, err
	}
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, fmt.Errorf("database connection error: %w", err)
	}
	saved, err := invoicecompany.UpdateFiscalSettings(db, companyID, percent, year)
	if err != nil {
		return nil, err
	}
	if !saved {
		return nil, ErrNoInvoicingSetup
	}
	return BGetFiscalSettings(companyID)
}

// CompanyProportionality returns the saved proportionality percent, or nil
// (used by the answers of the received documents, condition 05).
func CompanyProportionality(companyID string) (*float64, error) {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, fmt.Errorf("database connection error: %w", err)
	}
	settings, _, err := invoicecompany.SelectFiscalSettings(db, companyID)
	if err != nil {
		return nil, err
	}
	return settings.ProportionalityPercent, nil
}
