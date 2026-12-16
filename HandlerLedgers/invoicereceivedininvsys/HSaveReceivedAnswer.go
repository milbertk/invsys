package invoicereceivedininvsys

import (
	"log"
	"net/http"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicereceived"
)

// HSaveReceivedAnswer saves the answer of the company to a received document
// and, with "send": true, sends it to Hacienda (invsys #39).
//
//	POST /companies/{companyId}/invoicing/received-documents/{receivedId}/answer
//	{ "messageType": "05|06|07", "reason": "...", "taxCreditCondition": "01".."05",
//	  "creditPercent": 80, "send": false,
//	  "lines": [{ "kind": "LINE", "number": 1, "percent": 50, "quantity": 2 }] }
//	(lines: only for 06, invsys #20; the amounts and the VAT credit are
//	calculated by the server; creditPercent: conditions 02 and 05)
func HSaveReceivedAnswer(w http.ResponseWriter, r *http.Request) {
	user, ok := requesterFromRequest(w, r)
	if !ok || !requireOption(w, r, user, "SaveReceivedDocumentAnswer") {
		return
	}
	receivedID, err := pathID(r, "receivedId")
	var input blinvoicereceived.AnswerInput
	if err == nil {
		err = decodeBody(r, &input)
	}
	var view *blinvoicereceived.ReceivedDocumentView
	if err == nil {
		view, err = blinvoicereceived.BSaveAnswer(user.CompanyID, user.UID, receivedID, input)
	}
	if err != nil {
		status := writeError(w, err, "An internal error occurred while saving the answer")
		if status == http.StatusInternalServerError {
			log.Printf("[HSaveReceivedAnswer] Failed: status=%d companyId=%s error=%v", status, user.CompanyID, err)
		}
		handlertracking.Record(r, "SaveReceivedDocumentAnswerFailed", handlertracking.Details{"status": status, "receivedId": receivedID})
		return
	}
	handlertracking.Record(r, "SaveReceivedDocumentAnswer", handlertracking.Details{
		"receivedId": receivedID, "key": view.DocumentKey, "messageType": input.MessageType, "status": view.Status,
		"acceptedAmount": view.AcceptedAmount, "acceptedTax": view.AcceptedTax, "acceptedTotal": view.AcceptedTotal,
		"chosenItems": len(input.Lines), "taxCreditCondition": input.TaxCreditCondition, "creditTax": view.CreditTax,
		"send": input.Send, "answerHaciendaStatus": view.AnswerHaciendaStatus,
	})
	message := "Answer saved (not sent to Hacienda yet)."
	if input.Send {
		message = "Answer saved; invsys sends it to Hacienda now."
	}
	writeResponse(w, http.StatusOK, message, view)
}
