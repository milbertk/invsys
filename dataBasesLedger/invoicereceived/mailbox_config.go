package invoicereceived

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
)

// Received documents (invsys #15, 2026-11-30): the mailbox of each company,
// what was read, the documents received and their files
// (sql/10_migration_received_documents.sql).

// Mailbox modes (tbl_inv_mailbox_config.mode).
const (
	ModeOff    = "OFF"
	ModeOwn    = "OWN"
	ModeAlephK = "ALEPHK"
)

// MailboxConfigS represents one row of public.tbl_inv_mailbox_config.
type MailboxConfigS struct {
	CompanyID       string
	Mode            string
	Protocol        string
	Host            *string
	Port            *int
	Security        string
	Username        *string
	PasswordEnc     *string // encrypted, never sent to the browser
	Folder          string
	UpdatedByUserID *string
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

const mailboxColumns = `
	company_id, mode, protocol, host, port, security, username, password_enc, folder,
	updated_by_user_id, created_at, updated_at`

type rowScanner interface {
	Scan(dest ...any) error
}

func scanMailbox(row rowScanner, m *MailboxConfigS) error {
	return row.Scan(
		&m.CompanyID, &m.Mode, &m.Protocol, &m.Host, &m.Port, &m.Security, &m.Username, &m.PasswordEnc, &m.Folder,
		&m.UpdatedByUserID, &m.CreatedAt, &m.UpdatedAt,
	)
}

// SelectMailboxConfig returns the mailbox of the company, or (nil, nil) when
// it was never configured (= OFF).
func SelectMailboxConfig(companyID string) (*MailboxConfigS, error) {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, fmt.Errorf("database connection error: %w", err)
	}
	m := &MailboxConfigS{}
	err = scanMailbox(db.QueryRow(`
		SELECT `+mailboxColumns+`
		FROM public.tbl_inv_mailbox_config
		WHERE company_id = $1
	`, strings.TrimSpace(companyID)), m)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to select mailbox config: %w", err)
	}
	return m, nil
}

// Upsert saves the mailbox of the company (insert or replace).
func (m *MailboxConfigS) Upsert() error {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return fmt.Errorf("database connection error: %w", err)
	}
	err = scanMailbox(db.QueryRow(`
		INSERT INTO public.tbl_inv_mailbox_config (
			company_id, mode, protocol, host, port, security, username, password_enc, folder, updated_by_user_id
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		ON CONFLICT (company_id) DO UPDATE SET
			mode               = EXCLUDED.mode,
			protocol           = EXCLUDED.protocol,
			host               = EXCLUDED.host,
			port               = EXCLUDED.port,
			security           = EXCLUDED.security,
			username           = EXCLUDED.username,
			password_enc       = EXCLUDED.password_enc,
			folder             = EXCLUDED.folder,
			updated_by_user_id = EXCLUDED.updated_by_user_id,
			updated_at         = now()
		RETURNING `+mailboxColumns,
		m.CompanyID, m.Mode, m.Protocol, m.Host, m.Port, m.Security, m.Username, m.PasswordEnc, m.Folder, m.UpdatedByUserID,
	), m)
	if err != nil {
		return fmt.Errorf("failed to save mailbox config: %w", err)
	}
	return nil
}

// SelectOwnMailboxes returns the companies that read their own mailbox, only
// active companies with electronic invoice (the automatic check).
func SelectOwnMailboxes() ([]MailboxConfigS, error) {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, fmt.Errorf("database connection error: %w", err)
	}
	rows, err := db.Query(`
		SELECT ` + prefixed("m", mailboxColumns) + `
		FROM public.tbl_inv_mailbox_config m
		JOIN public.tbl_inv_company c ON c.company_id = m.company_id
		WHERE m.mode = 'OWN' AND c.active AND c.hacienda_enabled
		ORDER BY m.company_id
	`)
	if err != nil {
		return nil, fmt.Errorf("failed to select mailboxes: %w", err)
	}
	defer rows.Close()

	list := []MailboxConfigS{}
	for rows.Next() {
		var m MailboxConfigS
		if err := scanMailbox(rows, &m); err != nil {
			return nil, fmt.Errorf("failed to read mailbox: %w", err)
		}
		list = append(list, m)
	}
	return list, rows.Err()
}

// CountAlephKCompanies tells how many active companies use the shared
// AlephK mailbox (no company = the shared mailbox is not read).
func CountAlephKCompanies() (int, error) {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return 0, fmt.Errorf("database connection error: %w", err)
	}
	var count int
	err = db.QueryRow(`
		SELECT count(*)
		FROM public.tbl_inv_mailbox_config m
		JOIN public.tbl_inv_company c ON c.company_id = m.company_id
		WHERE m.mode = 'ALEPHK' AND c.active AND c.hacienda_enabled
	`).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("failed to count companies of the AlephK mailbox: %w", err)
	}
	return count, nil
}

// SelectAlephKCompaniesByID returns the active companies with electronic
// invoice that use the shared AlephK mailbox and whose Hacienda
// identification is the given one (digits only).
func SelectAlephKCompaniesByID(identification string) ([]string, error) {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, fmt.Errorf("database connection error: %w", err)
	}
	rows, err := db.Query(`
		SELECT m.company_id
		FROM public.tbl_inv_mailbox_config m
		JOIN public.tbl_inv_company c ON c.company_id = m.company_id
		JOIN public.tbl_inv_hacienda_config h ON h.company_id = m.company_id
		WHERE m.mode = 'ALEPHK' AND c.active AND c.hacienda_enabled
		  AND ltrim(h.identification_number, '0') = ltrim($1, '0')
		ORDER BY m.company_id
	`, strings.TrimSpace(identification))
	if err != nil {
		return nil, fmt.Errorf("failed to find the company of the receiver: %w", err)
	}
	defer rows.Close()

	ids := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("failed to read company: %w", err)
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// SelectCompanyIdentification returns the Hacienda identification number of
// the company ("" when it has no Hacienda configuration).
func SelectCompanyIdentification(companyID string) (string, error) {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return "", fmt.Errorf("database connection error: %w", err)
	}
	var id string
	err = db.QueryRow(`
		SELECT identification_number FROM public.tbl_inv_hacienda_config WHERE company_id = $1
	`, strings.TrimSpace(companyID)).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("failed to read the company identification: %w", err)
	}
	return strings.TrimSpace(id), nil
}

// prefixed adds "alias." to every column of a column list.
func prefixed(alias, columns string) string {
	parts := strings.Split(columns, ",")
	for i, part := range parts {
		parts[i] = alias + "." + strings.TrimSpace(part)
	}
	return strings.Join(parts, ", ")
}
