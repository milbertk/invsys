package invoiceissuedininvsys

import (
	"log"
	"net/http"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoiceissued"
)

// HSendIssuedDocument is "Send now" (invsys #24): signs the document with the
// .p12 of the company and sends it to Hacienda now (a document not sent yet,
// or one with ERROR). The answer has the message and the document; when
// Hacienda does not answer, invsys keeps trying by itself.
//
//	POST /companies/{companyId}/invoicing/issued-documents/{issuedId}/send
func HSendIssuedDocument(w http.ResponseWriter, r *http.Request) {
	user, ok := requesterFromRequest(w, r)
	if !ok || !requireAnyOption(w, r, user, "SendIssuedDocument", blinvoiceissued.ViewOptions...) {
		return
	}
	issuedID, err := pathID(r, "issuedId")
	var result *blinvoiceissued.SendingResultView
	if err == nil {
		result, err = blinvoiceissued.BSendDocument(user.CompanyID, issuedID)
	}
	if err != nil {
		status := writeError(w, err, "An internal error occurred while sending the document")
		if status == http.StatusInternalServerError {
			log.Printf("[HSendIssuedDocument] Failed: status=%d companyId=%s issuedId=%d error=%v", status, user.CompanyID, issuedID, err)
		}
		handlertracking.Record(r, "SendIssuedDocumentFailed", handlertracking.Details{"status": status, "issuedId": issuedID})
		return
	}
	handlertracking.Record(r, "SendIssuedDocument", sendingDetails(issuedID, result))
	writeResponse(w, http.StatusOK, result.Message, result)
}

// sendingDetails is the tracking of the sending buttons (no secrets, no e-mail addresses).
func sendingDetails(issuedID int64, result *blinvoiceissued.SendingResultView) handlertracking.Details {
	details := handlertracking.Details{"issuedId": issuedID}
	if d := result.Document; d != nil {
		details["key"] = keyOf(d.DocumentKey)
		details["haciendaStatus"] = d.HaciendaStatus
		details["sendAttempts"] = d.SendAttempts
		details["hasError"] = d.LastError != nil
		details["emailAttempts"] = d.EmailAttempts
		details["emailed"] = d.EmailSentAt != nil
	}
	return details
}
