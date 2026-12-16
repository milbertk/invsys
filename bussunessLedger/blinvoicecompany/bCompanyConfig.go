package blinvoicecompany

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
	"github.com/milbertk/invsys/dataBasesLedger/invoicecompany"
	emailnotifier "github.com/milbertk/invsys/shared"
)

// Company configuration (invsys #5, 2026-11-19).
// ONE service receives the whole "Company configuration" screen of a Costa
// Rica company and saves it in the invsys database in ONE transaction:
//   - billing mode: HACIENDA (electronic) or NO_ELECTRONIC
//   - legal representative
//   - company data for the invoice (identification, names, address, email,
//     phone, branch, terminal, Hacienda environment)
//   - optional: ATV user/password, P12 file + PIN, economic activities, logo
// The P12 key and the ATV password are NOT needed the first time; GET setup
// lists what is still missing.

// CompanyConfigInput is the "data" JSON of PUT .../setup/company. The
// HaciendaInput fields are at the same level (embedded).
type CompanyConfigInput struct {
	HaciendaInput
	BillingMode         string          `json:"billingMode"`         // HACIENDA | NO_ELECTRONIC
	LegalRepresentative *string         `json:"legalRepresentative"` // optional
	Activities          []ActivityInput `json:"activities"`          // optional: empty = keep the saved ones
	RemoveLogo          bool            `json:"removeLogo"`          // true = delete the saved logo
}

// LogoUpload is the logo image sent with the form (nil = keep the saved one).
type LogoUpload struct {
	FileName string
	Data     []byte
}

// MaxLogoBytes: 300 KB (same limit as the database check in sql/03).
const MaxLogoBytes = 300 * 1024

// CompanyConfigResult is the answer of the save (no secrets).
type CompanyConfigResult struct {
	Setup           *SetupView `json:"setup"`
	BillingMode     string     `json:"billingMode"`
	Environment     string     `json:"environment"`
	P12Replaced     bool       `json:"p12Replaced"`
	PinChanged      bool       `json:"pinChanged"`
	PasswordSet     bool       `json:"passwordSet"`
	ActivitiesSaved bool       `json:"activitiesSaved"`
	LogoSaved       bool       `json:"logoSaved"`
	LogoRemoved     bool       `json:"logoRemoved"`
}

// NormalizeBillingMode accepts HACIENDA / NO_ELECTRONIC (any case, spaces ignored).
func NormalizeBillingMode(value string) (string, error) {
	mode := strings.ToUpper(strings.TrimSpace(value))
	switch mode {
	case BillingModeHacienda, BillingModeNoElectronic:
		return mode, nil
	case "":
		return "", errors.New("billingMode is required (HACIENDA or NO_ELECTRONIC)")
	default:
		return "", errors.New("invalid billingMode: use HACIENDA (electronic) or NO_ELECTRONIC")
	}
}

// ValidateLogo checks the image (pure, tested): PNG or JPEG, max 300 KB.
// Returns the content type, or "" when no logo was sent.
func ValidateLogo(upload *LogoUpload) (string, error) {
	if upload == nil || len(upload.Data) == 0 {
		return "", nil
	}
	if len(upload.Data) > MaxLogoBytes {
		return "", errors.New("invalid logo: the image is too big (max 300 KB)")
	}
	contentType := http.DetectContentType(upload.Data) // reads the real bytes, not the file name
	switch contentType {
	case "image/png", "image/jpeg":
		return contentType, nil
	default:
		return "", errors.New("invalid logo: use a PNG or JPEG image")
	}
}

// ValidateCompanyConfig normalizes and checks the whole form (pure, tested).
func ValidateCompanyConfig(input *CompanyConfigInput, logo *LogoUpload) ([]invoicecompany.EconomicActivityS, string, error) {
	mode, err := NormalizeBillingMode(input.BillingMode)
	if err != nil {
		return nil, "", err
	}
	input.BillingMode = mode

	input.LegalRepresentative = cleanOptional(input.LegalRepresentative)
	if input.LegalRepresentative != nil && runeCount(*input.LegalRepresentative) > 150 {
		return nil, "", errors.New("invalid legalRepresentative: maximum 150 characters")
	}

	if err := ValidateHaciendaInput(&input.HaciendaInput); err != nil {
		return nil, "", err
	}

	var activities []invoicecompany.EconomicActivityS
	if len(input.Activities) > 0 {
		activities, err = ValidateActivities(input.Activities)
		if err != nil {
			return nil, "", err
		}
	}

	logoType, err := ValidateLogo(logo)
	if err != nil {
		return nil, "", err
	}
	if logoType != "" && input.RemoveLogo {
		return nil, "", errors.New("invalid logo: send a new logo or removeLogo, not both")
	}
	return activities, logoType, nil
}

// BSaveCompanyConfig saves the company configuration of a Costa Rica company.
// The first time it also turns on invoicing (company copy from usersAK) and
// sets the country to CR. A United States company must change its country
// first (409).
func BSaveCompanyConfig(companyID string, input CompanyConfigInput, p12 *P12Upload, logo *LogoUpload) (*CompanyConfigResult, error) {
	companyID = strings.TrimSpace(companyID)

	// invsys #7: the screen does not send the legal name; it comes from the
	// AlephK company (usersAK), like the company name.
	if strings.TrimSpace(input.LegalName) == "" {
		source, err := invoicecompany.SelectSourceCompany(companyID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, ErrCompanyNotFound
			}
			return nil, err
		}
		input.LegalName, input.CommercialName = NamesFromAlephK(source, input.CommercialName)
	}

	activities, logoType, err := ValidateCompanyConfig(&input, logo)
	if err != nil {
		return nil, err
	}

	company := &invoicecompany.InvCompanyS{CompanyID: companyID}
	if err := company.Select(); err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
	} else if company.InvoicingCountry != nil && *company.InvoicingCountry == CountryUnitedStates {
		return nil, ErrWrongCountry
	}

	// invsys #44: one identification number invoices from one company.
	if err := identificationFree(companyID, input.IdentificationNumber, input.BillingMode == BillingModeHacienda); err != nil {
		return nil, err
	}

	// The encryption key is needed only when secrets are sent.
	hasP12 := p12 != nil && len(p12.Data) > 0
	if input.AtvPassword != "" || input.P12Pin != "" || hasP12 {
		if err := emailnotifier.EncryptionKeyReady(); err != nil {
			return nil, fmt.Errorf("server configuration error: %w", err)
		}
	}

	config, hacienda, err := prepareHaciendaConfig(companyID, input.HaciendaInput, p12)
	if err != nil {
		return nil, err
	}

	result := &CompanyConfigResult{
		BillingMode:     input.BillingMode,
		Environment:     hacienda.Environment,
		P12Replaced:     hacienda.P12Replaced,
		PinChanged:      hacienda.PinChanged,
		PasswordSet:     hacienda.PasswordSet,
		ActivitiesSaved: len(activities) > 0,
		LogoSaved:       logoType != "",
	}

	err = dbmanager.WithTx(func(tx *sql.Tx) error {
		if _, err := copyCompany(tx, companyID); err != nil { // creates or refreshes the copy
			return err
		}
		if err := invoicecompany.UpdateCompanyProfile(tx, companyID, input.BillingMode == BillingModeHacienda, input.LegalRepresentative); err != nil {
			return err
		}
		if err := config.Upsert(tx); err != nil {
			return err
		}
		if len(activities) > 0 {
			// invsys #47: the guard of #46 also here (the screen saves the
			// list with the company configuration): an activity used by an
			// active brand can not be removed.
			if err := keepBrandActivities(tx, companyID, activities); err != nil {
				return err
			}
			if err := invoicecompany.ReplaceActivities(tx, companyID, activities); err != nil {
				return err
			}
		}
		if logoType != "" {
			name := cleanText(logo.FileName)
			if runeCount(name) > 200 {
				name = string([]rune(name)[:200])
			}
			var fileName *string
			if name != "" {
				fileName = &name
			}
			row := &invoicecompany.CompanyLogoS{CompanyID: companyID, ContentType: logoType, FileName: fileName, Data: logo.Data}
			if err := row.Upsert(tx); err != nil {
				return err
			}
		}
		if input.RemoveLogo {
			removed, err := invoicecompany.DeleteLogo(tx, companyID)
			if err != nil {
				return err
			}
			result.LogoRemoved = removed
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	setup, err := BGetSetupStatus(companyID)
	if err != nil {
		return nil, err
	}
	result.Setup = setup
	return result, nil
}

// NamesFromAlephK returns the names for Hacienda when the request has no
// legalName (pure, tested; invsys #7):
//   - legal name  = the legal name of the AlephK company, or its company name;
//   - commercial  = the one sent, or the company name when it differs from
//     the legal name (e.g. "Soda La Esquina" of "Quantum Systems S.A.").
//
// Hacienda limits: legal name 100, commercial name 80 characters.
func NamesFromAlephK(source *invoicecompany.InvCompanyS, commercial *string) (string, *string) {
	companyName := cleanText(source.CompanyName)
	legal := companyName
	if source.LegalName != nil && cleanText(*source.LegalName) != "" {
		legal = cleanText(*source.LegalName)
	}
	legal = cutRunes(legal, 100)

	if c := cleanOptional(commercial); c != nil {
		return legal, c
	}
	if companyName != "" && !strings.EqualFold(companyName, legal) {
		name := cutRunes(companyName, 80)
		return legal, &name
	}
	return legal, nil
}

func cutRunes(value string, max int) string {
	if runeCount(value) > max {
		return strings.TrimSpace(string([]rune(value)[:max]))
	}
	return value
}

// BGetCompanyLogo returns the logo WITH its image (ErrLogoNotFound when none).
func BGetCompanyLogo(companyID string) (*invoicecompany.CompanyLogoS, error) {
	logo := &invoicecompany.CompanyLogoS{CompanyID: strings.TrimSpace(companyID)}
	if err := logo.Select(); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrLogoNotFound
		}
		return nil, err
	}
	return logo, nil
}
