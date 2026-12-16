package invoicereport

import (
	"fmt"
	"strings"
	"time"
)

// Reports of the company (invsys #34, 2026-12-07): read only queries over
// the issued documents, their lines and payments, the cash shifts and the
// catalog. No table of its own (index ix_inv_issued_company_date is used).

// Kinds of documents (same meaning as the Issued documents window, #22).
//
//	SALES        01 / IN / 04 / 09 (invoices, tickets, exports; also replacements)
//	PURCHASE     08
//	CREDIT_NOTE  03 that does not cancel a whole document
//	DEBIT_NOTE   02 that does not cancel a credit note
//	ANNULMENT    02 / 03 that cancels a whole document
var kindConditions = map[string]string{
	"SALES":       "d.document_type IN ('01', 'IN', '04', '09')",
	"PURCHASE":    "d.document_type = '08'",
	"CREDIT_NOTE": "(d.document_type = '03' AND d.purpose <> 'ANNULMENT')",
	"DEBIT_NOTE":  "(d.document_type = '02' AND d.purpose <> 'ANNULMENT')",
	"ANNULMENT":   "(d.document_type IN ('02', '03') AND d.purpose = 'ANNULMENT')",
}

// KnownKind: the kind exists.
func KnownKind(kind string) bool {
	_, ok := kindConditions[kind]
	return ok
}

// signSQL: +1 when the document adds to the sales, -1 when it subtracts.
// Sales and their debit notes add, their credit notes subtract; purchases
// subtract and their credit notes add (same rule as the cash shifts, #27).
const signSQL = `(CASE WHEN d.category = 'PURCHASE'
		THEN (CASE WHEN d.document_type = '03' THEN 1 ELSE -1 END)
		ELSE (CASE WHEN d.document_type = '03' THEN -1 ELSE 1 END) END)`

// ReportFilter selects the documents of a report (empty fields = any).
type ReportFilter struct {
	From           time.Time // issued_at >= From
	To             time.Time // issued_at <  To
	Kinds          []string  // see kindConditions (OR)
	DocumentType   string    // 01 02 03 04 08 09 IN
	Categories     []string  // SALE / EXPORT / PURCHASE (OR)
	UserID         string    // created_by (who issued it)
	BranchCode     string
	RegisterID     int64
	Hacienda       string   // NOT_SENT | SENT | PROCESSING | ACCEPTED | REJECTED | ERROR | NA
	HaciendaIn     []string // several Hacienda statuses (OR; the balance report, invsys #53)
	Currency       string   // CRC | USD
	Channel        string   // origin: FORM | POS | VOICE | IMPORT | EXTERNAL (#43)
	Source         string   // origin: one other system (with Channel EXTERNAL, #43)
	BrandID        *int64   // brand of the company (#44)
	NoBrand        bool     // documents of the company itself, without brand (#44)
	ElectronicOnly bool     // only Hacienda documents
	SkipRejected   bool     // leave out the documents rejected by Hacienda
}

// where builds the WHERE over the alias d and its arguments ($1 = company).
func (f ReportFilter) where(companyID string) (string, []any) {
	args := []any{strings.TrimSpace(companyID), f.From, f.To}
	parts := []string{"d.company_id = $1", "d.issued_at >= $2", "d.issued_at < $3"}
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
	if f.DocumentType != "" {
		add("d.document_type = $?", f.DocumentType)
	}
	if len(f.Categories) > 0 {
		marks := []string{}
		for _, category := range f.Categories {
			args = append(args, category)
			marks = append(marks, fmt.Sprintf("$%d", len(args)))
		}
		parts = append(parts, "d.category IN ("+strings.Join(marks, ", ")+")")
	}
	if f.UserID != "" {
		add("d.created_by = $?", f.UserID)
	}
	if f.BranchCode != "" {
		add("d.branch_code = $?", f.BranchCode)
	}
	if f.RegisterID > 0 {
		add("d.cash_register_id = $?", f.RegisterID)
	}
	if f.Hacienda != "" {
		add("d.hacienda_status = $?", f.Hacienda)
	}
	if len(f.HaciendaIn) > 0 {
		marks := []string{}
		for _, status := range f.HaciendaIn {
			args = append(args, status)
			marks = append(marks, fmt.Sprintf("$%d", len(args)))
		}
		parts = append(parts, "d.hacienda_status IN ("+strings.Join(marks, ", ")+")")
	}
	if f.Currency != "" {
		add("d.currency = $?", f.Currency)
	}
	if f.Channel != "" {
		add("d.channel = $?", f.Channel)
	}
	if f.Source != "" {
		add("d.source_system = $?", f.Source)
	}
	if f.BrandID != nil {
		add("d.brand_id = $?", *f.BrandID)
	} else if f.NoBrand {
		parts = append(parts, "d.brand_id IS NULL")
	}
	if f.ElectronicOnly {
		parts = append(parts, "d.electronic")
	}
	if f.SkipRejected {
		parts = append(parts, "d.hacienda_status <> 'REJECTED'")
	}
	return " WHERE " + strings.Join(parts, " AND "), args
}
