package invoiceissued

import (
	"fmt"
	"strings"
	"time"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
)

// The "Issued documents" window (invsys #22): one page of the documents of
// the company with filters, and the customers for the autocomplete.

// Kinds of the window (each one is a part of the documents):
//
//	INVOICE      01 Factura electrónica + IN internal invoice
//	TICKET       04 Tiquete electrónico
//	EXPORT       09 Factura de exportación
//	PURCHASE     08 Factura de compra
//	CREDIT_NOTE  03 that does not cancel a whole document
//	DEBIT_NOTE   02
//	ANNULMENT    03 that cancels a whole document (Invoice cancellation)
//	REPLACEMENT  any document that replaces another one (codes 15 / 16)
var kindConditions = map[string]string{
	"INVOICE":     "document_type IN ('01', 'IN')",
	"TICKET":      "document_type = '04'",
	"EXPORT":      "document_type = '09'",
	"PURCHASE":    "document_type = '08'",
	"CREDIT_NOTE": "(document_type = '03' AND purpose <> 'ANNULMENT')",
	"DEBIT_NOTE":  "(document_type = '02' AND purpose <> 'ANNULMENT')",
	// A credit note that cancels a document, or a debit note that cancels a credit note (#23).
	"ANNULMENT":   "(document_type IN ('02', '03') AND purpose = 'ANNULMENT')",
	"REPLACEMENT": "purpose = 'REPLACEMENT'",
}

// KnownKind: the kind exists.
func KnownKind(kind string) bool {
	_, ok := kindConditions[kind]
	return ok
}

// IssuedFilter is the filter of the window (empty = not used).
type IssuedFilter struct {
	Kinds      []string   // see kindConditions (OR)
	Category   string     // SALE | EXPORT | PURCHASE
	CustomerID *int64     // customer chosen in the autocomplete
	ReceiverID string     // identification chosen in the autocomplete (documents without customer)
	Search     string     // customer name or identification (contains, accents ignored)
	Number     string     // internal number (exact), consecutive or key (contains)
	Hacienda   string     // NOT_SENT | SENT | PROCESSING | ACCEPTED | REJECTED | ERROR | NA
	Channel    string     // origin: FORM | POS | VOICE | IMPORT | EXTERNAL (#43)
	Source     string     // origin: one other system (with Channel EXTERNAL, #43)
	BrandID    *int64     // brand of the company (#44)
	NoBrand    bool       // documents of the company itself, without brand (#44)
	From       *time.Time // issued_at >= From
	To         *time.Time // issued_at <  To
	Limit      int        // 1..50 (default 50)
	Offset     int
}

// where builds the WHERE of the filter and its arguments ($1 = company).
func (f IssuedFilter) where(companyID string) (string, []any) {
	args := []any{strings.TrimSpace(companyID)}
	parts := []string{"company_id = $1"}
	add := func(condition string, value any) {
		args = append(args, value)
		parts = append(parts, strings.ReplaceAll(condition, "$?", fmt.Sprintf("$%d", len(args))))
	}
	if len(f.Kinds) > 0 {
		kinds := []string{}
		for _, kind := range f.Kinds {
			if condition, ok := kindConditions[kind]; ok {
				kinds = append(kinds, condition)
			}
		}
		if len(kinds) > 0 {
			parts = append(parts, "("+strings.Join(kinds, " OR ")+")")
		}
	}
	if f.Category != "" {
		add("category = $?", f.Category)
	}
	if f.CustomerID != nil {
		add("customer_id = $?", *f.CustomerID)
	}
	if f.ReceiverID != "" {
		add("receiver_id = $?", f.ReceiverID)
	}
	if f.Search != "" {
		add("("+Plain("receiver_name")+" LIKE '%' || $? || '%' OR COALESCE(receiver_id, '') LIKE '%' || $? || '%')", EscapeLike(PlainText(f.Search)))
	}
	if f.Number != "" {
		add("(internal_number::text = $? OR consecutive LIKE '%' || $? || '%' OR COALESCE(document_key, '') LIKE '%' || $? || '%')", EscapeLike(f.Number))
	}
	if f.Hacienda != "" {
		add("hacienda_status = $?", f.Hacienda)
	}
	if f.Channel != "" {
		add("channel = $?", f.Channel)
	}
	if f.Source != "" {
		add("source_system = $?", f.Source)
	}
	if f.BrandID != nil {
		add("brand_id = $?", *f.BrandID)
	} else if f.NoBrand {
		parts = append(parts, "brand_id IS NULL")
	}
	if f.From != nil {
		add("issued_at >= $?", *f.From)
	}
	if f.To != nil {
		add("issued_at < $?", *f.To)
	}
	return " WHERE " + strings.Join(parts, " AND "), args
}

// SelectDocumentsPage returns one page of the documents of the company
// (newest first) and the total that match the filter.
func SelectDocumentsPage(companyID string, f IssuedFilter) ([]IssuedDocumentS, int, error) {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, 0, fmt.Errorf("database connection error: %w", err)
	}
	if f.Limit <= 0 || f.Limit > 50 {
		f.Limit = 50
	}
	if f.Offset < 0 {
		f.Offset = 0
	}
	where, args := f.where(companyID)
	n := len(args)
	rows, err := db.Query(`
		SELECT `+documentColumns+`, count(*) OVER() AS total
		FROM public.tbl_inv_issued_document`+where+`
		ORDER BY issued_at DESC, issued_id DESC
		LIMIT $`+fmt.Sprint(n+1)+` OFFSET $`+fmt.Sprint(n+2),
		append(args, f.Limit, f.Offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to select issued documents: %w", err)
	}
	defer rows.Close()
	list := []IssuedDocumentS{}
	total := 0
	for rows.Next() {
		var d IssuedDocumentS
		if err := scanDocument(rows, &d, &total); err != nil {
			return nil, 0, fmt.Errorf("failed to read issued document: %w", err)
		}
		list = append(list, d)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	if len(list) == 0 && f.Offset > 0 {
		// A page after the last one: the total comes from a count.
		if err := db.QueryRow(`SELECT count(*) FROM public.tbl_inv_issued_document`+where, args...).Scan(&total); err != nil {
			return nil, 0, fmt.Errorf("failed to count issued documents: %w", err)
		}
	}
	return list, total, nil
}

// ReceiverS is one customer of the issued documents (autocomplete).
type ReceiverS struct {
	CustomerID     *int64 `json:"customerId"`
	Name           string `json:"name"`
	Identification string `json:"identification"`
	Documents      int    `json:"documents"`
}

// SelectReceivers returns up to limit customers of the issued documents whose
// name or identification contains the text (the ones with more documents first).
func SelectReceivers(companyID, text string, limit int) ([]ReceiverS, error) {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, fmt.Errorf("database connection error: %w", err)
	}
	if limit <= 0 || limit > 20 {
		limit = 10
	}
	rows, err := db.Query(`
		SELECT customer_id, COALESCE(receiver_name, ''), COALESCE(receiver_id, ''), count(*)
		FROM public.tbl_inv_issued_document
		WHERE company_id = $1 AND receiver_name IS NOT NULL
		  AND ($2 = '' OR `+Plain("receiver_name")+` LIKE '%' || $2 || '%' OR COALESCE(receiver_id, '') LIKE '%' || $2 || '%')
		GROUP BY customer_id, COALESCE(receiver_name, ''), COALESCE(receiver_id, '')
		ORDER BY count(*) DESC, 2 ASC
		LIMIT $3
	`, strings.TrimSpace(companyID), EscapeLike(PlainText(text)), limit)
	if err != nil {
		return nil, fmt.Errorf("failed to select customers: %w", err)
	}
	defer rows.Close()
	list := []ReceiverS{}
	for rows.Next() {
		var r ReceiverS
		if err := rows.Scan(&r.CustomerID, &r.Name, &r.Identification, &r.Documents); err != nil {
			return nil, fmt.Errorf("failed to read customer: %w", err)
		}
		list = append(list, r)
	}
	return list, rows.Err()
}
