package invoiceissuedininvsys

import (
	"log"
	"net/http"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoiceissued"
)

// HGetIssuedDocument returns the full detail of a document: lines, charges,
// totals, reference, files and history.
//
//	GET /companies/{companyId}/invoicing/issued-documents/{issuedId}
func HGetIssuedDocument(w http.ResponseWriter, r *http.Request) {
	user, ok := requesterFromRequest(w, r)
	if !ok || !requireAnyOption(w, r, user, "GetIssuedDocument", blinvoiceissued.ViewOptions...) {
		return
	}
	issuedID, err := pathID(r, "issuedId")
	var view *blinvoiceissued.DocumentView
	if err == nil {
		view, err = blinvoiceissued.BGetIssuedDocument(user.CompanyID, issuedID)
	}
	if err != nil {
		status := writeError(w, err, "An internal error occurred while loading the document")
		if status == http.StatusInternalServerError {
			log.Printf("[HGetIssuedDocument] Failed: status=%d companyId=%s error=%v", status, user.CompanyID, err)
		}
		handlertracking.Record(r, "GetIssuedDocumentFailed", handlertracking.Details{"status": status, "issuedId": issuedID})
		return
	}
	handlertracking.Record(r, "GetIssuedDocument", handlertracking.Details{
		"issuedId": issuedID, "documentType": view.DocumentType, "consecutive": view.Consecutive,
	})
	writeResponse(w, http.StatusOK, "Document loaded.", view)
}
