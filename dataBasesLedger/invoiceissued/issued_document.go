package invoiceissued

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
)

// Issued documents of each company (invsys #21, 2026-12-02). Tables in
// sql/13_migration_issued_documents.sql. Amounts are kept as exact decimal
// text (Decimal) between Go and PostgreSQL, never as float.

// Hacienda status of an issued document (tbl_inv_issued_document.hacienda_status).
const (
	HaciendaNotSent    = "NOT_SENT"   // electronic, not sent yet (#21)
	HaciendaSent       = "SENT"       // sent, waiting for the answer (#24)
	HaciendaProcessing = "PROCESSING" // Hacienda is still processing it (#24)
	HaciendaAccepted   = "ACCEPTED"
	HaciendaRejected   = "REJECTED"
	HaciendaError      = "ERROR"
	HaciendaNA         = "NA" // internal document (no Hacienda)
)

// Purpose of a document (tbl_inv_issued_document.purpose).
const (
	PurposeNormal      = "NORMAL"
	PurposeAnnulment   = "ANNULMENT"   // credit note that cancels a whole document
	PurposeReplacement = "REPLACEMENT" // new document that replaces another (material error / rejected)
)

// Event types of the history (tbl_inv_issued_event.event_type).
const (
	EventCreated   = "CREATED"
	EventCancelled = "CANCELLED" // this document was cancelled by a credit note (a credit note: by a debit note)
	EventReplaced  = "REPLACED"  // this document was replaced by another one
	EventNoteAdded = "NOTE_ADDED"
	// EventReactivated: the cancellation of this document was itself
	// cancelled (a debit note cancelled the credit note), so the document is
	// active again (invsys #23).
	EventReactivated = "REACTIVATED"
	// Sending (invsys #24).
	EventSent          = "SENT"           // sent to Hacienda
	EventAccepted      = "ACCEPTED"       // Hacienda accepted it
	EventRejected      = "REJECTED"       // Hacienda rejected it
	EventHaciendaError = "HACIENDA_ERROR" // Hacienda could not process it / refused the sending
	EventEmailed       = "EMAILED"        // e-mailed to the customer
)

// Decimal is an exact decimal number as text ("1234.50000"). It is written
// as a JSON number.
type Decimal string

var decimalPattern = regexp.MustCompile(`^-?[0-9]+(\.[0-9]+)?$`)

// MarshalJSON writes the decimal as a JSON number (0 when empty).
func (d Decimal) MarshalJSON() ([]byte, error) {
	text := strings.TrimSpace(string(d))
	if text == "" {
		return []byte("0"), nil
	}
	if !decimalPattern.MatchString(text) {
		return nil, fmt.Errorf("invalid decimal %q", text)
	}
	return []byte(text), nil
}

// UnmarshalJSON reads a JSON number or text (the saved summary).
func (d *Decimal) UnmarshalJSON(data []byte) error {
	text := strings.Trim(strings.TrimSpace(string(data)), `"`)
	if text == "null" {
		text = ""
	}
	if text != "" && !decimalPattern.MatchString(text) {
		return fmt.Errorf("invalid decimal %q", text)
	}
	*d = Decimal(text)
	return nil
}

// IssuedDocumentS represents one row of public.tbl_inv_issued_document.
type IssuedDocumentS struct {
	IssuedID             int64           `json:"issuedId"`
	CompanyID            string          `json:"-"`
	InternalNumber       int64           `json:"internalNumber"`
	DocumentType         string          `json:"documentType"`
	Electronic           bool            `json:"electronic"`
	Category             string          `json:"category"`
	Purpose              string          `json:"purpose"`
	BranchCode           string          `json:"branch"`
	TerminalCode         string          `json:"terminal"`
	Consecutive          string          `json:"consecutive"`
	DocumentKey          *string         `json:"key"`
	Environment          *string         `json:"environment"`
	IssuedAt             time.Time       `json:"issuedAt"`
	ActivityCode         *string         `json:"activityCode"`
	ReceiverActivityCode *string         `json:"receiverActivityCode"`
	CustomerID           *int64          `json:"customerId"`
	ReceiverIDType       *string         `json:"receiverIdentificationType"`
	ReceiverID           *string         `json:"receiverIdentification"`
	ReceiverName         *string         `json:"receiverName"`
	ReceiverEmail        *string         `json:"receiverEmail"`
	Parties              json.RawMessage `json:"parties"`
	SaleCondition        string          `json:"saleCondition"`
	SaleConditionOther   *string         `json:"saleConditionOther"`
	CreditDays           *int            `json:"creditDays"`
	PaymentMethod        *string         `json:"paymentMethod"`
	PaymentMethodOther   *string         `json:"paymentMethodOther"`
	Currency             string          `json:"currency"`
	ExchangeRate         Decimal         `json:"exchangeRate"`
	TotalSale            Decimal         `json:"totalSale"`
	TotalDiscount        Decimal         `json:"totalDiscount"`
	TotalNet             Decimal         `json:"totalNet"`
	TotalTax             Decimal         `json:"totalTax"`
	TotalOtherCharges    Decimal         `json:"totalOtherCharges"`
	Total                Decimal         `json:"total"`
	Summary              json.RawMessage `json:"summary"`
	ReferenceIssuedID    *int64          `json:"referenceIssuedId"`
	ReferenceType        *string         `json:"referenceType"`
	ReferenceTypeOther   *string         `json:"referenceTypeOther"`
	ReferenceNumber      *string         `json:"referenceNumber"`
	ReferenceDate        *time.Time      `json:"referenceDate"`
	ReferenceCode        *string         `json:"referenceCode"`
	ReferenceCodeOther   *string         `json:"referenceCodeOther"`
	ReferenceReason      *string         `json:"referenceReason"`
	Notes                *string         `json:"notes"`
	HaciendaStatus       string          `json:"haciendaStatus"`
	HaciendaDetail       *string         `json:"haciendaDetail"`
	SentAt               *time.Time      `json:"sentAt"`
	AnsweredAt           *time.Time      `json:"answeredAt"`
	CancelledByID        *int64          `json:"cancelledById"`
	ReplacedByID         *int64          `json:"replacedById"`
	SendAttempts         int             `json:"sendAttempts"`   // #24
	NextAttemptAt        *time.Time      `json:"nextAttemptAt"`  // next automatic step (#24)
	LastError            *string         `json:"lastError"`      // why the last try failed (#24)
	EmailSentTo          *string         `json:"emailSentTo"`    // #24
	EmailSentAt          *time.Time      `json:"emailSentAt"`    // #24
	EmailAttempts        int             `json:"emailAttempts"`  // #24
	EmailError           *string         `json:"emailError"`     // #24
	CashRegisterID       *int64          `json:"cashRegisterId"` // register it was issued on (#26)
	ShiftID              *int64          `json:"shiftId"`        // cashier shift, when one was open (#26)
	SourceSystem         string          `json:"sourceSystem"`   // INVSYS or the system that sent it (#29)
	ExternalID           *string         `json:"externalId"`     // the ID of the sale in that system (#29)
	ExonerationID        *int64          `json:"exonerationId"`  // exoneration of the customer used (sql/26, #41)
	Channel              string          `json:"channel"`        // where it was made: FORM | POS | VOICE | IMPORT | EXTERNAL (sql/27, #43)
	BrandID              *int64          `json:"brandId"`        // brand of the company (sql/28, #44); NULL = the company itself
	CreatedBy            string          `json:"-"`
	CreatedAt            time.Time       `json:"createdAt"`
	UpdatedAt            time.Time       `json:"updatedAt"`
}

const documentColumns = `
	issued_id, company_id, internal_number, document_type, electronic, category, purpose,
	branch_code, terminal_code, consecutive, document_key, environment, issued_at,
	activity_code, receiver_activity_code, customer_id,
	receiver_id_type, receiver_id, receiver_name, receiver_email, parties,
	sale_condition, sale_condition_other, credit_days, payment_method, payment_method_other,
	currency, exchange_rate::text, total_sale::text, total_discount::text, total_net::text,
	total_tax::text, total_other_charges::text, total::text, summary,
	reference_issued_id, reference_type, reference_type_other, reference_number, reference_date,
	reference_code, reference_code_other, reference_reason, notes,
	hacienda_status, hacienda_detail, sent_at, answered_at, cancelled_by_id, replaced_by_id,
	send_attempts, next_attempt_at, last_error, email_sent_to, email_sent_at, email_attempts, email_error,
	cash_register_id, shift_id, source_system, external_id, exoneration_id, channel, brand_id,
	created_by, created_at, updated_at`

type rowScanner interface {
	Scan(dest ...any) error
}

func scanDocument(row rowScanner, d *IssuedDocumentS, extra ...any) error {
	var parties, summary []byte
	dest := []any{
		&d.IssuedID, &d.CompanyID, &d.InternalNumber, &d.DocumentType, &d.Electronic, &d.Category, &d.Purpose,
		&d.BranchCode, &d.TerminalCode, &d.Consecutive, &d.DocumentKey, &d.Environment, &d.IssuedAt,
		&d.ActivityCode, &d.ReceiverActivityCode, &d.CustomerID,
		&d.ReceiverIDType, &d.ReceiverID, &d.ReceiverName, &d.ReceiverEmail, &parties,
		&d.SaleCondition, &d.SaleConditionOther, &d.CreditDays, &d.PaymentMethod, &d.PaymentMethodOther,
		&d.Currency, &d.ExchangeRate, &d.TotalSale, &d.TotalDiscount, &d.TotalNet,
		&d.TotalTax, &d.TotalOtherCharges, &d.Total, &summary,
		&d.ReferenceIssuedID, &d.ReferenceType, &d.ReferenceTypeOther, &d.ReferenceNumber, &d.ReferenceDate,
		&d.ReferenceCode, &d.ReferenceCodeOther, &d.ReferenceReason, &d.Notes,
		&d.HaciendaStatus, &d.HaciendaDetail, &d.SentAt, &d.AnsweredAt, &d.CancelledByID, &d.ReplacedByID,
		&d.SendAttempts, &d.NextAttemptAt, &d.LastError, &d.EmailSentTo, &d.EmailSentAt, &d.EmailAttempts, &d.EmailError,
		&d.CashRegisterID, &d.ShiftID, &d.SourceSystem, &d.ExternalID, &d.ExonerationID, &d.Channel, &d.BrandID,
		&d.CreatedBy, &d.CreatedAt, &d.UpdatedAt,
	}
	if err := row.Scan(append(dest, extra...)...); err != nil {
		return err
	}
	d.Parties = json.RawMessage(parties)
	d.Summary = json.RawMessage(summary)
	return nil
}

// Insert adds the document and fills IssuedID and the dates. exec is the
// transaction of the whole save (lines, charges, file, history).
func (d *IssuedDocumentS) Insert(exec dbmanager.Executor) error {
	if len(d.Parties) == 0 {
		d.Parties = json.RawMessage("{}")
	}
	if len(d.Summary) == 0 {
		d.Summary = json.RawMessage("{}")
	}
	err := scanDocument(exec.QueryRow(`
		INSERT INTO public.tbl_inv_issued_document (
			company_id, internal_number, document_type, electronic, category, purpose,
			branch_code, terminal_code, consecutive, document_key, environment, issued_at,
			activity_code, receiver_activity_code, customer_id,
			receiver_id_type, receiver_id, receiver_name, receiver_email, parties,
			sale_condition, sale_condition_other, credit_days, payment_method, payment_method_other,
			currency, exchange_rate, total_sale, total_discount, total_net,
			total_tax, total_other_charges, total, summary,
			reference_issued_id, reference_type, reference_type_other, reference_number, reference_date,
			reference_code, reference_code_other, reference_reason, notes,
			hacienda_status, created_by, next_attempt_at, cash_register_id, shift_id,
			source_system, external_id, exoneration_id, channel, brand_id
		) VALUES (
			$1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20::jsonb,
			$21, $22, $23, $24, $25, $26, $27::numeric(18,5), $28::numeric(18,5), $29::numeric(18,5), $30::numeric(18,5),
			$31::numeric(18,5), $32::numeric(18,5), $33::numeric(18,5), $34::jsonb,
			$35, $36, $37, $38, $39, $40, $41, $42, $43, $44, $45, $46, $47, $48, $49, $50, $51, $52, $53
		)
		RETURNING `+documentColumns,
		strings.TrimSpace(d.CompanyID), d.InternalNumber, d.DocumentType, d.Electronic, d.Category, d.Purpose,
		d.BranchCode, d.TerminalCode, d.Consecutive, d.DocumentKey, d.Environment, d.IssuedAt,
		d.ActivityCode, d.ReceiverActivityCode, d.CustomerID,
		d.ReceiverIDType, d.ReceiverID, cutPtr(d.ReceiverName, 100), cutPtr(d.ReceiverEmail, 160), string(d.Parties),
		d.SaleCondition, d.SaleConditionOther, d.CreditDays, d.PaymentMethod, d.PaymentMethodOther,
		d.Currency, string(d.ExchangeRate), string(d.TotalSale), string(d.TotalDiscount), string(d.TotalNet),
		string(d.TotalTax), string(d.TotalOtherCharges), string(d.Total), string(d.Summary),
		d.ReferenceIssuedID, d.ReferenceType, d.ReferenceTypeOther, d.ReferenceNumber, d.ReferenceDate,
		d.ReferenceCode, d.ReferenceCodeOther, cutPtr(d.ReferenceReason, 180), cutPtr(d.Notes, 500),
		d.HaciendaStatus, d.CreatedBy, d.NextAttemptAt, d.CashRegisterID, d.ShiftID,
		sourceOrDefault(d.SourceSystem), d.ExternalID, d.ExonerationID, ChannelOf(d.SourceSystem, d.Channel), d.BrandID,
	), d)
	if isUniqueConstraint(err, "ux_inv_issued_external") {
		return ErrDuplicateExternalID
	}
	if err != nil {
		return fmt.Errorf("failed to insert issued document: %w", err)
	}
	return nil
}

// SourceInvsys: a document made in the screens or the point of sale (#29).
const SourceInvsys = "INVSYS"

// ErrDuplicateExternalID: the company already has a document with the same
// source system and external ID (unique index ux_inv_issued_external, #29).
var ErrDuplicateExternalID = errors.New("duplicate external document")

// Channels: where a document was made (sql/27, invsys #43). Together with
// source_system they are the "origin" of the document.
const (
	ChannelForm     = "FORM"     // the Aleph Invoicing forms
	ChannelPOS      = "POS"      // the Aleph Invoicing point of sale
	ChannelVoice    = "VOICE"    // Invoice by voice
	ChannelImport   = "IMPORT"   // the import of invoices (Excel / CSV)
	ChannelExternal = "EXTERNAL" // another system (source_system says which one)
)

// SourceImport is the source_system of the imported documents (#30).
const SourceImport = "IMPORT"

// KnownChannel: the channel exists.
func KnownChannel(channel string) bool {
	switch channel {
	case ChannelForm, ChannelPOS, ChannelVoice, ChannelImport, ChannelExternal:
		return true
	}
	return false
}

// ChannelOf returns the channel that agrees with the source (pure, tested):
// the import and other systems always have their own channel; the screens
// of Aleph Invoicing keep the one given (FORM when none).
func ChannelOf(source, channel string) string {
	switch sourceOrDefault(source) {
	case SourceInvsys:
	case SourceImport:
		return ChannelImport
	default:
		return ChannelExternal
	}
	switch channel {
	case ChannelPOS, ChannelVoice:
		return channel
	}
	return ChannelForm
}

func sourceOrDefault(source string) string {
	if source = strings.TrimSpace(source); source == "" {
		return SourceInvsys
	}
	return source
}

// isUniqueConstraint: err is the unique violation of that index (same check
// by index name as invoicecustomer.isUniqueViolation).
func isUniqueConstraint(err error, name string) bool {
	return err != nil && strings.Contains(err.Error(), name)
}

// SelectSystems returns the other systems that sent documents to the company
// (sorted), for the Origin filter (invsys #43; index ix_inv_issued_origin).
func SelectSystems(companyID string) ([]string, error) {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, fmt.Errorf("database connection error: %w", err)
	}
	rows, err := db.Query(`
		SELECT DISTINCT source_system
		FROM public.tbl_inv_issued_document
		WHERE company_id = $1 AND channel = $2
		ORDER BY source_system
		LIMIT 100`, strings.TrimSpace(companyID), ChannelExternal)
	if err != nil {
		return nil, fmt.Errorf("failed to select the systems of the documents: %w", err)
	}
	defer rows.Close()
	list := []string{}
	for rows.Next() {
		var source string
		if err := rows.Scan(&source); err != nil {
			return nil, fmt.Errorf("failed to read a system of the documents: %w", err)
		}
		list = append(list, source)
	}
	return list, rows.Err()
}

// SelectByExternalID returns the document of the company sent by that system
// with that external ID, or (nil, nil) (#29).
func SelectByExternalID(exec dbmanager.Executor, companyID, sourceSystem, externalID string) (*IssuedDocumentS, error) {
	var d IssuedDocumentS
	err := scanDocument(exec.QueryRow(`
		SELECT `+documentColumns+`
		FROM public.tbl_inv_issued_document
		WHERE company_id = $1 AND source_system = $2 AND external_id = $3
	`, strings.TrimSpace(companyID), sourceSystem, externalID), &d)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to select issued document by external id: %w", err)
	}
	return &d, nil
}

// SelectDocument returns one document of the company (locked when exec is a
// transaction and forUpdate), or (nil, nil).
func SelectDocument(exec dbmanager.Executor, companyID string, issuedID int64, forUpdate bool) (*IssuedDocumentS, error) {
	lock := ""
	if forUpdate {
		lock = " FOR UPDATE"
	}
	d := &IssuedDocumentS{}
	err := scanDocument(exec.QueryRow(`
		SELECT `+documentColumns+`
		FROM public.tbl_inv_issued_document
		WHERE company_id = $1 AND issued_id = $2`+lock,
		strings.TrimSpace(companyID), issuedID), d)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to select issued document: %w", err)
	}
	return d, nil
}

// SelectDocumentsByIDs returns the documents of the company with those ids
// (for the links of a detail: reference, cancelled by, replaced by).
func SelectDocumentsByIDs(companyID string, ids []int64) (map[int64]IssuedDocumentS, error) {
	result := map[int64]IssuedDocumentS{}
	if len(ids) == 0 {
		return result, nil
	}
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, fmt.Errorf("database connection error: %w", err)
	}
	list := make([]string, 0, len(ids))
	for _, id := range ids {
		list = append(list, fmt.Sprint(id))
	}
	rows, err := db.Query(`
		SELECT `+documentColumns+`
		FROM public.tbl_inv_issued_document
		WHERE company_id = $1 AND issued_id = ANY(string_to_array($2, ',')::bigint[])
	`, strings.TrimSpace(companyID), strings.Join(list, ","))
	if err != nil {
		return nil, fmt.Errorf("failed to select issued documents: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var d IssuedDocumentS
		if err := scanDocument(rows, &d); err != nil {
			return nil, fmt.Errorf("failed to read issued document: %w", err)
		}
		result[d.IssuedID] = d
	}
	return result, rows.Err()
}

// SetCancelledBy links a document with the credit note that cancels it.
// Only a document not cancelled yet is changed (false = it already was).
func SetCancelledBy(exec dbmanager.Executor, companyID string, issuedID, creditNoteID int64) (bool, error) {
	result, err := exec.Exec(`
		UPDATE public.tbl_inv_issued_document
		SET cancelled_by_id = $3, updated_at = now()
		WHERE company_id = $1 AND issued_id = $2 AND cancelled_by_id IS NULL
	`, strings.TrimSpace(companyID), issuedID, creditNoteID)
	if err != nil {
		return false, fmt.Errorf("failed to mark the document as cancelled: %w", err)
	}
	n, _ := result.RowsAffected()
	return n == 1, nil
}

// ClearCancelledBy makes a document active again when the credit note that
// cancelled it is cancelled itself (invsys #23). Only changed when that
// credit note is still the one that cancels it (false = it was not).
func ClearCancelledBy(exec dbmanager.Executor, companyID string, issuedID, creditNoteID int64) (bool, error) {
	result, err := exec.Exec(`
		UPDATE public.tbl_inv_issued_document
		SET cancelled_by_id = NULL, updated_at = now()
		WHERE company_id = $1 AND issued_id = $2 AND cancelled_by_id = $3
	`, strings.TrimSpace(companyID), issuedID, creditNoteID)
	if err != nil {
		return false, fmt.Errorf("failed to make the document active again: %w", err)
	}
	n, _ := result.RowsAffected()
	return n == 1, nil
}

// SetReplacedBy links a document with the new document that replaces it.
// Only a document not replaced yet is changed (false = it already was).
func SetReplacedBy(exec dbmanager.Executor, companyID string, issuedID, newID int64) (bool, error) {
	result, err := exec.Exec(`
		UPDATE public.tbl_inv_issued_document
		SET replaced_by_id = $3, updated_at = now()
		WHERE company_id = $1 AND issued_id = $2 AND replaced_by_id IS NULL
	`, strings.TrimSpace(companyID), issuedID, newID)
	if err != nil {
		return false, fmt.Errorf("failed to mark the document as replaced: %w", err)
	}
	n, _ := result.RowsAffected()
	return n == 1, nil
}

// CountIssuedSince counts the documents the company issued since that moment
// (plan limit). exec is the transaction that locked the internal number of
// the company, so two saves cannot pass the limit at the same time.
func CountIssuedSince(exec dbmanager.Executor, companyID string, since time.Time) (int, error) {
	var count int
	if err := exec.QueryRow(`
		SELECT count(*) FROM public.tbl_inv_issued_document
		WHERE company_id = $1 AND created_at >= $2
	`, strings.TrimSpace(companyID), since).Scan(&count); err != nil {
		return 0, fmt.Errorf("failed to count issued documents: %w", err)
	}
	return count, nil
}

// ReferenceFilter searches the documents a new document can point to.
type ReferenceFilter struct {
	Types  []string // document types ("" = every type)
	Search string   // consecutive, key, receiver name or ID (contains)
	Limit  int      // 1..50 (default 20)
	// Advanced search (2026-12-12): each one is optional.
	Number   string     // consecutive, key or internal number (contains; spaces and dashes removed)
	Customer string     // receiver name or ID (contains)
	From     *time.Time // issued at or after
	To       *time.Time // issued before (the day after the last day)
}

// SelectReferenceCandidates returns the newest documents of the company that
// match the filter (the form of a note, a cancellation or a replacement).
func SelectReferenceCandidates(companyID string, filter ReferenceFilter) ([]IssuedDocumentS, error) {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, fmt.Errorf("database connection error: %w", err)
	}
	if filter.Limit <= 0 || filter.Limit > 50 {
		filter.Limit = 20
	}
	rows, err := db.Query(`
		SELECT `+documentColumns+`
		FROM public.tbl_inv_issued_document
		WHERE company_id = $1
		  AND ($2 = '' OR document_type = ANY(string_to_array($2, ',')))
		  AND ($3 = '' OR consecutive LIKE '%' || $3 || '%' OR COALESCE(document_key, '') LIKE '%' || $3 || '%'
		       OR `+Plain("receiver_name")+` LIKE '%' || $3 || '%' OR COALESCE(receiver_id, '') LIKE '%' || $3 || '%'
		       OR internal_number::text = $3)
		  AND ($5 = '' OR consecutive LIKE '%' || $5 || '%' OR COALESCE(document_key, '') LIKE '%' || $5 || '%'
		       OR internal_number::text = $5)
		  AND ($6 = '' OR `+Plain("receiver_name")+` LIKE '%' || $6 || '%' OR COALESCE(receiver_id, '') LIKE '%' || $6 || '%')
		  AND ($7::timestamptz IS NULL OR issued_at >= $7)
		  AND ($8::timestamptz IS NULL OR issued_at < $8)
		ORDER BY issued_at DESC, issued_id DESC
		LIMIT $4
	`, strings.TrimSpace(companyID), strings.Join(filter.Types, ","), EscapeLike(PlainText(filter.Search)), filter.Limit,
		EscapeLike(filter.Number), EscapeLike(PlainText(filter.Customer)), filter.From, filter.To)
	if err != nil {
		return nil, fmt.Errorf("failed to select issued documents: %w", err)
	}
	defer rows.Close()
	list := []IssuedDocumentS{}
	for rows.Next() {
		var d IssuedDocumentS
		if err := scanDocument(rows, &d); err != nil {
			return nil, fmt.Errorf("failed to read issued document: %w", err)
		}
		list = append(list, d)
	}
	return list, rows.Err()
}

// NextNumber gives the next number of a sequence and keeps the row locked
// until the transaction ends (two saves never get the same number; when the
// save fails, the number is not used). documentType "INTERNAL" (branch 000,
// terminal 00000) is the internal number of the company.
func NextNumber(exec dbmanager.Executor, companyID, documentType, branch, terminal string) (int64, error) {
	var number int64
	err := exec.QueryRow(`
		INSERT INTO public.tbl_inv_document_sequence (company_id, document_type, branch_code, terminal_code, next_number)
		VALUES ($1, $2, $3, $4, 2)
		ON CONFLICT (company_id, document_type, branch_code, terminal_code)
		DO UPDATE SET next_number = public.tbl_inv_document_sequence.next_number + 1, updated_at = now()
		RETURNING next_number - 1
	`, strings.TrimSpace(companyID), documentType, branch, terminal).Scan(&number)
	if err != nil {
		return 0, fmt.Errorf("failed to get the next number: %w", err)
	}
	return number, nil
}

// Searches ignore upper / lower case and the Spanish accents (same helpers
// as the received documents, no database extension needed).
const accented, unaccented = "áéíóúüñàèìòùÁÉÍÓÚÜÑÀÈÌÒÙ", "aeiouunaeiouaeiouunaeiou"

// Plain returns the SQL of a text column in lower case without accents.
func Plain(column string) string {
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

// PlainText returns the typed text in lower case without accents.
func PlainText(value string) string {
	return accentReplacer.Replace(strings.ToLower(strings.TrimSpace(value)))
}

// EscapeLike trims a text and escapes the LIKE wildcards (% and _).
func EscapeLike(value string) string {
	value = strings.TrimSpace(value)
	value = strings.ReplaceAll(value, `\`, `\\`)
	value = strings.ReplaceAll(value, "%", `\%`)
	return strings.ReplaceAll(value, "_", `\_`)
}

// cutPtr trims a text and cuts it to max characters (nil / empty = nil).
func cutPtr(value *string, max int) *string {
	if value == nil {
		return nil
	}
	text := strings.TrimSpace(*value)
	if text == "" {
		return nil
	}
	if runes := []rune(text); len(runes) > max {
		text = string(runes[:max])
	}
	return &text
}
