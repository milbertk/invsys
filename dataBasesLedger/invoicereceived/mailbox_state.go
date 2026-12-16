package invoicereceived

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
)

// MailboxStateS represents one row of public.tbl_inv_mailbox_state: what was
// already read in a mailbox and the result of its last check.
type MailboxStateS struct {
	MailboxKey       string
	UIDValidity      *int64
	LastUID          int64
	LastCheckAt      *time.Time
	LastCheckOK      *bool
	LastCheckMessage *string
	LastCheckNew     int
	UpdatedAt        time.Time
}

// SelectMailboxState returns the state of the mailbox, or (nil, nil) when it
// was never read.
func SelectMailboxState(mailboxKey string) (*MailboxStateS, error) {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, fmt.Errorf("database connection error: %w", err)
	}
	s := &MailboxStateS{}
	err = db.QueryRow(`
		SELECT mailbox_key, uid_validity, last_uid, last_check_at, last_check_ok, last_check_message,
		       last_check_new, updated_at
		FROM public.tbl_inv_mailbox_state
		WHERE mailbox_key = $1
	`, strings.TrimSpace(mailboxKey)).Scan(
		&s.MailboxKey, &s.UIDValidity, &s.LastUID, &s.LastCheckAt, &s.LastCheckOK, &s.LastCheckMessage,
		&s.LastCheckNew, &s.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to select mailbox state: %w", err)
	}
	return s, nil
}

// SaveIMAPPosition remembers the UIDVALIDITY and the highest UID read.
func SaveIMAPPosition(mailboxKey string, uidValidity uint32, lastUID uint32) error {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return fmt.Errorf("database connection error: %w", err)
	}
	_, err = db.Exec(`
		INSERT INTO public.tbl_inv_mailbox_state (mailbox_key, uid_validity, last_uid)
		VALUES ($1, $2, $3)
		ON CONFLICT (mailbox_key) DO UPDATE SET
			uid_validity = EXCLUDED.uid_validity,
			last_uid     = EXCLUDED.last_uid,
			updated_at   = now()
	`, mailboxKey, int64(uidValidity), int64(lastUID))
	if err != nil {
		return fmt.Errorf("failed to save mailbox position: %w", err)
	}
	return nil
}

// SaveCheckResult saves the result of a check of the mailbox.
func SaveCheckResult(mailboxKey string, ok bool, message string, newDocuments int) error {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return fmt.Errorf("database connection error: %w", err)
	}
	message = cut(message, 500)
	_, err = db.Exec(`
		INSERT INTO public.tbl_inv_mailbox_state (mailbox_key, last_check_at, last_check_ok, last_check_message, last_check_new)
		VALUES ($1, now(), $2, $3, $4)
		ON CONFLICT (mailbox_key) DO UPDATE SET
			last_check_at      = now(),
			last_check_ok      = EXCLUDED.last_check_ok,
			last_check_message = EXCLUDED.last_check_message,
			last_check_new     = EXCLUDED.last_check_new,
			updated_at         = now()
	`, mailboxKey, ok, message, newDocuments)
	if err != nil {
		return fmt.Errorf("failed to save mailbox check: %w", err)
	}
	return nil
}

// cut trims a text to max runes.
func cut(value string, max int) string {
	value = strings.TrimSpace(value)
	runes := []rune(value)
	if len(runes) > max {
		return string(runes[:max])
	}
	return value
}
