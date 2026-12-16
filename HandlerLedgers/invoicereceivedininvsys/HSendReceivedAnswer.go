package invoicereceivedininvsys

import (
	"log"
	"net/http"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicereceived"
)

// HSendReceivedAnswer is "Send to Hacienda" (a saved answer becomes final
// and is sent) or "Send now" (an answer waiting or in ERROR) (invsys #39).
//
//	POST /companies/{companyId}/invoicing/received-documents/{receivedId}/answer/send
func HSendReceivedAnswer(w http.ResponseWriter, r *http.Request) {
	answerAction(w, r, "SendReceivedAnswer", blinvoicereceived.BSendAnswer)
}

// HCheckReceivedAnswer is "Check now": asks Hacienda for the answer (invsys #39).
//
//	POST /companies/{companyId}/invoicing/received-documents/{receivedId}/answer/check
func HCheckReceivedAnswer(w http.ResponseWriter, r *http.Request) {
	answerAction(w, r, "CheckReceivedAnswer", blinvoicereceived.BCheckAnswer)
}

// answerAction runs a button of the answer with its tracking.
func answerAction(w http.ResponseWriter, r *http.Request, action string,
	run func(companyID, userID string, receivedID int64) (*blinvoicereceived.AnswerResultView, error)) {
	user, ok := requesterFromRequest(w, r)
	if !ok || !requireOption(w, r, user, action) {
		return
	}
	receivedID, err := pathID(r, "receivedId")
	var result *blinvoicereceived.AnswerResultView
	if err == nil {
		result, err = run(user.CompanyID, user.UID, receivedID)
	}
	if err != nil {
		status := writeError(w, err, "An internal error occurred with the answer to Hacienda")
		if status == http.StatusInternalServerError {
			log.Printf("[%s] Failed: status=%d companyId=%s error=%v", action, status, user.CompanyID, err)
		}
		handlertracking.Record(r, action+"Failed", handlertracking.Details{"status": status, "receivedId": receivedID})
		return
	}
	details := handlertracking.Details{"receivedId": receivedID}
	if result.Document != nil {
		details["answerHaciendaStatus"] = result.Document.AnswerHaciendaStatus
		details["answerSendAttempts"] = result.Document.AnswerSendAttempts
	}
	handlertracking.Record(r, action, details)
	writeResponse(w, http.StatusOK, result.Message, result)
}
