package blinvoicereceived

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/milbertk/invsys/bussunessLedger/blinvoicecompany"
	"github.com/milbertk/invsys/dataBasesLedger/invoicereceived"
	emailnotifier "github.com/milbertk/invsys/shared"
)

// Mailbox settings of a company (invsys #15, 2026-11-30). Only OWNER /
// MANAGER change them (router); the password is encrypted
// (INVSYS_ENCRYPTION_KEY) and never sent back.

// MailboxInput is the body of PUT / POST .../invoicing/mailbox(/test).
type MailboxInput struct {
	Mode     string `json:"mode"`
	Protocol string `json:"protocol"`
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Security string `json:"security"`
	Username string `json:"username"`
	Password string `json:"password"` // empty = keep the saved one (same server and user)
	Folder   string `json:"folder"`
}

// LastCheckView is the result of the last check of the mailbox.
type LastCheckView struct {
	At           *time.Time `json:"at"`
	OK           *bool      `json:"ok"`
	Message      string     `json:"message"`
	NewDocuments int        `json:"newDocuments"`
}

// AlephKView tells if the shared mailbox can be used and its address.
type AlephKView struct {
	Available bool   `json:"available"`
	Address   string `json:"address"`
}

// MailboxView is the answer of GET / PUT .../invoicing/mailbox.
type MailboxView struct {
	Mode         string         `json:"mode"`
	Protocol     string         `json:"protocol"`
	Host         string         `json:"host"`
	Port         int            `json:"port"`
	Security     string         `json:"security"`
	Username     string         `json:"username"`
	HasPassword  bool           `json:"hasPassword"`
	Folder       string         `json:"folder"`
	AlephK       AlephKView     `json:"alephk"`
	LastCheck    *LastCheckView `json:"lastCheck"`
	CheckMinutes int            `json:"checkMinutes"`
	PDFDays      int            `json:"pdfDays"`
	FirstDays    int            `json:"firstDays"`
}

// TestResult is the answer of POST .../invoicing/mailbox/test.
type TestResult struct {
	OK       bool   `json:"ok"`
	Message  string `json:"message"`
	Messages int    `json:"messages"`
}

var hostPattern = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.-]{0,198}[A-Za-z0-9])?$`)

// requireHacienda checks that the company uses electronic invoice.
func requireHacienda(companyID string) error {
	mode, err := blinvoicecompany.CompanyBillingMode(companyID)
	if errors.Is(err, blinvoicecompany.ErrNoInvoicingSetup) {
		return ErrNotHacienda
	}
	if err != nil {
		return err
	}
	if mode != blinvoicecompany.BillingModeHacienda {
		return ErrNotHacienda
	}
	return nil
}

// ownMailboxKey identifies an own mailbox: new server, user or folder = new
// key, so a new mailbox is read from the start.
func ownMailboxKey(companyID string, cs connSettings) string {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.Join([]string{
		cs.Protocol, cs.Host, fmt.Sprint(cs.Port), cs.Username, cs.Folder,
	}, "|"))))
	return "OWN:" + companyID + ":" + hex.EncodeToString(sum[:8])
}

// AlephKMailboxKey is the key of the shared mailbox.
const AlephKMailboxKey = "ALEPHK"

// BGetMailbox returns the mailbox settings of the company (no password).
func BGetMailbox(companyID string) (*MailboxView, error) {
	companyID = strings.TrimSpace(companyID)
	if err := requireHacienda(companyID); err != nil {
		return nil, err
	}
	config, err := invoicereceived.SelectMailboxConfig(companyID)
	if err != nil {
		return nil, err
	}
	return buildView(companyID, config)
}

func buildView(companyID string, config *invoicereceived.MailboxConfigS) (*MailboxView, error) {
	s := LoadSettings()
	view := &MailboxView{
		Mode: invoicereceived.ModeOff, Protocol: ProtocolIMAP, Security: SecuritySSL, Folder: "INBOX",
		Port: defaultPort(ProtocolIMAP, SecuritySSL), CheckMinutes: s.CheckMinutes, PDFDays: s.PDFDays, FirstDays: s.FirstDays,
	}
	if box, _ := LoadAlephKMailbox(); box != nil {
		view.AlephK = AlephKView{Available: true, Address: box.Address}
	}
	if config == nil {
		return view, nil
	}
	view.Mode, view.Protocol, view.Security, view.Folder = config.Mode, config.Protocol, config.Security, config.Folder
	view.Host, view.Username = deref(config.Host), deref(config.Username)
	if config.Port != nil {
		view.Port = *config.Port
	}
	view.HasPassword = config.PasswordEnc != nil && *config.PasswordEnc != ""

	key := ""
	switch config.Mode {
	case invoicereceived.ModeOwn:
		key = ownMailboxKey(companyID, connSettings{Protocol: view.Protocol, Host: view.Host, Port: view.Port, Username: view.Username, Folder: view.Folder})
	case invoicereceived.ModeAlephK:
		key = AlephKMailboxKey
	}
	if key != "" {
		state, err := invoicereceived.SelectMailboxState(key)
		if err != nil {
			return nil, err
		}
		if state != nil && state.LastCheckAt != nil {
			view.LastCheck = &LastCheckView{At: state.LastCheckAt, OK: state.LastCheckOK, Message: deref(state.LastCheckMessage), NewDocuments: state.LastCheckNew}
		}
	}
	return view, nil
}

// normalizeInput validates the settings; saved = the current row (to keep
// its password when the server and user did not change).
func normalizeInput(input MailboxInput, saved *invoicereceived.MailboxConfigS, s Settings) (MailboxInput, *string, error) {
	in := MailboxInput{
		Mode:     strings.ToUpper(strings.TrimSpace(input.Mode)),
		Protocol: strings.ToUpper(strings.TrimSpace(input.Protocol)),
		Host:     strings.ToLower(strings.TrimSpace(input.Host)),
		Port:     input.Port,
		Security: strings.ToUpper(strings.TrimSpace(input.Security)),
		Username: strings.TrimSpace(input.Username),
		Password: input.Password,
		Folder:   strings.TrimSpace(input.Folder),
	}
	switch in.Mode {
	case invoicereceived.ModeOff, invoicereceived.ModeAlephK:
		if in.Mode == invoicereceived.ModeAlephK {
			if box, _ := LoadAlephKMailbox(); box == nil {
				return in, nil, ErrAlephKUnavailable
			}
		}
		// Keep the own mailbox data (switching back is easy), without checks.
		if saved != nil {
			return MailboxInput{Mode: in.Mode, Protocol: saved.Protocol, Host: deref(saved.Host), Port: derefInt(saved.Port),
				Security: saved.Security, Username: deref(saved.Username), Folder: saved.Folder}, saved.PasswordEnc, nil
		}
		return MailboxInput{Mode: in.Mode, Protocol: ProtocolIMAP, Security: SecuritySSL, Folder: "INBOX"}, nil, nil
	case invoicereceived.ModeOwn:
	default:
		return in, nil, invalid("mode must be OFF, OWN or ALEPHK")
	}

	if in.Protocol != ProtocolIMAP && in.Protocol != ProtocolPOP3 {
		return in, nil, invalid("protocol must be IMAP or POP3")
	}
	if in.Security == "" {
		in.Security = SecuritySSL
	}
	if in.Security != SecuritySSL && in.Security != SecurityStartTLS && !(in.Security == SecurityNone && s.AllowInsecure) {
		return in, nil, invalid("security must be SSL or STARTTLS")
	}
	in.Host = strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(in.Host, "imaps://"), "pop3s://"), "/")
	if !hostPattern.MatchString(in.Host) || !strings.Contains(in.Host, ".") && !s.AllowInsecure {
		return in, nil, invalid("write the mail server name (for example imap.yourdomain.com)")
	}
	if in.Port == 0 {
		in.Port = defaultPort(in.Protocol, in.Security)
	}
	if in.Port < 1 || in.Port > 65535 {
		return in, nil, invalid("the port must be between 1 and 65535")
	}
	if in.Username == "" || len([]rune(in.Username)) > 200 {
		return in, nil, invalid("the mailbox user is required (up to 200 characters)")
	}
	if in.Protocol == ProtocolPOP3 || in.Folder == "" {
		in.Folder = "INBOX"
	}
	if len([]rune(in.Folder)) > 200 {
		return in, nil, invalid("the folder can have up to 200 characters")
	}
	if len(in.Password) > 500 {
		return in, nil, invalid("the password is too long")
	}

	if in.Password != "" {
		return in, nil, nil
	}
	// Keep the saved password only for the same server and user (a password
	// is never sent to a different server without typing it again).
	if saved != nil && saved.PasswordEnc != nil && *saved.PasswordEnc != "" &&
		strings.EqualFold(deref(saved.Host), in.Host) && deref(saved.Username) == in.Username {
		return in, saved.PasswordEnc, nil
	}
	return in, nil, invalid("write the password of the mailbox")
}

// BSaveMailbox saves the mailbox settings of the company.
func BSaveMailbox(companyID, userID string, input MailboxInput) (*MailboxView, error) {
	companyID = strings.TrimSpace(companyID)
	if err := requireHacienda(companyID); err != nil {
		return nil, err
	}
	saved, err := invoicereceived.SelectMailboxConfig(companyID)
	if err != nil {
		return nil, err
	}
	in, keptPassword, err := normalizeInput(input, saved, LoadSettings())
	if err != nil {
		return nil, err
	}

	passwordEnc := keptPassword
	if in.Mode == invoicereceived.ModeOwn && in.Password != "" {
		if err := emailnotifier.EncryptionKeyReady(); err != nil {
			return nil, err
		}
		enc, err := emailnotifier.EncryptSecret(in.Password)
		if err != nil {
			return nil, fmt.Errorf("failed to encrypt the mailbox password: %w", err)
		}
		passwordEnc = &enc
	}

	config := &invoicereceived.MailboxConfigS{
		CompanyID:       companyID,
		Mode:            in.Mode,
		Protocol:        in.Protocol,
		Host:            optional(in.Host),
		Security:        in.Security,
		Username:        optional(in.Username),
		PasswordEnc:     passwordEnc,
		Folder:          in.Folder,
		UpdatedByUserID: optional(userID),
	}
	if in.Port > 0 {
		port := in.Port
		config.Port = &port
	}
	if config.Protocol == "" {
		config.Protocol = ProtocolIMAP
	}
	if config.Security == "" {
		config.Security = SecuritySSL
	}
	if config.Folder == "" {
		config.Folder = "INBOX"
	}
	if err := config.Upsert(); err != nil {
		return nil, err
	}
	return buildView(companyID, config)
}

// BTestMailbox connects to the mailbox of the input (with the saved password
// when none is typed) and counts its messages. Nothing is saved.
func BTestMailbox(companyID string, input MailboxInput) (*TestResult, error) {
	companyID = strings.TrimSpace(companyID)
	if err := requireHacienda(companyID); err != nil {
		return nil, err
	}
	s := LoadSettings()
	if strings.EqualFold(strings.TrimSpace(input.Mode), invoicereceived.ModeAlephK) {
		box, reason := LoadAlephKMailbox()
		if box == nil {
			return &TestResult{OK: false, Message: "The AlephK mailbox is " + reason}, nil
		}
		count, err := testMailbox(box.Conn, s)
		if err != nil {
			return &TestResult{OK: false, Message: friendlyError(err)}, nil
		}
		return &TestResult{OK: true, Message: "The AlephK mailbox is working.", Messages: count}, nil
	}
	input.Mode = invoicereceived.ModeOwn
	saved, err := invoicereceived.SelectMailboxConfig(companyID)
	if err != nil {
		return nil, err
	}
	in, keptPassword, err := normalizeInput(input, saved, s)
	if err != nil {
		return nil, err
	}
	password := in.Password
	if password == "" && keptPassword != nil {
		password, err = emailnotifier.DecryptSecret(*keptPassword)
		if err != nil {
			return nil, fmt.Errorf("the saved mailbox password can not be read: %w", err)
		}
	}
	cs := connSettings{Protocol: in.Protocol, Host: in.Host, Port: in.Port, Security: in.Security, Username: in.Username, Password: password, Folder: in.Folder}
	count, err := testMailbox(cs, s)
	if err != nil {
		return &TestResult{OK: false, Message: friendlyError(err)}, nil
	}
	return &TestResult{OK: true, Message: fmt.Sprintf("Connected: %d messages in %s.", count, in.Folder), Messages: count}, nil
}

// ownConnSettings returns the connection of a saved own mailbox (password
// decrypted).
func ownConnSettings(config *invoicereceived.MailboxConfigS) (connSettings, error) {
	if config.PasswordEnc == nil {
		return connSettings{}, errors.New("the mailbox has no password")
	}
	password, err := emailnotifier.DecryptSecret(*config.PasswordEnc)
	if err != nil {
		return connSettings{}, fmt.Errorf("the saved mailbox password can not be read: %w", err)
	}
	cs := connSettings{
		Protocol: config.Protocol, Host: deref(config.Host), Security: config.Security,
		Username: deref(config.Username), Password: password, Folder: config.Folder,
	}
	cs.Port = defaultPort(cs.Protocol, cs.Security)
	if config.Port != nil {
		cs.Port = *config.Port
	}
	return cs, nil
}

func deref(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func derefInt(value *int) int {
	if value == nil {
		return 0
	}
	return *value
}
