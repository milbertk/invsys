package blinvoicecompany

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
	"github.com/milbertk/invsys/dataBasesLedger/invoicecompany"
	emailnotifier "github.com/milbertk/invsys/shared"
)

// P12 key maintenance (invsys #5, 2026-11-19).
// The key is NOT needed the first time the company is configured. It is
// added, replaced or removed later here, without sending the whole form
// again. Costa Rica only; the company data must be saved first.

// P12DeleteResult is the answer of the removal (no secrets).
type P12DeleteResult struct {
	Removed bool       `json:"removed"` // false = there was no key to remove
	Setup   *SetupView `json:"setup"`
}

// BSaveP12 adds or replaces the P12 key (file + PIN), or changes only the
// PIN of the saved file (pin without file). The file is opened with the PIN
// and an expired certificate is refused BEFORE saving.
func BSaveP12(companyID, pin string, upload *P12Upload) (*HaciendaSaveResult, error) {
	companyID = strings.TrimSpace(companyID)
	if len(pin) > 100 {
		return nil, errors.New("invalid p12Pin: too long")
	}
	hasFile := upload != nil && len(upload.Data) > 0
	if !hasFile && pin == "" {
		return nil, errors.New("p12 is required: send the .p12 file with its p12Pin (or p12Pin alone to change the PIN)")
	}
	if _, err := requireCountry(companyID, CountryCostaRica); err != nil {
		return nil, err
	}
	if err := emailnotifier.EncryptionKeyReady(); err != nil {
		return nil, fmt.Errorf("server configuration error: %w", err)
	}

	config, exists, err := loadHaciendaConfig(companyID)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, ErrHaciendaDataFirst
	}

	result := &HaciendaSaveResult{Environment: config.Environment}
	if err := applyP12(&config, exists, pin, upload, result); err != nil {
		return nil, err
	}

	err = dbmanager.WithTx(func(tx *sql.Tx) error {
		return config.Upsert(tx)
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

// BDeleteP12 removes the saved P12 key (file, PIN, owner, expiry). The
// company data and the ATV user/password are kept. Removing twice is fine.
func BDeleteP12(companyID string) (*P12DeleteResult, error) {
	companyID = strings.TrimSpace(companyID)
	if _, err := requireCountry(companyID, CountryCostaRica); err != nil {
		return nil, err
	}

	result := &P12DeleteResult{}
	err := dbmanager.WithTx(func(tx *sql.Tx) error {
		removed, err := invoicecompany.ClearP12(tx, companyID)
		result.Removed = removed
		return err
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
