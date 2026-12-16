package invoiceissued

import (
	"fmt"
	"strings"
	"time"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
)

// Sending of the electronic documents to Hacienda and the e-mails to the
// customer (invsys #24, 2026-12-03). The columns are in sql/15.

// DueS is a document whose next automatic step is due.
type DueS struct {
	CompanyID      string
	IssuedID       int64
	HaciendaStatus string
}

// SelectDue returns up to limit documents whose next step (send, ask the
// answer or e-mail) is due, the oldest first.
func SelectDue(limit int) ([]DueS, error) {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(`
		SELECT company_id, issued_id, hacienda_status
		FROM public.tbl_inv_issued_document
		WHERE next_attempt_at IS NOT NULL AND next_attempt_at <= now() AND electronic
		ORDER BY next_attempt_at, issued_id
		LIMIT $1
	`, limit)
	if err != nil {
		return nil, fmt.Errorf("failed to select the documents to send: %w", err)
	}
	defer rows.Close()
	list := []DueS{}
	for rows.Next() {
		var d DueS
		if err := rows.Scan(&d.CompanyID, &d.IssuedID, &d.HaciendaStatus); err != nil {
			return nil, fmt.Errorf("failed to read a document to send: %w", err)
		}
		list = append(list, d)
	}
	return list, rows.Err()
}

// SelectQueueCandidates returns due documents for the sending queue (invsys
// #37), taking turns between companies: the first due document of every
// company, then the second one, ... and at most perCompany of each. It does
// not take them: the queue calls Claim for each one (a document another
// invsys took in between is skipped).
func SelectQueueCandidates(perCompany, limit int) ([]DueS, error) {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, err
	}
	if perCompany < 1 {
		perCompany = 1
	}
	rows, err := db.Query(`
		SELECT company_id, issued_id, hacienda_status
		FROM (
			SELECT company_id, issued_id, hacienda_status, next_attempt_at,
			       row_number() OVER (PARTITION BY company_id ORDER BY next_attempt_at, issued_id) AS turn
			FROM public.tbl_inv_issued_document
			WHERE electronic AND next_attempt_at IS NOT NULL AND next_attempt_at <= now()
		) due
		WHERE turn <= $1
		ORDER BY turn, next_attempt_at, issued_id
		LIMIT $2
	`, perCompany, limit)
	if err != nil {
		return nil, fmt.Errorf("failed to select the sending queue: %w", err)
	}
	defer rows.Close()
	list := []DueS{}
	for rows.Next() {
		var d DueS
		if err := rows.Scan(&d.CompanyID, &d.IssuedID, &d.HaciendaStatus); err != nil {
			return nil, fmt.Errorf("failed to read the sending queue: %w", err)
		}
		list = append(list, d)
	}
	return list, rows.Err()
}

// QueueSize returns how many electronic documents wait for a step now and
// later (for the startup log and the health of the queue).
func QueueSize() (dueNow int, later int, err error) {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return 0, 0, err
	}
	err = db.QueryRow(`
		SELECT count(*) FILTER (WHERE next_attempt_at <= now()),
		       count(*) FILTER (WHERE next_attempt_at > now())
		FROM public.tbl_inv_issued_document
		WHERE electronic AND next_attempt_at IS NOT NULL
	`).Scan(&dueNow, &later)
	if err != nil {
		return 0, 0, fmt.Errorf("failed to count the sending queue: %w", err)
	}
	return dueNow, later, nil
}

// Claim takes the next step of a document for a while (lease: if invsys
// stops in the middle, the job tries again when the lease ends). Without
// force (background job) only a due step is taken, so a second invsys never
// repeats it; force = "Send now" / "Check now". Inside one invsys a lock in
// memory already keeps the job and the buttons apart. false = nothing due.
func Claim(exec dbmanager.Executor, companyID string, issuedID int64, force bool, lease time.Duration) (bool, error) {
	result, err := exec.Exec(`
		UPDATE public.tbl_inv_issued_document
		SET next_attempt_at = now() + make_interval(secs => $3)
		WHERE company_id = $1 AND issued_id = $2 AND electronic
		  AND ($4 OR (next_attempt_at IS NOT NULL AND next_attempt_at <= now()))
	`, strings.TrimSpace(companyID), issuedID, lease.Seconds(), force)
	if err != nil {
		return false, fmt.Errorf("failed to take the document: %w", err)
	}
	n, _ := result.RowsAffected()
	return n == 1, nil
}

// Release gives back a document the queue took but could not work on now
// (invsys #37): the next try is at `at` instead of the end of the lease.
// Only while it is still taken (a step that finished keeps its own time).
func Release(exec dbmanager.Executor, companyID string, issuedID int64, at time.Time) error {
	_, err := exec.Exec(`
		UPDATE public.tbl_inv_issued_document
		SET next_attempt_at = $3
		WHERE company_id = $1 AND issued_id = $2 AND electronic
		  AND next_attempt_at IS NOT NULL AND next_attempt_at > $3
	`, strings.TrimSpace(companyID), issuedID, at)
	if err != nil {
		return fmt.Errorf("failed to release the document: %w", err)
	}
	return nil
}

// SendingUpdate is the new sending state of a document. Detail,
// NextAttemptAt and LastError are always written (nil = none / nothing
// automatic left / no error); nil SentAt / AnsweredAt keep the saved date.
type SendingUpdate struct {
	Status         string
	Detail         *string // DetalleMensaje of Hacienda, or why it was refused
	SentAt         *time.Time
	AnsweredAt     *time.Time
	AddAttempt     bool
	NextAttemptAt  *time.Time
	LastError      *string
	ExpectedStatus string // the update is done only while the document still has this status
}

// UpdateSending saves the new state. false = the status changed meanwhile
// (nothing saved).
func UpdateSending(exec dbmanager.Executor, companyID string, issuedID int64, u SendingUpdate) (bool, error) {
	attempt := 0
	if u.AddAttempt {
		attempt = 1
	}
	result, err := exec.Exec(`
		UPDATE public.tbl_inv_issued_document
		SET hacienda_status = $3,
		    hacienda_detail = $4,
		    sent_at         = COALESCE($5, sent_at),
		    answered_at     = COALESCE($6, answered_at),
		    send_attempts   = send_attempts + $7,
		    next_attempt_at = $8,
		    last_error      = $9,
		    updated_at      = now()
		WHERE company_id = $1 AND issued_id = $2 AND hacienda_status = $10
	`, strings.TrimSpace(companyID), issuedID, u.Status, cutPtr(u.Detail, 4000), u.SentAt, u.AnsweredAt,
		attempt, u.NextAttemptAt, cutPtr(u.LastError, 500), u.ExpectedStatus)
	if err != nil {
		return false, fmt.Errorf("failed to save the sending state: %w", err)
	}
	n, _ := result.RowsAffected()
	return n == 1, nil
}

// EmailUpdate is the result of one e-mail with the document.
type EmailUpdate struct {
	SentTo        *string    // set when it was sent
	Error         *string    // set when it failed
	NextAttemptAt *time.Time // automatic retry (nil = none)
}

// UpdateEmail saves the result of an e-mail.
func UpdateEmail(exec dbmanager.Executor, companyID string, issuedID int64, u EmailUpdate) error {
	_, err := exec.Exec(`
		UPDATE public.tbl_inv_issued_document
		SET email_attempts  = email_attempts + 1,
		    email_sent_to   = COALESCE($3, email_sent_to),
		    email_sent_at   = CASE WHEN $3::text IS NULL THEN email_sent_at ELSE now() END,
		    email_error     = $4,
		    next_attempt_at = $5,
		    updated_at      = now()
		WHERE company_id = $1 AND issued_id = $2
	`, strings.TrimSpace(companyID), issuedID, cutPtr(u.SentTo, 500), cutPtr(u.Error, 500), u.NextAttemptAt)
	if err != nil {
		return fmt.Errorf("failed to save the e-mail result: %w", err)
	}
	return nil
}

// SetNextAttempt changes only the next automatic step and the last error
// (waiting for another document, configuration problems).
func SetNextAttempt(exec dbmanager.Executor, companyID string, issuedID int64, next *time.Time, lastError *string) error {
	_, err := exec.Exec(`
		UPDATE public.tbl_inv_issued_document
		SET next_attempt_at = $3, last_error = $4, updated_at = now()
		WHERE company_id = $1 AND issued_id = $2
	`, strings.TrimSpace(companyID), issuedID, next, cutPtr(lastError, 500))
	if err != nil {
		return fmt.Errorf("failed to save the next attempt: %w", err)
	}
	return nil
}

// SaveFile saves (or replaces) a file of a document.
func SaveFile(exec dbmanager.Executor, issuedID int64, kind, fileName string, content []byte) error {
	if _, err := exec.Exec(`
		INSERT INTO public.tbl_inv_issued_file (issued_id, kind, file_name, content, size_bytes)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (issued_id, kind) DO UPDATE
		SET file_name = EXCLUDED.file_name, content = EXCLUDED.content, size_bytes = EXCLUDED.size_bytes
	`, issuedID, kind, fileName, content, len(content)); err != nil {
		return fmt.Errorf("failed to save file %s: %w", kind, err)
	}
	return nil
}

// ClearReplacedBy removes the link with a replacement that Hacienda rejected
// (the document can be replaced again). false = it was not that link.
func ClearReplacedBy(exec dbmanager.Executor, companyID string, issuedID, newID int64) (bool, error) {
	result, err := exec.Exec(`
		UPDATE public.tbl_inv_issued_document
		SET replaced_by_id = NULL, updated_at = now()
		WHERE company_id = $1 AND issued_id = $2 AND replaced_by_id = $3
	`, strings.TrimSpace(companyID), issuedID, newID)
	if err != nil {
		return false, fmt.Errorf("failed to remove the replacement link: %w", err)
	}
	n, _ := result.RowsAffected()
	return n == 1, nil
}
