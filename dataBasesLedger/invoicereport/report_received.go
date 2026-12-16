package invoicereport

import (
	"fmt"
	"strings"
	"time"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
)

// ReceivedRowS is one document received from a supplier (Receiver messages)
// with the answer of the company (invsys #53, 2026-12-14). Amounts are exact
// texts in the currency of the document; the accepted ones are empty while
// the document has no answer 05 / 06.
type ReceivedRowS struct {
	ReceivedID     int64
	IssueDate      *time.Time
	DocumentKey    string
	Consecutive    string
	DocumentType   string // 01 invoice, 02 debit note, 03 credit note
	IssuerName     string
	IssuerID       string
	Currency       string
	ExchangeRate   string
	TotalTax       string
	Total          string
	Status         string // PENDING | ACCEPTED | PARTIAL | REJECTED (answer of the company)
	MessageType    string // 05 | 06 | 07 ("" = not answered)
	AcceptedAmount string
	AcceptedTax    string
	AcceptedTotal  string
	CreditTax      string
	AnswerSent     bool
	AnswerStatus   string // NOT_SENT | SENT | PROCESSING | ACCEPTED | REJECTED | ERROR
}

// SelectReceivedRows returns the received invoices and notes of the company
// (the ones a company answers: 01, 02 and 03 with their XML) whose supplier
// document was issued in [from, to), oldest first. statuses = the answer of
// the company (PENDING / ACCEPTED / PARTIAL / REJECTED; empty = all). At
// most limit + 1 rows so the caller can tell that there are more.
func SelectReceivedRows(exec dbmanager.Executor, companyID string, from, to time.Time, statuses []string, limit int) ([]ReceivedRowS, error) {
	args := []any{strings.TrimSpace(companyID), from, to}
	statusFilter := ""
	if len(statuses) > 0 {
		marks := []string{}
		for _, status := range statuses {
			args = append(args, status)
			marks = append(marks, fmt.Sprintf("$%d", len(args)))
		}
		statusFilter = " AND status IN (" + strings.Join(marks, ", ") + ")"
	}
	rows, err := exec.Query(`
		SELECT received_id, issue_date, document_key, COALESCE(consecutive, ''), COALESCE(document_type, ''),
		       COALESCE(issuer_name, ''), COALESCE(issuer_id, ''), COALESCE(currency, 'CRC'), COALESCE(exchange_rate, 0)::text,
		       COALESCE(total_tax, 0)::text, COALESCE(total, 0)::text, status, COALESCE(answer_message_type, ''),
		       COALESCE(answer_accepted_amount::text, ''), COALESCE(answer_accepted_tax::text, ''),
		       COALESCE(answer_accepted_total::text, ''), COALESCE(answer_credit_tax::text, ''),
		       answer_sent, answer_hacienda_status
		FROM public.tbl_inv_received_document
		WHERE company_id = $1 AND has_document_xml AND document_type IN ('01', '02', '03')
		  AND COALESCE(issue_date, created_at) >= $2 AND COALESCE(issue_date, created_at) < $3`+statusFilter+`
		ORDER BY COALESCE(issue_date, created_at), received_id
		LIMIT `+fmt.Sprint(limit+1), args...)
	if err != nil {
		return nil, fmt.Errorf("failed to select the received documents: %w", err)
	}
	defer rows.Close()
	list := []ReceivedRowS{}
	for rows.Next() {
		var r ReceivedRowS
		if err := rows.Scan(&r.ReceivedID, &r.IssueDate, &r.DocumentKey, &r.Consecutive, &r.DocumentType, &r.IssuerName, &r.IssuerID,
			&r.Currency, &r.ExchangeRate, &r.TotalTax, &r.Total, &r.Status, &r.MessageType, &r.AcceptedAmount, &r.AcceptedTax,
			&r.AcceptedTotal, &r.CreditTax, &r.AnswerSent, &r.AnswerStatus); err != nil {
			return nil, fmt.Errorf("failed to read a received document: %w", err)
		}
		list = append(list, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read the received documents: %w", err)
	}
	return list, nil
}
