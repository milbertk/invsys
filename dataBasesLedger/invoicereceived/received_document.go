package invoicereceived

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
)

// Hacienda answer of a received document (tbl_inv_received_document.hacienda_status).
const (
	HaciendaNone     = "NONE"
	HaciendaAccepted = "ACCEPTED"
	HaciendaRejected = "REJECTED"
)

// Answer of the company (tbl_inv_received_document.status).
const (
	StatusPending  = "PENDING"
	StatusAccepted = "ACCEPTED"
	StatusPartial  = "PARTIAL"
	StatusRejected = "REJECTED"
)

// ReceivedDocumentS represents one row of public.tbl_inv_received_document.
type ReceivedDocumentS struct {
	ReceivedID        int64      `json:"receivedId"`
	CompanyID         string     `json:"-"`
	DocumentKey       string     `json:"key"`
	DocumentType      *string    `json:"documentType"`
	Consecutive       *string    `json:"consecutive"`
	IssueDate         *time.Time `json:"issueDate"`
	IssuerIDType      *string    `json:"issuerIdentificationType"`
	IssuerID          *string    `json:"issuerIdentification"`
	IssuerName        *string    `json:"issuerName"`
	IssuerEmail       *string    `json:"issuerEmail"`
	ReceiverIDType    *string    `json:"receiverIdentificationType"`
	ReceiverID        *string    `json:"receiverIdentification"`
	ReceiverName      *string    `json:"receiverName"`
	ReceiverMatches   *bool      `json:"receiverMatches"`
	Currency          *string    `json:"currency"`
	ExchangeRate      *float64   `json:"exchangeRate"`
	TotalTax          *float64   `json:"totalTax"`
	Total             *float64   `json:"total"`
	HaciendaStatus    string     `json:"haciendaStatus"`
	HaciendaDetail    *string    `json:"haciendaDetail"`
	HasDocumentXML    bool       `json:"hasDocumentXml"`
	FirstEmailID      *int64     `json:"-"`
	Subject           *string    `json:"subject"`
	FromAddress       *string    `json:"from"`
	Status            string     `json:"status"`
	AnswerMessageType *string    `json:"answerMessageType"`
	AnswerReason      *string    `json:"answerReason"`
	AnswerTaxCredit   *string    `json:"answerTaxCreditCondition"`
	AnsweredByUserID  *string    `json:"-"`
	AnsweredAt        *time.Time `json:"answeredAt"`
	AnswerSent        bool       `json:"answerSent"`
	// Accepted amounts of the answer (invsys #19, sql/11), in the currency of
	// the document: 05 = the full document, 06 = typed by the user, 07 = nil.
	AcceptedAmount *float64 `json:"acceptedAmount"` // without tax
	AcceptedTax    *float64 `json:"acceptedTax"`
	AcceptedTotal  *float64 `json:"acceptedTotal"` // amount + tax
	// The answer sent to Hacienda (invsys #39, sql/24): the VAT credit of the
	// answer and the signed MensajeReceptor with its consecutive and status.
	CreditPercent        *float64   `json:"creditPercent"` // conditions 02 and 05
	CreditTax            *float64   `json:"creditTax"`     // MontoTotalImpuestoAcreditar
	Expense              *float64   `json:"expense"`       // MontoTotalDeGastoAplicable
	AnswerActivityCode   *string    `json:"answerActivityCode"`
	AnswerConsecutive    *string    `json:"answerConsecutive"`
	AnswerIssuedAt       *time.Time `json:"answerIssuedAt"`
	AnswerEnvironment    *string    `json:"answerEnvironment"`
	AnswerHaciendaStatus string     `json:"answerHaciendaStatus"` // NOT_SENT | SENT | PROCESSING | ACCEPTED | REJECTED | ERROR
	AnswerHaciendaDetail *string    `json:"answerHaciendaDetail"`
	AnswerSendAttempts   int        `json:"answerSendAttempts"`
	AnswerNextAttemptAt  *time.Time `json:"answerNextAttemptAt"`
	AnswerLastError      *string    `json:"answerLastError"`
	AnswerSentAt         *time.Time `json:"answerSentAt"`
	CreatedAt            time.Time  `json:"receivedAt"`
	UpdatedAt            time.Time  `json:"updatedAt"`
}

const documentColumns = `
	received_id, company_id, document_key, document_type, consecutive, issue_date,
	issuer_id_type, issuer_id, issuer_name, issuer_email,
	receiver_id_type, receiver_id, receiver_name, receiver_matches,
	currency, exchange_rate, total_tax, total, hacienda_status, hacienda_detail, has_document_xml,
	first_email_id, subject, from_address, status, answer_message_type, answer_reason, answer_tax_credit,
	answered_by_user_id, answered_at, answer_sent,
	answer_accepted_amount, answer_accepted_tax, answer_accepted_total,
	answer_credit_percent, answer_credit_tax, answer_expense, answer_activity_code, answer_consecutive,
	answer_issued_at, answer_environment, answer_hacienda_status, answer_hacienda_detail, answer_send_attempts,
	answer_next_attempt_at, answer_last_error, answer_sent_at, created_at, updated_at`

func scanDocument(row rowScanner, d *ReceivedDocumentS) error {
	return row.Scan(
		&d.ReceivedID, &d.CompanyID, &d.DocumentKey, &d.DocumentType, &d.Consecutive, &d.IssueDate,
		&d.IssuerIDType, &d.IssuerID, &d.IssuerName, &d.IssuerEmail,
		&d.ReceiverIDType, &d.ReceiverID, &d.ReceiverName, &d.ReceiverMatches,
		&d.Currency, &d.ExchangeRate, &d.TotalTax, &d.Total, &d.HaciendaStatus, &d.HaciendaDetail, &d.HasDocumentXML,
		&d.FirstEmailID, &d.Subject, &d.FromAddress, &d.Status, &d.AnswerMessageType, &d.AnswerReason, &d.AnswerTaxCredit,
		&d.AnsweredByUserID, &d.AnsweredAt, &d.AnswerSent,
		&d.AcceptedAmount, &d.AcceptedTax, &d.AcceptedTotal,
		&d.CreditPercent, &d.CreditTax, &d.Expense, &d.AnswerActivityCode, &d.AnswerConsecutive,
		&d.AnswerIssuedAt, &d.AnswerEnvironment, &d.AnswerHaciendaStatus, &d.AnswerHaciendaDetail, &d.AnswerSendAttempts,
		&d.AnswerNextAttemptAt, &d.AnswerLastError, &d.AnswerSentAt, &d.CreatedAt, &d.UpdatedAt,
	)
}

// SelectDocumentByKey returns the document of the company with that key
// (locked when exec is a transaction), or (nil, nil).
func SelectDocumentByKey(exec dbmanager.Executor, companyID, key string, forUpdate bool) (*ReceivedDocumentS, error) {
	lock := ""
	if forUpdate {
		lock = " FOR UPDATE"
	}
	d := &ReceivedDocumentS{}
	err := scanDocument(exec.QueryRow(`
		SELECT `+documentColumns+`
		FROM public.tbl_inv_received_document
		WHERE company_id = $1 AND document_key = $2`+lock,
		strings.TrimSpace(companyID), strings.TrimSpace(key)), d)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to select received document: %w", err)
	}
	return d, nil
}

// Insert adds the document. inserted = false when the same key arrived at
// the same moment (the existing row is read instead).
func (d *ReceivedDocumentS) Insert(exec dbmanager.Executor) (inserted bool, err error) {
	d.trim()
	err = scanDocument(exec.QueryRow(`
		INSERT INTO public.tbl_inv_received_document (
			company_id, document_key, document_type, consecutive, issue_date,
			issuer_id_type, issuer_id, issuer_name, issuer_email,
			receiver_id_type, receiver_id, receiver_name, receiver_matches,
			currency, exchange_rate, total_tax, total, hacienda_status, hacienda_detail, has_document_xml,
			first_email_id, subject, from_address
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22, $23)
		ON CONFLICT (company_id, document_key) DO NOTHING
		RETURNING `+documentColumns,
		d.CompanyID, d.DocumentKey, d.DocumentType, d.Consecutive, d.IssueDate,
		d.IssuerIDType, d.IssuerID, d.IssuerName, d.IssuerEmail,
		d.ReceiverIDType, d.ReceiverID, d.ReceiverName, d.ReceiverMatches,
		d.Currency, d.ExchangeRate, d.TotalTax, d.Total, d.HaciendaStatus, d.HaciendaDetail, d.HasDocumentXML,
		d.FirstEmailID, d.Subject, d.FromAddress,
	), d)
	if errors.Is(err, sql.ErrNoRows) {
		existing, selectErr := SelectDocumentByKey(exec, d.CompanyID, d.DocumentKey, true)
		if selectErr != nil {
			return false, selectErr
		}
		if existing == nil {
			return false, fmt.Errorf("failed to insert received document: conflict without row")
		}
		*d = *existing
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("failed to insert received document: %w", err)
	}
	return true, nil
}

// UpdateFromDocumentXML saves the data of the supplier XML in a document
// that so far only had the Hacienda answer.
func (d *ReceivedDocumentS) UpdateFromDocumentXML(exec dbmanager.Executor) error {
	d.trim()
	_, err := exec.Exec(`
		UPDATE public.tbl_inv_received_document SET
			document_type = $2, consecutive = $3, issue_date = $4,
			issuer_id_type = $5, issuer_id = $6, issuer_name = $7, issuer_email = $8,
			receiver_id_type = $9, receiver_id = $10, receiver_name = $11, receiver_matches = $12,
			currency = $13, exchange_rate = $14, total_tax = $15, total = $16,
			has_document_xml = TRUE, updated_at = now()
		WHERE received_id = $1
	`, d.ReceivedID, d.DocumentType, d.Consecutive, d.IssueDate,
		d.IssuerIDType, d.IssuerID, d.IssuerName, d.IssuerEmail,
		d.ReceiverIDType, d.ReceiverID, d.ReceiverName, d.ReceiverMatches,
		d.Currency, d.ExchangeRate, d.TotalTax, d.Total)
	if err != nil {
		return fmt.Errorf("failed to update received document: %w", err)
	}
	d.HasDocumentXML = true
	return nil
}

// UpdateHaciendaStatus saves the answer of Hacienda (its XML arrived).
func UpdateHaciendaStatus(exec dbmanager.Executor, receivedID int64, status string, detail *string) error {
	_, err := exec.Exec(`
		UPDATE public.tbl_inv_received_document
		SET hacienda_status = $2, hacienda_detail = $3, updated_at = now()
		WHERE received_id = $1
	`, receivedID, status, cutPtr(detail, 1000))
	if err != nil {
		return fmt.Errorf("failed to update the Hacienda answer: %w", err)
	}
	return nil
}

// DocumentFilter filters and pages the received documents of a company
// (invsys #17). Empty fields do not filter.
type DocumentFilter struct {
	Status   string     // answer of the company: PENDING | ACCEPTED | PARTIAL | REJECTED
	Hacienda string     // answer of Hacienda: NONE | ACCEPTED | REJECTED
	Search   string     // issuer name / ID / e-mail, sender, subject (contains; case and accents ignored)
	IssuerID string     // exact issuer identification (chosen in the autocomplete)
	Number   string     // consecutive or key (contains, digits)
	From     *time.Time // document date >= From (issue date, else received date)
	To       *time.Time // document date <  To
	Limit    int        // page size (1..100)
	Offset   int
}

// documentFilterWhere is the WHERE of SelectDocuments ($1..$8).
var documentFilterWhere = `
	WHERE company_id = $1
	  AND ($2 = '' OR status = $2)
	  AND ($3 = '' OR hacienda_status = $3)
	  AND ($4 = '' OR ` + plain("issuer_name") + ` LIKE '%' || $4 || '%' OR COALESCE(issuer_id, '') LIKE '%' || $4 || '%'
	       OR lower(COALESCE(issuer_email, '')) LIKE '%' || $4 || '%' OR lower(COALESCE(from_address, '')) LIKE '%' || $4 || '%'
	       OR ` + plain("subject") + ` LIKE '%' || $4 || '%')
	  AND ($5 = '' OR issuer_id = $5)
	  AND ($6 = '' OR consecutive LIKE '%' || $6 || '%' OR document_key LIKE '%' || $6 || '%')
	  AND ($7::timestamptz IS NULL OR COALESCE(issue_date, created_at) >= $7::timestamptz)
	  AND ($8::timestamptz IS NULL OR COALESCE(issue_date, created_at) <  $8::timestamptz)`

// SelectDocuments returns one page of the received documents of the company
// (newest first) and the total number of documents of the filter.
func SelectDocuments(companyID string, filter DocumentFilter) ([]ReceivedDocumentS, int, error) {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, 0, fmt.Errorf("database connection error: %w", err)
	}
	if filter.Limit <= 0 || filter.Limit > 100 {
		filter.Limit = 50
	}
	if filter.Offset < 0 {
		filter.Offset = 0
	}
	args := []any{strings.TrimSpace(companyID), strings.TrimSpace(filter.Status), strings.TrimSpace(filter.Hacienda),
		escapeLike(plainText(filter.Search)), strings.TrimSpace(filter.IssuerID), escapeLike(filter.Number), filter.From, filter.To}

	rows, err := db.Query(`
		SELECT `+documentColumns+`, count(*) OVER() AS total
		FROM public.tbl_inv_received_document`+documentFilterWhere+`
		ORDER BY COALESCE(issue_date, created_at) DESC, received_id DESC
		LIMIT $9 OFFSET $10
	`, append(args, filter.Limit, filter.Offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to select received documents: %w", err)
	}
	defer rows.Close()

	list := []ReceivedDocumentS{}
	total := 0
	for rows.Next() {
		var d ReceivedDocumentS
		if err := scanDocument(totalScanner{rows, &total}, &d); err != nil {
			return nil, 0, fmt.Errorf("failed to read received document: %w", err)
		}
		list = append(list, d)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	if len(list) == 0 && filter.Offset > 0 {
		// A page after the last one: the total comes from a count.
		if err := db.QueryRow(`SELECT count(*) FROM public.tbl_inv_received_document`+documentFilterWhere, args...).Scan(&total); err != nil {
			return nil, 0, fmt.Errorf("failed to count received documents: %w", err)
		}
	}
	return list, total, nil
}

// totalScanner scans a document row followed by its window count.
type totalScanner struct {
	row   rowScanner
	total *int
}

func (t totalScanner) Scan(dest ...any) error {
	return t.row.Scan(append(dest, t.total)...)
}

// IssuerS is one supplier of the received documents (autocomplete).
type IssuerS struct {
	IssuerID  string  `json:"issuerIdentification"`
	Name      string  `json:"issuerName"`
	Email     *string `json:"issuerEmail"`
	Documents int     `json:"documents"`
}

// SelectIssuers returns up to limit issuers of the received documents of the
// company whose name, identification or e-mail contains the text (the ones
// with more documents first).
func SelectIssuers(companyID, text string, limit int) ([]IssuerS, error) {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, fmt.Errorf("database connection error: %w", err)
	}
	if limit <= 0 || limit > 20 {
		limit = 10
	}
	rows, err := db.Query(`
		SELECT issuer_id, max(COALESCE(issuer_name, '')), max(issuer_email), count(*)
		FROM public.tbl_inv_received_document
		WHERE company_id = $1 AND issuer_id IS NOT NULL
		  AND ($2 = '' OR `+plain("issuer_name")+` LIKE '%' || $2 || '%' OR issuer_id LIKE '%' || $2 || '%'
		       OR lower(COALESCE(issuer_email, '')) LIKE '%' || $2 || '%')
		GROUP BY issuer_id
		ORDER BY count(*) DESC, max(COALESCE(issuer_name, '')) ASC
		LIMIT $3
	`, strings.TrimSpace(companyID), escapeLike(plainText(text)), limit)
	if err != nil {
		return nil, fmt.Errorf("failed to select issuers: %w", err)
	}
	defer rows.Close()
	list := []IssuerS{}
	for rows.Next() {
		var i IssuerS
		if err := rows.Scan(&i.IssuerID, &i.Name, &i.Email, &i.Documents); err != nil {
			return nil, fmt.Errorf("failed to read issuer: %w", err)
		}
		list = append(list, i)
	}
	return list, rows.Err()
}

// Searches ignore upper / lower case and the Spanish accents (no database
// extension needed): the column goes through plain() in SQL and the typed
// text through plainText() in Go.
const accented, unaccented = "áéíóúüñàèìòùÁÉÍÓÚÜÑÀÈÌÒÙ", "aeiouunaeiouaeiouunaeiou"

// plain returns the SQL of a text column in lower case without accents.
func plain(column string) string {
	return "translate(lower(COALESCE(" + column + ", '')), '" + accented + "', '" + unaccented + "')"
}

var accentReplacer = func() *strings.Replacer {
	from, to := []rune(accented), []rune(unaccented)
	pairs := make([]string, 0, len(from)*2)
	for i := range from {
		pairs = append(pairs, string(from[i]), string(to[i]))
	}
	return strings.NewReplacer(pairs...)
}()

// plainText returns the typed text in lower case without accents.
func plainText(value string) string {
	return accentReplacer.Replace(strings.ToLower(strings.TrimSpace(value)))
}

// escapeLike trims a text and escapes the LIKE wildcards (% and _), so the
// text is searched as typed.
func escapeLike(value string) string {
	value = strings.TrimSpace(value)
	value = strings.ReplaceAll(value, `\`, `\\`)
	value = strings.ReplaceAll(value, "%", `\%`)
	return strings.ReplaceAll(value, "_", `\_`)
}

// SelectDocument returns one received document of the company, or (nil, nil).
func SelectDocument(companyID string, receivedID int64) (*ReceivedDocumentS, error) {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, fmt.Errorf("database connection error: %w", err)
	}
	d := &ReceivedDocumentS{}
	err = scanDocument(db.QueryRow(`
		SELECT `+documentColumns+`
		FROM public.tbl_inv_received_document
		WHERE company_id = $1 AND received_id = $2
	`, strings.TrimSpace(companyID), receivedID), d)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to select received document: %w", err)
	}
	return d, nil
}

// SaveAnswer saves the answer of the company (not sent to Hacienda yet).
// invsys #39: with the VAT credit of the answer (creditPercent for the
// conditions 02 and 05, creditTax and expense: decimal texts, nil for 07).
// Accepted amounts (invsys #19): 05 takes the full amounts of the document,
// 06 the sums of the accepted items (invsys #20; total = amount + tax,
// added by PostgreSQL), 07 none. acceptedAmount / acceptedTax are decimal
// texts ("12345.67000"). exec is a transaction (the items are saved with it).
// An answer sent to Hacienda can only be saved again when Hacienda rejected
// it (or it ended in ERROR): the sending columns start again.
func SaveAnswer(exec dbmanager.Executor, companyID string, receivedID int64, status, messageType string, reason *string, taxCredit, userID string, acceptedAmount, acceptedTax, creditPercent, creditTax, expense *string) (*ReceivedDocumentS, error) {
	d := &ReceivedDocumentS{}
	err := scanDocument(exec.QueryRow(`
		UPDATE public.tbl_inv_received_document SET
			status = $3, answer_message_type = $4::varchar, answer_reason = $5, answer_tax_credit = NULLIF($6, ''),
			answered_by_user_id = $7, answered_at = now(), answer_sent = FALSE, updated_at = now(),
			answer_accepted_amount = CASE
				WHEN $4::varchar = '05' AND `+fullAmountsKnown+` THEN total - COALESCE(total_tax, 0)
				WHEN $4::varchar = '06' THEN $8::numeric(18,5) END,
			answer_accepted_tax = CASE
				WHEN $4::varchar = '05' AND `+fullAmountsKnown+` THEN COALESCE(total_tax, 0)
				WHEN $4::varchar = '06' THEN $9::numeric(18,5) END,
			answer_accepted_total = CASE
				WHEN $4::varchar = '05' AND `+fullAmountsKnown+` THEN total
				WHEN $4::varchar = '06' THEN $8::numeric(18,5) + $9::numeric(18,5) END,
			answer_credit_percent = $10::numeric(9,5),
			answer_credit_tax = $11::numeric(18,5),
			answer_expense = $12::numeric(18,5),
			answer_consecutive = NULL, answer_issued_at = NULL, answer_environment = NULL,
			answer_activity_code = NULL, answer_hacienda_status = 'NOT_SENT', answer_hacienda_detail = NULL,
			answer_send_attempts = 0, answer_next_attempt_at = NULL, answer_last_error = NULL, answer_sent_at = NULL
		WHERE company_id = $1 AND received_id = $2
		  AND (NOT answer_sent OR answer_hacienda_status IN ('REJECTED', 'ERROR'))
		RETURNING `+documentColumns,
		strings.TrimSpace(companyID), receivedID, status, messageType, cutPtr(reason, 160), taxCredit, userID,
		acceptedAmount, acceptedTax, creditPercent, creditTax, expense), d)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to save the answer: %w", err)
	}
	return d, nil
}

// fullAmountsKnown: the document has a total that can be split into amount + tax.
const fullAmountsKnown = `total IS NOT NULL AND COALESCE(total_tax, 0) >= 0 AND total >= COALESCE(total_tax, 0)`

func (d *ReceivedDocumentS) trim() {
	d.Consecutive = cutPtr(d.Consecutive, 20)
	d.IssuerIDType = cutPtr(d.IssuerIDType, 2)
	d.IssuerID = cutPtr(d.IssuerID, 20)
	d.IssuerName = cutPtr(d.IssuerName, 200)
	d.IssuerEmail = cutPtr(d.IssuerEmail, 200)
	d.ReceiverIDType = cutPtr(d.ReceiverIDType, 2)
	d.ReceiverID = cutPtr(d.ReceiverID, 20)
	d.ReceiverName = cutPtr(d.ReceiverName, 200)
	d.Currency = cutPtr(d.Currency, 3)
	d.HaciendaDetail = cutPtr(d.HaciendaDetail, 1000)
	d.Subject = cutPtr(d.Subject, 500)
	d.FromAddress = cutPtr(d.FromAddress, 320)
}
