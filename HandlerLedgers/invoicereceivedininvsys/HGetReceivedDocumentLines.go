package invoicereceivedininvsys

import (
	"log"
	"net/http"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicereceived"
)

// HGetReceivedDocumentLines returns the items of a received document (lines
// and other charges of its XML) and the items of the saved answer, for the
// partial acceptance window (invsys #20).
//
//	GET /companies/{companyId}/invoicing/received-documents/{receivedId}/lines
func HGetReceivedDocumentLines(w http.ResponseWriter, r *http.Request) {
	user, ok := requesterFromRequest(w, r)
	if !ok || !requireOption(w, r, user, "GetReceivedDocumentLines") {
		return
	}
	receivedID, err := pathID(r, "receivedId")
	var view *blinvoicereceived.DocumentLinesView
	if err == nil {
		view, err = blinvoicereceived.BGetDocumentLines(user.CompanyID, receivedID)
	}
	if err != nil {
		status := writeError(w, err, "An internal error occurred while loading the items")
		if status == http.StatusInternalServerError {
			log.Printf("[HGetReceivedDocumentLines] Failed: status=%d companyId=%s error=%v", status, user.CompanyID, err)
		}
		handlertracking.Record(r, "GetReceivedDocumentLinesFailed", handlertracking.Details{"status": status, "receivedId": receivedID})
		return
	}
	handlertracking.Record(r, "GetReceivedDocumentLines", handlertracking.Details{
		"receivedId": receivedID, "items": len(view.Lines), "acceptedItems": len(view.Accepted), "matchesTotal": view.MatchesTotal,
	})
	writeResponse(w, http.StatusOK, "Items of the document.", view)
}
