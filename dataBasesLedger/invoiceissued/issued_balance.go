package invoiceissued

import (
	"fmt"
	"strings"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
)

// Balance of a document (invsys #23, 2026-12-03): the credit and debit notes
// that point to it, and how much of each line and other charge its credit
// notes already credit (columns of sql/14).
//
// A note counts while it is active: not cancelled itself (a credit note
// cancelled by a debit note) and not rejected by Hacienda (a rejected
// document has no legal effect).

// activeNote: the SQL condition of an active note (alias d).
const activeNote = `d.cancelled_by_id IS NULL AND d.hacienda_status <> 'REJECTED'`

// SelectNotesOf returns the credit and debit notes that point to a document
// (active or not), oldest first.
func SelectNotesOf(exec dbmanager.Executor, companyID string, issuedID int64) ([]IssuedDocumentS, error) {
	rows, err := exec.Query(`
		SELECT `+documentColumns+`
		FROM public.tbl_inv_issued_document
		WHERE company_id = $1 AND reference_issued_id = $2 AND document_type IN ('02', '03')
		ORDER BY issued_at, issued_id
	`, strings.TrimSpace(companyID), issuedID)
	if err != nil {
		return nil, fmt.Errorf("failed to select the notes of the document: %w", err)
	}
	defer rows.Close()
	list := []IssuedDocumentS{}
	for rows.Next() {
		var d IssuedDocumentS
		if err := scanDocument(rows, &d); err != nil {
			return nil, fmt.Errorf("failed to read note: %w", err)
		}
		list = append(list, d)
	}
	return list, rows.Err()
}

// NoteIsActive: the note counts in the balance of its document.
func NoteIsActive(d IssuedDocumentS) bool {
	return d.CancelledByID == nil && d.HaciendaStatus != HaciendaRejected
}

// CreditedS is how much of one line (or other charge) of a document the
// active credit notes already credit. Lines: quantity, discount and line
// total; other charges: amount.
type CreditedS struct {
	Quantity Decimal
	Discount Decimal
	Amount   Decimal
}

// SelectCreditedLines returns, per line number of the document, what its
// active credit notes credit (only the lines linked with source_line_number).
func SelectCreditedLines(exec dbmanager.Executor, issuedID int64) (map[int]CreditedS, error) {
	rows, err := exec.Query(`
		SELECT l.source_line_number, sum(l.quantity)::text, sum(l.discount)::text, sum(l.line_total)::text
		FROM public.tbl_inv_issued_line l
		JOIN public.tbl_inv_issued_document d ON d.issued_id = l.issued_id
		WHERE d.reference_issued_id = $1 AND d.document_type = '03' AND `+activeNote+`
		  AND l.source_line_number IS NOT NULL
		GROUP BY l.source_line_number
	`, issuedID)
	if err != nil {
		return nil, fmt.Errorf("failed to select the credited lines: %w", err)
	}
	defer rows.Close()
	result := map[int]CreditedS{}
	for rows.Next() {
		var number int
		var c CreditedS
		if err := rows.Scan(&number, &c.Quantity, &c.Discount, &c.Amount); err != nil {
			return nil, fmt.Errorf("failed to read credited line: %w", err)
		}
		result[number] = c
	}
	return result, rows.Err()
}

// SelectCreditedCharges returns, per other charge of the document, the
// amount its active credit notes credit (only the linked charges).
func SelectCreditedCharges(exec dbmanager.Executor, issuedID int64) (map[int]CreditedS, error) {
	rows, err := exec.Query(`
		SELECT c.source_charge_number, sum(c.amount)::text
		FROM public.tbl_inv_issued_charge c
		JOIN public.tbl_inv_issued_document d ON d.issued_id = c.issued_id
		WHERE d.reference_issued_id = $1 AND d.document_type = '03' AND `+activeNote+`
		  AND c.source_charge_number IS NOT NULL
		GROUP BY c.source_charge_number
	`, issuedID)
	if err != nil {
		return nil, fmt.Errorf("failed to select the credited charges: %w", err)
	}
	defer rows.Close()
	result := map[int]CreditedS{}
	for rows.Next() {
		var number int
		c := CreditedS{Quantity: "0", Discount: "0"}
		if err := rows.Scan(&number, &c.Amount); err != nil {
			return nil, fmt.Errorf("failed to read credited charge: %w", err)
		}
		result[number] = c
	}
	return result, rows.Err()
}
