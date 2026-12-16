package blinvoicecompany

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
	"github.com/milbertk/invsys/dataBasesLedger/invoicecompany"
	emailnotifier "github.com/milbertk/invsys/shared"
)

// HaciendaView is the Hacienda configuration as the screen sees it: never the
// secrets, only whether they are saved.
type HaciendaView struct {
	invoicecompany.HaciendaConfigS
	HasAtvPassword bool `json:"hasAtvPassword"`
	HasP12         bool `json:"hasP12"`
	P12Expired     bool `json:"p12Expired"`
	// invsys #9 (2026-11-26): key status for the screens, recalculated on
	// every GET setup. Empty / omitted when no key is saved.
	P12Status      string `json:"p12Status,omitempty"`      // VALID | EXPIRES_SOON | EXPIRED
	P12DaysLeft    *int   `json:"p12DaysLeft,omitempty"`    // whole days left, negative once expired
	P12WarningDays int    `json:"p12WarningDays,omitempty"` // warning period (30)
}

// SetupView is the answer of GET setup: the company copy, the configuration
// of its country and what is still missing.
type SetupView struct {
	CompanyID        string                             `json:"companyId"`
	Activated        bool                               `json:"activated"` // the company copy exists
	Company          *invoicecompany.InvCompanyS        `json:"company,omitempty"`
	InvoicingCountry string                             `json:"invoicingCountry,omitempty"`
	HaciendaEnabled  bool                               `json:"haciendaEnabled"`
	BillingMode      string                             `json:"billingMode,omitempty"` // CR: HACIENDA | NO_ELECTRONIC (invsys #5)
	Logo             *invoicecompany.CompanyLogoS       `json:"logo,omitempty"`        // info only, the image is GET .../logo (invsys #5)
	Hacienda         *HaciendaView                      `json:"hacienda,omitempty"`
	Activities       []invoicecompany.EconomicActivityS `json:"activities,omitempty"` // CR: active activities, default first (invsys #3)
	US               *invoicecompany.USConfigS          `json:"us,omitempty"`
	Missing          []string                           `json:"missing"`
	Ready            bool                               `json:"ready"`
}

// NormalizeCountry accepts CR / US (any case, spaces ignored).
func NormalizeCountry(value string) (string, error) {
	country := strings.ToUpper(strings.TrimSpace(value))
	switch country {
	case CountryCostaRica, CountryUnitedStates:
		return country, nil
	case "":
		return "", errors.New("country is required (CR or US)")
	default:
		return "", errors.New("invalid country: use CR (Costa Rica) or US (United States)")
	}
}

// copyCompany copies (or refreshes) the usersAK company into invsys.
func copyCompany(exec dbmanager.Executor, companyID string) (*invoicecompany.InvCompanyS, error) {
	source, err := invoicecompany.SelectSourceCompany(companyID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrCompanyNotFound
		}
		return nil, err
	}
	if strings.TrimSpace(source.CompanyName) == "" {
		source.CompanyName = companyID
	}
	if err := source.UpsertCopy(exec); err != nil {
		return nil, err
	}
	return source, nil
}

// BSaveCountry turns on invoicing for the company (copy from usersAK) and
// saves its country. CR switches Hacienda on; US switches it off. Changing
// the country keeps the other country's data (nothing is deleted).
func BSaveCountry(companyID, countryValue string) (*SetupView, error) {
	companyID = strings.TrimSpace(companyID)
	country, err := NormalizeCountry(countryValue)
	if err != nil {
		return nil, err
	}

	err = dbmanager.WithTx(func(tx *sql.Tx) error {
		if _, err := copyCompany(tx, companyID); err != nil {
			return err
		}
		return invoicecompany.UpdateCountry(tx, companyID, country, country == CountryCostaRica)
	})
	if err != nil {
		return nil, err
	}
	return BGetSetupStatus(companyID)
}

// requireCountry loads the company copy and checks its invoicing country.
func requireCountry(companyID, country string) (*invoicecompany.InvCompanyS, error) {
	company := &invoicecompany.InvCompanyS{CompanyID: companyID}
	if err := company.Select(); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrSetupNotStarted
		}
		return nil, err
	}
	if company.InvoicingCountry == nil || *company.InvoicingCountry == "" {
		return nil, ErrSetupNotStarted
	}
	if *company.InvoicingCountry != country {
		return nil, ErrWrongCountry
	}
	return company, nil
}

// BGetSetupStatus returns the setup of the company and what is missing.
func BGetSetupStatus(companyID string) (*SetupView, error) {
	companyID = strings.TrimSpace(companyID)
	view := &SetupView{CompanyID: companyID, Missing: []string{}}

	company := &invoicecompany.InvCompanyS{CompanyID: companyID}
	if err := company.Select(); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			view.Missing = append(view.Missing, MissingCountry)
			return view, nil // not activated yet
		}
		return nil, err
	}
	view.Activated = true
	view.Company = company
	view.HaciendaEnabled = company.HaciendaEnabled
	if company.InvoicingCountry != nil {
		view.InvoicingCountry = *company.InvoicingCountry
	}
	logo, err := loadLogoInfo(companyID)
	if err != nil {
		return nil, err
	}
	view.Logo = logo

	switch view.InvoicingCountry {
	case CountryCostaRica:
		view.BillingMode = billingModeOf(company.HaciendaEnabled)
		hacienda, err := loadHaciendaView(companyID)
		if err != nil {
			return nil, err
		}
		view.Hacienda = hacienda
		activities, err := invoicecompany.SelectActivities(companyID, false)
		if err != nil {
			return nil, err
		}
		view.Activities = activities
		view.Missing = append(view.Missing, costaRicaMissing(view.BillingMode, hacienda, activities, time.Now())...)
		if view.BillingMode == BillingModeHacienda && emailnotifier.EncryptionKeyReady() != nil {
			view.Missing = append(view.Missing, MissingEncryptionKey)
		}
	case CountryUnitedStates:
		us := &invoicecompany.USConfigS{CompanyID: companyID}
		if err := us.Select(); err != nil {
			if !errors.Is(err, sql.ErrNoRows) {
				return nil, err
			}
			view.Missing = append(view.Missing, MissingUSConfig)
		} else {
			view.US = us
		}
	default:
		view.Missing = append(view.Missing, MissingCountry)
	}

	view.Ready = len(view.Missing) == 0
	return view, nil
}

// billingModeOf turns the hacienda_enabled flag into the billing mode (invsys #5).
func billingModeOf(haciendaEnabled bool) string {
	if haciendaEnabled {
		return BillingModeHacienda
	}
	return BillingModeNoElectronic
}

// costaRicaMissing lists what a Costa Rica company still needs, by billing
// mode (pure, tested; invsys #5). NO_ELECTRONIC only needs the company data;
// HACIENDA also needs the ATV user/password, the P12 key and an activity.
func costaRicaMissing(mode string, h *HaciendaView, activities []invoicecompany.EconomicActivityS, now time.Time) []string {
	if mode == BillingModeNoElectronic {
		if h == nil {
			return []string{MissingHaciendaData}
		}
		return []string{}
	}
	missing := haciendaMissing(h, now)
	if h != nil { // without Hacienda data, HACIENDA_DATA already says it
		missing = append(missing, activitiesMissing(activities)...)
	}
	return missing
}

// loadLogoInfo returns the logo information (no image) or nil (invsys #5).
func loadLogoInfo(companyID string) (*invoicecompany.CompanyLogoS, error) {
	logo := &invoicecompany.CompanyLogoS{CompanyID: companyID}
	if err := logo.SelectInfo(); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to load company logo: %w", err)
	}
	return logo, nil
}

// loadHaciendaView returns nil when the Hacienda data was never saved.
func loadHaciendaView(companyID string) (*HaciendaView, error) {
	config := invoicecompany.HaciendaConfigS{CompanyID: companyID}
	if err := config.Select(); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to load Hacienda configuration: %w", err)
	}
	view := &HaciendaView{
		HaciendaConfigS: config,
		HasAtvPassword:  config.AtvPasswordEnc != nil && *config.AtvPasswordEnc != "",
		HasP12:          config.P12FileEnc != nil && *config.P12FileEnc != "" && config.P12PinEnc != nil && *config.P12PinEnc != "",
	}
	// invsys #9: status + days left (also sets P12Expired, same rule as before).
	applyP12Status(view, time.Now())
	return view, nil
}

// haciendaMissing lists what the Costa Rica setup still needs (pure, tested).
func haciendaMissing(h *HaciendaView, now time.Time) []string {
	if h == nil {
		return []string{MissingHaciendaData, MissingAtvUser, MissingAtvPassword, MissingP12}
	}
	missing := []string{}
	if h.AtvUsername == nil || strings.TrimSpace(*h.AtvUsername) == "" {
		missing = append(missing, MissingAtvUser)
	}
	if !h.HasAtvPassword {
		missing = append(missing, MissingAtvPassword)
	}
	switch {
	case !h.HasP12:
		missing = append(missing, MissingP12)
	case h.P12ValidUntil != nil && !h.P12ValidUntil.After(now):
		missing = append(missing, MissingP12Expired)
	}
	return missing
}
