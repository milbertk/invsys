package blinvoiceissued

import (
	"database/sql"
	"fmt"
	"strings"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
	"github.com/milbertk/invsys/dataBasesLedger/invoiceissued"
)

// Cancellations (invsys #21, completed in #23): cancelling a document = a
// note with InformacionReferencia code 01 "Anula documento de referencia" or
// 13 "Anula documento de referencia por error material", and the reason
// typed by the user. The original document is marked as cancelled by that
// note (both in one transaction).
//
//	invoice, ticket, debit note, purchase, export, internal invoice
//	    -> credit note for WHAT IS LEFT of it: the lines and other charges
//	       not credited yet by other credit notes (all of it when it has none),
//	       same customer, currency and conditions;
//	credit note (made by mistake)
//	    -> debit note for its full amount (#23). When that credit note was the
//	       cancellation of a document, the document is active again.
//
// The debit notes of a document are not cancelled with it: each one is
// cancelled on its own.

// CancelInput is the body of POST .../issued-documents/{issuedId}/cancel.
type CancelInput struct {
	Code           string `json:"code"`           // 01 (default) | 13 material error
	Reason         string `json:"reason"`         // required, 3 to 180 characters
	CashRegisterID *int64 `json:"cashRegisterId"` // register of the note; null = the suggested one (#26)
}

// CancelResultView is the answer: the new note, the cancelled document and,
// when a cancellation was cancelled, the document that is active again.
type CancelResultView struct {
	Note        *DocumentView `json:"note"`                 // the credit or debit note made
	CreditNote  *DocumentView `json:"creditNote,omitempty"` // = note when it is a credit note (#21 answer)
	DebitNote   *DocumentView `json:"debitNote,omitempty"`  // = note when it is a debit note (#23)
	Document    *DocumentView `json:"document"`             // the cancelled document
	Reactivated *DocumentView `json:"reactivated,omitempty"`
}

// cancellableTypes: documents the Cancellations screen can cancel (a credit
// note with a debit note since #23).
const cancellableTypes = "01 02 03 04 08 09 IN"

// BCancelDocument cancels a document with a note (see above).
func BCancelDocument(companyID string, user Issuer, issuedID int64, input CancelInput) (*CancelResultView, error) {
	companyID = strings.TrimSpace(companyID)
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, err
	}
	original, err := invoiceissued.SelectDocument(db, companyID, issuedID, false)
	if err != nil {
		return nil, err
	}
	if original == nil {
		return nil, ErrNotFound
	}
	if !listHas(cancellableTypes, original.DocumentType) {
		return nil, invalid("a %s cannot be cancelled here", documentName(original.DocumentType, original.Electronic))
	}
	if original.CancelledByID != nil {
		return nil, ErrAlreadyCancelled
	}
	code := strings.TrimSpace(input.Code)
	if code == "" {
		code = codeAnnul
	}
	if code != codeAnnul && code != codeAnnulMaterialError {
		return nil, invalid("the cancellation code must be 01 or 13 (material error)")
	}

	noteType := TypeCreditNote
	if original.DocumentType == TypeCreditNote {
		noteType = TypeDebitNote
	}
	p, err := prepareHeader(companyID, user, noteType, input.CashRegisterID)
	if err != nil {
		return nil, err
	}
	if original.Electronic != p.Electronic {
		return nil, invalid("this document is from another billing mode")
	}
	if err := p.resolveReferenceFor(&ReferenceInput{IssuedID: &original.IssuedID, Code: code, Reason: input.Reason}, typeRules[noteType], true); err != nil {
		return nil, err
	}

	// The same conditions as the original.
	p.Condition = original.SaleCondition
	p.ConditionTxt = trimPtr(original.SaleConditionOther)
	p.CreditDays = original.CreditDays
	p.Payment = trimPtr(original.PaymentMethod)
	p.PaymentTxt = trimPtr(original.PaymentMethodOther)
	// #27: the payments of the document, in proportion to the note.
	originalPayments, err := invoiceissued.SelectPayments(db, original.IssuedID)
	if err != nil {
		return nil, err
	}
	originalTotal, err := unitsOf(original.Total, moneyDecimals)
	if err != nil {
		return nil, err
	}
	p.paymentsOf = &paymentsOfDocument{Payments: originalPayments, Total: originalTotal}
	p.Currency = original.Currency
	if p.ExchangeRate, err = unitsOf(original.ExchangeRate, moneyDecimals); err != nil {
		return nil, err
	}

	if noteType == TypeDebitNote {
		err = p.wholeDocument(db, original)
	} else {
		err = p.whatIsLeft(db, original)
	}
	if err != nil {
		return nil, err
	}
	if err := p.setExoneration(nil); err != nil { // #41: the exoneration of the lines stays
		return nil, err
	}
	if err := p.setBrand(nil); err != nil { // #44: the brand of the document stays
		return nil, err
	}

	note, err := p.save()
	if err != nil {
		return nil, err
	}
	result := &CancelResultView{Note: note}
	if noteType == TypeCreditNote {
		result.CreditNote = note
	} else {
		result.DebitNote = note
	}
	if result.Document, err = BGetIssuedDocument(companyID, original.IssuedID); err != nil {
		return nil, err
	}
	if p.reactivatedID != nil {
		if result.Reactivated, err = BGetIssuedDocument(companyID, *p.reactivatedID); err != nil {
			return nil, err
		}
	}
	return result, nil
}

// wholeDocument: every line and other charge of the original (a debit note
// that cancels a credit note).
func (p *prepared) wholeDocument(exec dbmanager.Executor, original *invoiceissued.IssuedDocumentS) error {
	lines, err := invoiceissued.SelectLines(exec, original.IssuedID)
	if err != nil {
		return err
	}
	for _, l := range lines {
		line, err := lineFromIssued(l)
		if err != nil {
			return err
		}
		p.Lines = append(p.Lines, line)
	}
	charges, err := invoiceissued.SelectCharges(exec, original.IssuedID)
	if err != nil {
		return err
	}
	for _, c := range charges {
		charge, err := chargeFromIssued(c)
		if err != nil {
			return err
		}
		p.Charges = append(p.Charges, charge)
	}
	return nil
}

// whatIsLeft: the lines and other charges of the original not credited yet
// (a credit note that cancels a document). Each part is linked to its line,
// so the parts of a line always add up to the line.
func (p *prepared) whatIsLeft(exec dbmanager.Executor, original *invoiceissued.IssuedDocumentS) error {
	balance, err := loadBalance(exec, p.CompanyID, original)
	if err != nil {
		return err
	}
	lines, err := invoiceissued.SelectLines(exec, original.IssuedID)
	if err != nil {
		return err
	}
	for _, l := range lines {
		line, err := lineFromIssued(l)
		if err != nil {
			return err
		}
		credited := balance.Lines[l.LineNumber]
		left := line.Quantity - credited.Quantity
		if left <= 0 {
			continue
		}
		line = partOfLine(line, left, credited)
		number := l.LineNumber
		line.SourceLine = &number
		p.Lines = append(p.Lines, line)
	}
	name := documentName(original.DocumentType, original.Electronic) + " " + original.Consecutive
	if len(p.Lines) == 0 {
		return invalid("nothing is left to cancel in %s: its credit notes already credit all of its lines", name)
	}

	charges, err := invoiceissued.SelectCharges(exec, original.IssuedID)
	if err != nil {
		return err
	}
	for _, c := range charges {
		charge, err := chargeFromIssued(c)
		if err != nil {
			return err
		}
		whole, err := unitsOf(c.Amount, moneyDecimals)
		if err != nil {
			return err
		}
		credited := balance.Charges[c.ChargeNumber]
		if credited >= whole && whole > 0 {
			continue // already credited
		}
		if charge.Percent == nil {
			charge.Amount = whole - credited
		}
		number := c.ChargeNumber
		charge.SourceCharge = &number
		p.Charges = append(p.Charges, charge)
	}

	// The credit notes with free lines (not linked) also count: the
	// cancellation cannot credit more than what is left of the document.
	_, _, totals, err := calculate(p.Lines, p.Charges)
	if err != nil {
		return err
	}
	if left := balance.available(); totals.Total > left+balanceMargin {
		if left <= 0 {
			return invalid("nothing is left to cancel in %s: its credit notes already credit its total", name)
		}
		return invalid("the cancellation would credit %s %s, but only %s %s is left of %s: it has credit notes that are not linked to its lines; make a credit note for the rest instead",
			original.Currency, money(totals.Total), original.Currency, money(left), name)
	}
	return nil
}

// reactivateCancelled: a debit note that cancels a credit note which was the
// cancellation of a document makes that document active again (#23).
func (p *prepared) reactivateCancelled(tx *sql.Tx, debitNote *invoiceissued.IssuedDocumentS) error {
	creditNote := p.Referenced
	if p.Type != TypeDebitNote || creditNote == nil || creditNote.DocumentType != TypeCreditNote ||
		creditNote.Purpose != invoiceissued.PurposeAnnulment || creditNote.ReferenceIssuedID == nil {
		return nil
	}
	documentID := *creditNote.ReferenceIssuedID
	changed, err := invoiceissued.ClearCancelledBy(tx, p.CompanyID, documentID, creditNote.IssuedID)
	if err != nil || !changed {
		return err
	}
	detail := fmt.Sprintf("Activo de nuevo: la nota de crédito %s que lo anulaba fue anulada por la nota de débito %s · %s",
		creditNote.Consecutive, debitNote.Consecutive, p.Reference.Reason)
	newID := debitNote.IssuedID
	if err := invoiceissued.InsertEvent(tx, documentID, invoiceissued.EventReactivated, &detail, &newID, p.UserID); err != nil {
		return err
	}
	p.reactivatedID = &documentID
	return nil
}
