package invoicereceived

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
)

// Results of an e-mail (tbl_inv_received_email.status).
const (
	EmailProcessed = "PROCESSED" // at least one document saved
	EmailNoFiles   = "NO_FILES"  // no Hacienda XML in it
	EmailSkipped   = "SKIPPED"   // older than the first check window or too big
	EmailUnmatched = "UNMATCHED" // shared mailbox: no company with that receiver
	EmailError     = "ERROR"     // could not be read
)

// ReceivedEmailS represents one row of public.tbl_inv_received_email.
type ReceivedEmailS struct {
	EmailID        int64
	MailboxKey     string
	MessageUID     string
	CompanyID      *string
	MessageID      *string
	FromAddress    *string
	Subject        *string
	EmailDate      *time.Time
	Status         string
	Note           *string
	DocumentsAdded int
	CreatedAt      time.Time
}

// Insert saves the e-mail. inserted = false when this e-mail of this mailbox
// was already saved (read by another check at the same time).
func (e *ReceivedEmailS) Insert(exec dbmanager.Executor) (inserted bool, err error) {
	e.Subject = cutPtr(e.Subject, 500)
	e.FromAddress = cutPtr(e.FromAddress, 320)
	e.MessageID = cutPtr(e.MessageID, 500)
	e.Note = cutPtr(e.Note, 500)
	err = exec.QueryRow(`
		INSERT INTO public.tbl_inv_received_email (
			mailbox_key, message_uid, company_id, message_id, from_address, subject, email_date,
			status, note, documents_added
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		ON CONFLICT (mailbox_key, message_uid) DO NOTHING
		RETURNING email_id, created_at
	`, e.MailboxKey, cut(e.MessageUID, 200), e.CompanyID, e.MessageID, e.FromAddress, e.Subject, e.EmailDate,
		e.Status, e.Note, e.DocumentsAdded,
	).Scan(&e.EmailID, &e.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("failed to save received e-mail: %w", err)
	}
	return true, nil
}

// UpdateResult saves the final result of the e-mail.
func UpdateEmailResult(exec dbmanager.Executor, emailID int64, status string, note *string, documentsAdded int, companyID *string) error {
	_, err := exec.Exec(`
		UPDATE public.tbl_inv_received_email
		SET status = $2, note = $3, documents_added = $4, company_id = COALESCE($5, company_id)
		WHERE email_id = $1
	`, emailID, status, cutPtr(note, 500), documentsAdded, companyID)
	if err != nil {
		return fmt.Errorf("failed to update received e-mail: %w", err)
	}
	return nil
}

// SelectKnownUIDs returns which message UIDs of the mailbox were already read.
func SelectKnownUIDs(mailboxKey string, uids []string) (map[string]bool, error) {
	known := map[string]bool{}
	if len(uids) == 0 {
		return known, nil
	}
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, fmt.Errorf("database connection error: %w", err)
	}
	rows, err := db.Query(`
		SELECT message_uid FROM public.tbl_inv_received_email
		WHERE mailbox_key = $1 AND message_uid = ANY(string_to_array($2, E'\n'))
	`, mailboxKey, strings.Join(uids, "\n"))
	if err != nil {
		return nil, fmt.Errorf("failed to select read e-mails: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var uid string
		if err := rows.Scan(&uid); err != nil {
			return nil, fmt.Errorf("failed to read e-mail uid: %w", err)
		}
		known[uid] = true
	}
	return known, rows.Err()
}

func cutPtr(value *string, max int) *string {
	if value == nil {
		return nil
	}
	v := cut(*value, max)
	if v == "" {
		return nil
	}
	return &v
}
