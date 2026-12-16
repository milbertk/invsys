package invoicereport

import (
	"fmt"
	"strings"
	"time"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
)

// FiscalCreditRowS is one received document answered as accepted (05) or
// partially accepted (06) with its VAT credit (invsys #40, from the answers
// of invsys #39). Amounts are exact texts in the currency of the document.
type FiscalCreditRowS struct {
	ReceivedID     int64
	IssueDate      *time.Time
	DocumentKey    string
	Consecutive    string
	DocumentType   string
	IssuerName     string
	IssuerID       string
	Currency       string
	ExchangeRate   string
	MessageType    string
	Condition      string
	CreditPercent  string
	AcceptedAmount string
	AcceptedTax    string
	CreditTax      string
	Expense        string
	AnswerSent     bool
	AnswerStatus   string // NOT_SENT | SENT | PROCESSING | ACCEPTED | REJECTED | ERROR
}

// SelectFiscalCredits returns the answered purchases of the company whose
// supplier document was issued in [from, to), oldest first.
func SelectFiscalCredits(exec dbmanager.Executor, companyID string, from, to time.Time, limit int) ([]FiscalCreditRowS, error) {
	rows, err := exec.Query(`
		SELECT received_id, issue_date, document_key, COALESCE(consecutive, ''), COALESCE(document_type, ''),
		       COALESCE(issuer_name, ''), COALESCE(issuer_id, ''), COALESCE(currency, 'CRC'), COALESCE(exchange_rate, 0)::text,
		       answer_message_type, COALESCE(answer_tax_credit, ''), COALESCE(answer_credit_percent::text, ''),
		       COALESCE(answer_accepted_amount, 0)::text, COALESCE(answer_accepted_tax, 0)::text,
		       COALESCE(answer_credit_tax, 0)::text, COALESCE(answer_expense, 0)::text, answer_sent, answer_hacienda_status
		FROM public.tbl_inv_received_document
		WHERE company_id = $1 AND answer_message_type IN ('05', '06')
		  AND COALESCE(issue_date, created_at) >= $2 AND COALESCE(issue_date, created_at) < $3
		ORDER BY COALESCE(issue_date, created_at), received_id
		LIMIT $4`, strings.TrimSpace(companyID), from, to, limit+1)
	if err != nil {
		return nil, fmt.Errorf("failed to select the fiscal credits: %w", err)
	}
	defer rows.Close()
	list := []FiscalCreditRowS{}
	for rows.Next() {
		var r FiscalCreditRowS
		if err := rows.Scan(&r.ReceivedID, &r.IssueDate, &r.DocumentKey, &r.Consecutive, &r.DocumentType, &r.IssuerName, &r.IssuerID,
			&r.Currency, &r.ExchangeRate, &r.MessageType, &r.Condition, &r.CreditPercent, &r.AcceptedAmount, &r.AcceptedTax,
			&r.CreditTax, &r.Expense, &r.AnswerSent, &r.AnswerStatus); err != nil {
			return nil, fmt.Errorf("failed to read a fiscal credit: %w", err)
		}
		list = append(list, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read the fiscal credits: %w", err)
	}
	return list, nil
}
