package invoiceissuedininvsys

import (
	"log"
	"net/http"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoiceissued"
)

// HGetIssuedBalance returns the balance of a document (invsys #23): total,
// credited, debited, what is left, its notes, and what is left of each line
// and other charge (credit note "Choose items", Cancellations, View).
//
//	GET /companies/{companyId}/invoicing/issued-documents/{issuedId}/balance
func HGetIssuedBalance(w http.ResponseWriter, r *http.Request) {
	user, ok := requesterFromRequest(w, r)
	if !ok || !requireAnyOption(w, r, user, "GetIssuedBalance", blinvoiceissued.ViewOptions...) {
		return
	}
	issuedID, err := pathID(r, "issuedId")
	var view *blinvoiceissued.BalanceView
	if err == nil {
		view, err = blinvoiceissued.BGetIssuedBalance(user.CompanyID, issuedID)
	}
	if err != nil {
		status := writeError(w, err, "An internal error occurred while loading the balance of the document")
		if status == http.StatusInternalServerError {
			log.Printf("[HGetIssuedBalance] Failed: status=%d companyId=%s issuedId=%d error=%v", status, user.CompanyID, issuedID, err)
		}
		handlertracking.Record(r, "GetIssuedBalanceFailed", handlertracking.Details{"status": status, "issuedId": issuedID})
		return
	}
	handlertracking.Record(r, "GetIssuedBalance", handlertracking.Details{
		"issuedId": issuedID, "documentType": view.DocumentType, "consecutive": view.Consecutive,
		"available": view.Available, "notes": len(view.Notes),
	})
	writeResponse(w, http.StatusOK, "Balance loaded.", view)
}
