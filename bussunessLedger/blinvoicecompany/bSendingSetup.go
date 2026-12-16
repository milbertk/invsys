package blinvoicecompany

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/milbertk/invsys/dataBasesLedger/invoicecompany"
	emailnotifier "github.com/milbertk/invsys/shared"
)

// What invsys needs to sign and send the documents of a company (invsys #24,
// 2026-12-03): its Hacienda environment, the ATV API user and password, and
// the .p12 key with its PIN. The secrets are decrypted only in memory, never
// logged and never returned by an endpoint.

var (
	// ErrSendingNotHacienda: the company does not use electronic invoice.
	ErrSendingNotHacienda = errors.New("the company does not use electronic invoice (Hacienda); complete the Company configuration")
	// ErrSendingNoCredentials: no ATV API user / password saved.
	ErrSendingNoCredentials = errors.New("save the ATV API user and password of Hacienda in Company configuration")
	// ErrSendingNoKey: no .p12 key saved.
	ErrSendingNoKey = errors.New("upload the .p12 key of Hacienda and its PIN in Company configuration")
)

// SendingSetup is the configuration used to sign and send.
type SendingSetup struct {
	Environment string // SANDBOX | PRODUCTION
	Username    string
	Password    string // decrypted only in memory
	P12         []byte // decrypted only in memory
	PIN         string // decrypted only in memory
	// Fingerprint changes every time the ATV user / password or the .p12 is
	// saved again (it is a short hash of the encrypted values, not a secret).
	Fingerprint string
}

// LoadSendingSetup reads and decrypts the configuration of the company.
func LoadSendingSetup(companyID string) (*SendingSetup, error) {
	mode, err := CompanyBillingMode(companyID)
	if errors.Is(err, ErrNoInvoicingSetup) {
		return nil, ErrSendingNotHacienda
	}
	if err != nil {
		return nil, err
	}
	if mode != BillingModeHacienda {
		return nil, ErrSendingNotHacienda
	}
	config := invoicecompany.HaciendaConfigS{CompanyID: strings.TrimSpace(companyID)}
	if err := config.Select(); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrSendingNoCredentials
		}
		return nil, fmt.Errorf("failed to load Hacienda configuration: %w", err)
	}
	text := func(p *string) string {
		if p == nil {
			return ""
		}
		return strings.TrimSpace(*p)
	}
	if text(config.AtvUsername) == "" || text(config.AtvPasswordEnc) == "" {
		return nil, ErrSendingNoCredentials
	}
	if text(config.P12FileEnc) == "" || text(config.P12PinEnc) == "" {
		return nil, ErrSendingNoKey
	}
	environment := strings.ToUpper(strings.TrimSpace(config.Environment))
	if environment == "" {
		environment = "SANDBOX"
	}
	sum := sha256.Sum256([]byte(environment + "|" + text(config.AtvUsername) + "|" + text(config.AtvPasswordEnc) +
		"|" + text(config.P12FileEnc) + "|" + text(config.P12PinEnc)))

	password, err := emailnotifier.DecryptSecret(*config.AtvPasswordEnc)
	if err != nil {
		return nil, fmt.Errorf("failed to read the ATV password: %w", err)
	}
	p12, err := emailnotifier.DecryptBytes(*config.P12FileEnc)
	if err != nil {
		return nil, fmt.Errorf("failed to read the saved .p12: %w", err)
	}
	pin, err := emailnotifier.DecryptSecret(*config.P12PinEnc)
	if err != nil {
		return nil, fmt.Errorf("failed to read the .p12 PIN: %w", err)
	}
	return &SendingSetup{
		Environment: environment,
		Username:    text(config.AtvUsername),
		Password:    password,
		P12:         p12,
		PIN:         pin,
		Fingerprint: hex.EncodeToString(sum[:8]),
	}, nil
}
