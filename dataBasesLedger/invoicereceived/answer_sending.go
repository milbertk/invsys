package invoicereceived

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
)

// Receiver answers sent to Hacienda (invsys #39, sql/24). The answer of the
// company becomes a signed MensajeReceptor with its own consecutive; the
// background sender of blinvoicereceived sends it and asks for its result.

// Status of the answer at Hacienda (tbl_inv_received_document.answer_hacienda_status).
const (
	AnswerNotSent    = "NOT_SENT"
	AnswerSent       = "SENT"
	AnswerProcessing = "PROCESSING"
	AnswerAccepted   = "ACCEPTED"
	AnswerRejected   = "REJECTED"
	AnswerError      = "ERROR"
)

// Events of a received document (tbl_inv_received_event.event_type).
const (
	EventAnswerSaved     = "ANSWER_SAVED"
	EventAnswerSubmitted = "ANSWER_SUBMITTED" // signed and in the sending queue
	EventAnswerSent      = "ANSWER_SENT"
	EventAnswerAccepted  = "ANSWER_ACCEPTED"
	EventAnswerRejected  = "ANSWER_REJECTED"
	EventAnswerError     = "ANSWER_ERROR"
	EventAnswerRetry     = "ANSWER_RETRY" // Send now / Check now pressed
)

// SubmitAnswer marks a saved answer as final: its consecutive, date,
// environment and activity are kept and the sender sends it at once. Only an
// answer not sent yet (NOT answer_sent) can be submitted; exec is the
// transaction that took the consecutive number.
func SubmitAnswer(exec dbmanager.Executor, companyID string, receivedID int64, consecutive, activityCode, environment string, issuedAt time.Time) (*ReceivedDocumentS, error) {
	d := &ReceivedDocumentS{}
	err := scanDocument(exec.QueryRow(`
		UPDATE public.tbl_inv_received_document SET
			answer_sent = TRUE, answer_consecutive = $3, answer_activity_code = NULLIF($4, ''),
			answer_environment = $5, answer_issued_at = $6, answer_hacienda_status = 'NOT_SENT',
			answer_hacienda_detail = NULL, answer_send_attempts = 0, answer_next_attempt_at = now(),
			answer_last_error = NULL, answer_sent_at = NULL, updated_at = now()
		WHERE company_id = $1 AND received_id = $2 AND NOT answer_sent AND answer_message_type IS NOT NULL
		RETURNING `+documentColumns,
		strings.TrimSpace(companyID), receivedID, consecutive, cut(activityCode, 6), cut(environment, 12), issuedAt), d)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to submit the answer: %w", err)
	}
	return d, nil
}

// SelectDocumentForUpdate returns one received document of the company,
// locked in the transaction, or (nil, nil).
func SelectDocumentForUpdate(exec dbmanager.Executor, companyID string, receivedID int64) (*ReceivedDocumentS, error) {
	d := &ReceivedDocumentS{}
	err := scanDocument(exec.QueryRow(`
		SELECT `+documentColumns+`
		FROM public.tbl_inv_received_document
		WHERE company_id = $1 AND received_id = $2
		FOR UPDATE`, strings.TrimSpace(companyID), receivedID), d)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to select received document: %w", err)
	}
	return d, nil
}

// ClaimAnswer takes the answer for one sending step: it moves
// answer_next_attempt_at forward by the lease, so no other process works on
// it at the same time. force = a button (Send now / Check now) takes it even
// when it is not due yet. taken = false: not due, or another step has it.
func ClaimAnswer(exec dbmanager.Executor, companyID string, receivedID int64, force bool, lease time.Duration) (bool, error) {
	res, err := exec.Exec(`
		UPDATE public.tbl_inv_received_document
		SET answer_next_attempt_at = now() + make_interval(secs => $3)
		WHERE company_id = $1 AND received_id = $2 AND answer_sent
		  AND ($4 OR (answer_next_attempt_at IS NOT NULL AND answer_next_attempt_at <= now()))
	`, strings.TrimSpace(companyID), receivedID, lease.Seconds(), force)
	if err != nil {
		return false, fmt.Errorf("failed to claim the answer: %w", err)
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

// SetAnswerNextAttempt keeps the status and plans the next step (nil = none).
func SetAnswerNextAttempt(exec dbmanager.Executor, companyID string, receivedID int64, next *time.Time, lastError *string) error {
	_, err := exec.Exec(`
		UPDATE public.tbl_inv_received_document
		SET answer_next_attempt_at = $3, answer_last_error = $4, updated_at = now()
		WHERE company_id = $1 AND received_id = $2
	`, strings.TrimSpace(companyID), receivedID, next, cutPtr(lastError, 500))
	if err != nil {
		return fmt.Errorf("failed to plan the next answer step: %w", err)
	}
	return nil
}

// AnswerUpdate is a change of the sending status of an answer.
type AnswerUpdate struct {
	Status     string
	Detail     *string    // DetalleMensaje of Hacienda (nil keeps the current one)
	SentAt     *time.Time // first time Hacienda received it (nil keeps the current one)
	AddAttempt bool
	Next       *time.Time // nil = nothing more to do automatically
	LastError  *string
}

// UpdateAnswerStatus saves the new sending status of an answer.
func UpdateAnswerStatus(exec dbmanager.Executor, companyID string, receivedID int64, u AnswerUpdate) error {
	attempts := 0
	if u.AddAttempt {
		attempts = 1
	}
	_, err := exec.Exec(`
		UPDATE public.tbl_inv_received_document SET
			answer_hacienda_status = $3,
			answer_hacienda_detail = COALESCE($4, answer_hacienda_detail),
			answer_sent_at = COALESCE(answer_sent_at, $5),
			answer_send_attempts = answer_send_attempts + $6,
			answer_next_attempt_at = $7,
			answer_last_error = $8,
			updated_at = now()
		WHERE company_id = $1 AND received_id = $2
	`, strings.TrimSpace(companyID), receivedID, u.Status, cutPtr(u.Detail, 1000), u.SentAt, attempts, u.Next, cutPtr(u.LastError, 500))
	if err != nil {
		return fmt.Errorf("failed to save the answer status: %w", err)
	}
	return nil
}

// DueAnswerS is an answer the sender must look at.
type DueAnswerS struct {
	CompanyID  string
	ReceivedID int64
}

// SelectDueAnswers returns the answers whose next step is due, oldest first.
func SelectDueAnswers(limit int) ([]DueAnswerS, error) {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, fmt.Errorf("database connection error: %w", err)
	}
	if limit <= 0 {
		limit = 20
	}
	rows, err := db.Query(`
		SELECT company_id, received_id
		FROM public.tbl_inv_received_document
		WHERE answer_next_attempt_at IS NOT NULL AND answer_next_attempt_at <= now() AND answer_sent
		ORDER BY answer_next_attempt_at, received_id
		LIMIT $1`, limit)
	if err != nil {
		return nil, fmt.Errorf("failed to select due answers: %w", err)
	}
	defer rows.Close()
	list := []DueAnswerS{}
	for rows.Next() {
		var d DueAnswerS
		if err := rows.Scan(&d.CompanyID, &d.ReceivedID); err != nil {
			return nil, fmt.Errorf("failed to read due answer: %w", err)
		}
		list = append(list, d)
	}
	return list, rows.Err()
}

// CountAnswersInQueue returns the answers waiting now and later (log line).
func CountAnswersInQueue() (dueNow, later int, err error) {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return 0, 0, fmt.Errorf("database connection error: %w", err)
	}
	err = db.QueryRow(`
		SELECT count(*) FILTER (WHERE answer_next_attempt_at <= now()),
		       count(*) FILTER (WHERE answer_next_attempt_at > now())
		FROM public.tbl_inv_received_document
		WHERE answer_next_attempt_at IS NOT NULL AND answer_sent`).Scan(&dueNow, &later)
	if err != nil {
		return 0, 0, fmt.Errorf("failed to count the answers in the queue: %w", err)
	}
	return dueNow, later, nil
}

// SaveAnswerFile keeps a file of the answer: the signed MensajeReceptor is
// written once (the same signed XML is sent again on a retry); the answer of
// Hacienda replaces an older one.
func SaveAnswerFile(exec dbmanager.Executor, receivedID int64, kind, fileName string, content []byte) error {
	sum := sha256.Sum256(content)
	conflict := "DO NOTHING"
	if kind == FileAnswerHaciendaXML {
		conflict = `DO UPDATE SET file_name = EXCLUDED.file_name, size_bytes = EXCLUDED.size_bytes,
			sha256 = EXCLUDED.sha256, content = EXCLUDED.content, removed_at = NULL, created_at = now()`
	}
	_, err := exec.Exec(`
		INSERT INTO public.tbl_inv_received_file (received_id, kind, file_name, content_type, size_bytes, sha256, content)
		VALUES ($1, $2, $3, 'application/xml', $4, $5, $6)
		ON CONFLICT (received_id, kind) `+conflict,
		receivedID, kind, cut(fileName, 255), len(content), hex.EncodeToString(sum[:]), content)
	if err != nil {
		return fmt.Errorf("failed to save the answer file: %w", err)
	}
	return nil
}

// DeleteAnswerFiles removes the files of an answer that Hacienda rejected
// (a new answer is signed with a new consecutive).
func DeleteAnswerFiles(exec dbmanager.Executor, receivedID int64) error {
	_, err := exec.Exec(`
		DELETE FROM public.tbl_inv_received_file WHERE received_id = $1 AND kind IN ('ANSWER_XML', 'ANSWER_HACIENDA_XML')
	`, receivedID)
	if err != nil {
		return fmt.Errorf("failed to remove the files of the old answer: %w", err)
	}
	return nil
}

// SelectFileContentByKind returns the content of the file of that kind of a
// received document, or nil.
func SelectFileContentByKind(exec dbmanager.Executor, receivedID int64, kind string) ([]byte, error) {
	var content []byte
	err := exec.QueryRow(`
		SELECT content FROM public.tbl_inv_received_file WHERE received_id = $1 AND kind = $2
	`, receivedID, kind).Scan(&content)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to read the %s file: %w", strings.ToLower(kind), err)
	}
	return content, nil
}

// EventS is one row of public.tbl_inv_received_event.
type EventS struct {
	EventID   int64     `json:"eventId"`
	EventType string    `json:"eventType"`
	Detail    *string   `json:"detail"`
	ByUser    bool      `json:"byUser"` // false = the background sender
	CreatedAt time.Time `json:"createdAt"`
}

// InsertEvent adds a line to the history of a received document.
func InsertEvent(exec dbmanager.Executor, receivedID int64, eventType string, detail *string, userID string) error {
	var user *string
	if u := strings.TrimSpace(userID); u != "" {
		user = &u
	}
	_, err := exec.Exec(`
		INSERT INTO public.tbl_inv_received_event (received_id, event_type, detail, user_id)
		VALUES ($1, $2, $3, $4)
	`, receivedID, cut(eventType, 30), cutPtr(detail, 1000), user)
	if err != nil {
		return fmt.Errorf("failed to save the received document event: %w", err)
	}
	return nil
}

// SelectEvents returns the history of a received document of the company,
// oldest first.
func SelectEvents(companyID string, receivedID int64) ([]EventS, error) {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, fmt.Errorf("database connection error: %w", err)
	}
	rows, err := db.Query(`
		SELECT e.event_id, e.event_type, e.detail, e.user_id IS NOT NULL, e.created_at
		FROM public.tbl_inv_received_event e
		JOIN public.tbl_inv_received_document d ON d.received_id = e.received_id
		WHERE d.company_id = $1 AND e.received_id = $2
		ORDER BY e.event_id`, strings.TrimSpace(companyID), receivedID)
	if err != nil {
		return nil, fmt.Errorf("failed to select the received document events: %w", err)
	}
	defer rows.Close()
	list := []EventS{}
	for rows.Next() {
		var e EventS
		if err := rows.Scan(&e.EventID, &e.EventType, &e.Detail, &e.ByUser, &e.CreatedAt); err != nil {
			return nil, fmt.Errorf("failed to read a received document event: %w", err)
		}
		list = append(list, e)
	}
	return list, rows.Err()
}
