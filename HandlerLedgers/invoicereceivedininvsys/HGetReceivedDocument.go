package invoicereceivedininvsys

import (
	"log"
	"net/http"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicereceived"
)

// HGetReceivedDocument returns one received document with its files, the
// answer sent to Hacienda and its history (invsys #39).
//
//	GET /companies/{companyId}/invoicing/received-documents/{receivedId}
func HGetReceivedDocument(w http.ResponseWriter, r *http.Request) {
	user, ok := requesterFromRequest(w, r)
	if !ok || !requireOption(w, r, user, "GetReceivedDocument") {
		return
	}
	receivedID, err := pathID(r, "receivedId")
	var view *blinvoicereceived.ReceivedDocumentView
	if err == nil {
		view, err = blinvoicereceived.BGetReceivedDocument(user.CompanyID, receivedID)
	}
	if err != nil {
		status := writeError(w, err, "An internal error occurred while loading the document")
		if status == http.StatusInternalServerError {
			log.Printf("[HGetReceivedDocument] Failed: status=%d companyId=%s error=%v", status, user.CompanyID, err)
		}
		handlertracking.Record(r, "GetReceivedDocumentFailed", handlertracking.Details{"status": status, "receivedId": receivedID})
		return
	}
	handlertracking.Record(r, "GetReceivedDocument", handlertracking.Details{
		"receivedId": receivedID, "answerHaciendaStatus": view.AnswerHaciendaStatus, "events": len(view.Events),
	})
	writeResponse(w, http.StatusOK, "Received document.", view)
}
