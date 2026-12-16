package blinvoicecompany

import (
	"errors"
	"fmt"
	"strconv"
	"time"
)

// Invoicing setup of a company (invsys #1, 2026-11-16).
//
// Flow of the setup wizard (frontend):
//  1. The company turns on invoicing -> the company is COPIED from usersAK
//     (public.companies) into tbl_inv_company with the same company_id.
//  2. Costa Rica or United States?
//     - US: tax name, tax rate and invoice prefix. Done.
//     - CR: Hacienda data + ATV API user/password + P12 file and PIN +
//       economic activities (one default; invsys #3).
//  3. GET setup tells what is still missing and when it is READY.
//
// invsys #5 (2026-11-19): PUT .../setup/company receives the whole company
// configuration in one call (billing mode, legal representative, company
// data, optional secrets, activities and logo). The P12 key and the ATV
// password are optional at first; the key is managed later with
// PUT / DELETE .../setup/hacienda/p12.

var (
	// ErrCompanyNotFound: the company does not exist in usersAK (or was deleted).
	ErrCompanyNotFound = errors.New("company not found")
	// ErrSetupNotStarted: the company has not chosen its invoicing country yet.
	ErrSetupNotStarted = errors.New("invalid setup: choose the invoicing country first")
	// ErrWrongCountry: the configuration does not belong to the chosen country.
	ErrWrongCountry = errors.New("invalid setup: this configuration does not match the invoicing country")
	// ErrInvalidP12: the P12 file can not be opened with that PIN.
	ErrInvalidP12 = errors.New("invalid P12: the file could not be opened with that PIN (check the file and the PIN)")
	// ErrHaciendaDataFirst: the P12 key needs the company data saved first (invsys #5).
	ErrHaciendaDataFirst = errors.New("invalid setup: save the company data first (identification, address, email), then the P12 key")
	// ErrLogoNotFound: the company has no logo (invsys #5).
	ErrLogoNotFound = errors.New("logo not found")
	// ErrP12Expired: the uploaded certificate is already expired (invsys #9).
	// The error returned is a *P12ExpiredError (errors.As gives the date).
	ErrP12Expired = errors.New("invalid P12: the certificate expired")
	// ErrIdentificationInUse: another company of Aleph Invoicing already
	// invoices with this identification number (invsys #44). One legal
	// identification number invoices from one company: its other brands go
	// in Brands of that company (same consecutive numbers, key and reports).
	ErrIdentificationInUse = errors.New("Aleph Invoicing: another company already invoices with this identification number. " +
		"One identification number invoices from one company only: open that company in Aleph Invoicing and add this one in Brands")
)

// ErrorCodeIdentificationInUse is the code of ErrIdentificationInUse in
// "result.code" (the screen translates it, invsys #44).
const ErrorCodeIdentificationInUse = "IDENTIFICATION_IN_USE"

// ErrorCodeP12Expired is the code the handlers send in "result.code" so the
// screen can show a translated message with the date (invsys #9).
const ErrorCodeP12Expired = "P12_EXPIRED"

// P12ExpiredError: an expired .p12 was uploaded. Same text as before
// ("invalid P12: the certificate expired on YYYY-MM-DD"); errors.Is(err,
// ErrP12Expired) is true.
type P12ExpiredError struct {
	ValidUntil time.Time
}

func (e *P12ExpiredError) Error() string {
	return fmt.Sprintf("invalid P12: the certificate expired on %s", e.ValidUntil.Format("2006-01-02"))
}

// Is makes errors.Is(err, ErrP12Expired) work.
func (e *P12ExpiredError) Is(target error) bool { return target == ErrP12Expired }

// ErrorDetails returns what the handlers send in "result" for an error the
// screen translates (invsys #9): an expired .p12 ->
// {"code": "P12_EXPIRED", "validUntil": "YYYY-MM-DD"}. nil for the others
// (pure, tested).
func ErrorDetails(err error) map[string]string {
	if errors.Is(err, ErrIdentificationInUse) { // invsys #44
		return map[string]string{"code": ErrorCodeIdentificationInUse}
	}
	var tooMany *TooManyLoginTestsError // invsys #48
	if errors.As(err, &tooMany) {
		return map[string]string{
			"code":              ErrorCodeTooManyLoginTests,
			"retryAfterSeconds": strconv.Itoa(RetryAfterSeconds(tooMany.RetryAfter)),
		}
	}
	var expired *P12ExpiredError
	if errors.As(err, &expired) {
		return map[string]string{
			"code":       ErrorCodeP12Expired,
			"validUntil": expired.ValidUntil.Format("2006-01-02"),
		}
	}
	return nil
}

// Billing modes of a Costa Rica company (invsys #5). Stored in
// tbl_inv_company.hacienda_enabled (TRUE = HACIENDA).
const (
	BillingModeHacienda     = "HACIENDA"      // electronic invoices sent to Hacienda
	BillingModeNoElectronic = "NO_ELECTRONIC" // invoices without Hacienda (no P12, no ATV)
)

// Countries supported by the invoicing core.
const (
	CountryCostaRica    = "CR"
	CountryUnitedStates = "US"
)

// Codes of what is still missing in the setup (the wizard shows them).
const (
	MissingCountry          = "COUNTRY"
	MissingHaciendaData     = "HACIENDA_DATA"
	MissingEconomicActivity = "ECONOMIC_ACTIVITY"
	MissingAtvUser          = "ATV_USER"
	MissingAtvPassword      = "ATV_PASSWORD"
	MissingP12              = "P12_FILE"
	MissingP12Expired       = "P12_EXPIRED"
	MissingUSConfig         = "US_CONFIG"
	MissingEncryptionKey    = "SERVER_ENCRYPTION_KEY"
)
