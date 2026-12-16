package invoiceissuedininvsys

import (
	"log"
	"net/http"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoiceissued"
)

// HCancelIssuedDocument cancels a document with a note and the reason
// (reference code 01, or 13 for a material error): a credit note for what is
// left of the document, or a debit note for the full amount of a credit note
// (invsys #23; the document cancelled by that credit note is active again).
//
//	POST /companies/{companyId}/invoicing/issued-documents/{issuedId}/cancel
//	{ "code": "01", "reason": "...", "cashRegisterId": 2 | null }
func HCancelIssuedDocument(w http.ResponseWriter, r *http.Request) {
	user, ok := requesterFromRequest(w, r)
	if !ok || !requireAnyOption(w, r, user, "CancelIssuedDocument", blinvoiceissued.CancelOption) {
		return
	}
	issuedID, err := pathID(r, "issuedId")
	var input blinvoiceissued.CancelInput
	if err == nil {
		err = decodeBody(r, &input)
	}
	var result *blinvoiceissued.CancelResultView
	if err == nil {
		result, err = blinvoiceissued.BCancelDocument(user.CompanyID, user.issuer(), issuedID, input)
	}
	if err != nil {
		status := writeError(w, err, "An internal error occurred while cancelling the document")
		if status == http.StatusInternalServerError {
			log.Printf("[HCancelIssuedDocument] Failed: status=%d companyId=%s issuedId=%d error=%v", status, user.CompanyID, issuedID, err)
		}
		handlertracking.Record(r, "CancelIssuedDocumentFailed", handlertracking.Details{"status": status, "issuedId": issuedID})
		return
	}
	details := handlertracking.Details{
		"issuedId": issuedID, "code": input.Code, "noteId": result.Note.IssuedID, "noteType": result.Note.DocumentType,
		"noteConsecutive": result.Note.Consecutive, "noteKey": keyOf(result.Note.DocumentKey), "total": result.Note.Total,
		"cashRegisterId": result.Note.CashRegisterID, "shiftId": result.Note.ShiftID,
	}
	if result.Reactivated != nil {
		details["reactivatedId"] = result.Reactivated.IssuedID
	}
	handlertracking.Record(r, "CancelIssuedDocument", details)
	noteName := "a credit note"
	if result.DebitNote != nil {
		noteName = "a debit note"
	}
	message := "Document cancelled with " + noteName + "."
	if result.Note.Electronic {
		message = "Document cancelled with " + noteName + "; it is being sent to Hacienda."
	}
	writeResponse(w, http.StatusCreated, message, result)
}
