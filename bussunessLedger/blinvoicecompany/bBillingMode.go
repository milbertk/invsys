package blinvoicecompany

import (
	"database/sql"
	"errors"
	"strings"

	"github.com/milbertk/invsys/dataBasesLedger/invoicecompany"
)

// Billing mode of a company, shared by the catalogs (customers, other
// charges) (invsys #11, 2026-11-27). Products keep their own copy
// (blinvoiceproduct.BillingModeOf) so they did not change.

// ErrNoInvoicingSetup: the company has no invoicing setup yet (no invoicing
// country). Each catalog answers it with its own friendly message.
var ErrNoInvoicingSetup = errors.New("complete the Company configuration first")

// ModeOf returns HACIENDA for a Costa Rica company with electronic invoice;
// NO_ELECTRONIC for everything else (pure, tested).
func ModeOf(invoicingCountry string, haciendaEnabled bool) string {
	if strings.EqualFold(strings.TrimSpace(invoicingCountry), "CR") && haciendaEnabled {
		return BillingModeHacienda
	}
	return BillingModeNoElectronic
}

// CompanyBillingMode loads the invoicing company copy and returns its billing
// mode, or ErrNoInvoicingSetup when the setup was not started.
func CompanyBillingMode(companyID string) (string, error) {
	company := &invoicecompany.InvCompanyS{CompanyID: strings.TrimSpace(companyID)}
	if err := company.Select(); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", ErrNoInvoicingSetup
		}
		return "", err
	}
	if company.InvoicingCountry == nil || strings.TrimSpace(*company.InvoicingCountry) == "" {
		return "", ErrNoInvoicingSetup
	}
	return ModeOf(*company.InvoicingCountry, company.HaciendaEnabled), nil
}
