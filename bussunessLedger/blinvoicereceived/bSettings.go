package blinvoicereceived

import (
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
)

// Settings of the received documents, from the invsys environment (.env).
// All of them are optional (invsys #15, 2026-11-30):
//
//	INVSYS_MAILBOX_CHECK_MINUTES   automatic check every N minutes (default 10; 0 = only "Check now")
//	INVSYS_MAILBOX_FIRST_DAYS      first read of a mailbox: e-mails of the last N days (default 30)
//	INVSYS_MAILBOX_MAX_PER_CHECK   e-mails downloaded per mailbox and check (default 50)
//	INVSYS_RECEIVED_PDF_DAYS       PDF files are removed after N days (default 30; 0 = keep them)
//	INVSYS_MAILBOX_MAX_EMAIL_MB    bigger e-mails are skipped (default 25)
//	INVSYS_MAILBOX_ALLOW_INSECURE  true = allow servers without TLS and private addresses
//	                               (ONLY for local tests; never in production)
//
// The shared AlephK mailbox (mode ALEPHK), optional:
//
//	INVSYS_ALEPH_MAILBOX_ADDRESS   address the companies give to their suppliers (shown on the screen)
//	INVSYS_ALEPH_MAILBOX_PROTOCOL  IMAP (default) | POP3
//	INVSYS_ALEPH_MAILBOX_HOST, INVSYS_ALEPH_MAILBOX_PORT (default 993 / 995)
//	INVSYS_ALEPH_MAILBOX_SECURITY  SSL (default) | STARTTLS
//	INVSYS_ALEPH_MAILBOX_USER, INVSYS_ALEPH_MAILBOX_PASSWORD
//	INVSYS_ALEPH_MAILBOX_FOLDER    IMAP folder (default INBOX)

// Settings are the limits of the mailbox checks.
type Settings struct {
	CheckMinutes  int
	FirstDays     int
	MaxPerCheck   int
	PDFDays       int
	MaxEmailBytes int64
	MaxFileBytes  int64
	AllowInsecure bool
}

// LoadSettings reads the settings (defaults for empty or wrong values).
func LoadSettings() Settings {
	maxEmailMB := envInt("INVSYS_MAILBOX_MAX_EMAIL_MB", 25, 1, 100)
	return Settings{
		CheckMinutes:  envInt("INVSYS_MAILBOX_CHECK_MINUTES", 10, 0, 1440),
		FirstDays:     envInt("INVSYS_MAILBOX_FIRST_DAYS", 30, 1, 365),
		MaxPerCheck:   envInt("INVSYS_MAILBOX_MAX_PER_CHECK", 50, 1, 500),
		PDFDays:       envInt("INVSYS_RECEIVED_PDF_DAYS", 30, 0, 3650),
		MaxEmailBytes: int64(maxEmailMB) * 1024 * 1024,
		MaxFileBytes:  10 * 1024 * 1024,
		AllowInsecure: strings.EqualFold(strings.TrimSpace(os.Getenv("INVSYS_MAILBOX_ALLOW_INSECURE")), "true"),
	}
}

// connSettings are the data needed to read one mailbox.
type connSettings struct {
	Protocol string
	Host     string
	Port     int
	Security string
	Username string
	Password string
	Folder   string
}

// AlephKMailbox is the shared mailbox (from the environment).
type AlephKMailbox struct {
	Address string
	Conn    connSettings
}

// LoadAlephKMailbox returns the shared mailbox, or nil and the reason when it
// is not configured.
func LoadAlephKMailbox() (*AlephKMailbox, string) {
	get := func(name string) string { return strings.TrimSpace(os.Getenv("INVSYS_ALEPH_MAILBOX_" + name)) }
	box := &AlephKMailbox{
		Address: get("ADDRESS"),
		Conn: connSettings{
			Protocol: strings.ToUpper(get("PROTOCOL")),
			Host:     get("HOST"),
			Security: strings.ToUpper(get("SECURITY")),
			Username: get("USER"),
			Password: os.Getenv("INVSYS_ALEPH_MAILBOX_PASSWORD"),
			Folder:   get("FOLDER"),
		},
	}
	if box.Conn.Protocol == "" {
		box.Conn.Protocol = ProtocolIMAP
	}
	if box.Conn.Security == "" {
		box.Conn.Security = SecuritySSL
	}
	if box.Conn.Folder == "" {
		box.Conn.Folder = "INBOX"
	}
	box.Conn.Port = defaultPort(box.Conn.Protocol, box.Conn.Security)
	if value := get("PORT"); value != "" {
		port, err := strconv.Atoi(value)
		if err != nil || port < 1 || port > 65535 {
			return nil, "INVSYS_ALEPH_MAILBOX_PORT must be a number between 1 and 65535"
		}
		box.Conn.Port = port
	}

	missing := []string{}
	for name, value := range map[string]string{
		"INVSYS_ALEPH_MAILBOX_ADDRESS": box.Address, "INVSYS_ALEPH_MAILBOX_HOST": box.Conn.Host,
		"INVSYS_ALEPH_MAILBOX_USER": box.Conn.Username, "INVSYS_ALEPH_MAILBOX_PASSWORD": box.Conn.Password,
	} {
		if value == "" {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		return nil, "not configured (missing " + strings.Join(sorted(missing), ", ") + ")"
	}
	if box.Conn.Protocol != ProtocolIMAP && box.Conn.Protocol != ProtocolPOP3 {
		return nil, "INVSYS_ALEPH_MAILBOX_PROTOCOL must be IMAP or POP3"
	}
	if box.Conn.Security != SecuritySSL && box.Conn.Security != SecurityStartTLS &&
		!(box.Conn.Security == SecurityNone && LoadSettings().AllowInsecure) {
		return nil, "INVSYS_ALEPH_MAILBOX_SECURITY must be SSL or STARTTLS"
	}
	return box, ""
}

// Summary describes the settings for the startup log (no secrets).
func Summary() string {
	s := LoadSettings()
	check := "only with Check now"
	if s.CheckMinutes > 0 {
		check = fmt.Sprintf("every %d min", s.CheckMinutes)
	}
	pdf := "kept"
	if s.PDFDays > 0 {
		pdf = fmt.Sprintf("removed after %d days", s.PDFDays)
	}
	aleph := "AlephK mailbox: "
	if box, reason := LoadAlephKMailbox(); box != nil {
		aleph += fmt.Sprintf("%s (%s %s:%d)", box.Address, box.Conn.Protocol, box.Conn.Host, box.Conn.Port)
	} else {
		aleph += reason
	}
	insecure := ""
	if s.AllowInsecure {
		insecure = "; WARNING: INVSYS_MAILBOX_ALLOW_INSECURE=true (local tests only)"
	}
	return fmt.Sprintf("check %s, first read %d days, PDF %s; %s%s", check, s.FirstDays, pdf, aleph, insecure)
}

func envInt(name string, def, min, max int) int {
	value := strings.TrimSpace(os.Getenv(name))
	if value == "" {
		return def
	}
	n, err := strconv.Atoi(value)
	if err != nil || n < min || n > max {
		return def
	}
	return n
}

func sorted(values []string) []string {
	sort.Strings(values)
	return values
}
