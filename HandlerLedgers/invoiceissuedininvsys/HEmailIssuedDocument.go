package invoiceissuedininvsys

import (
	"log"
	"net/http"
	"strings"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoiceissued"
)

// HEmailIssuedDocument is "Resend e-mail" (invsys #24): e-mails an accepted
// document (PDF, signed XML and the answer of Hacienda) to the e-mails typed,
// or to the e-mails of the customer when "to" is empty.
//
//	POST /companies/{companyId}/invoicing/issued-documents/{issuedId}/email
//	{ "to": "ana@example.com, pagos@example.com" }
func HEmailIssuedDocument(w http.ResponseWriter, r *http.Request) {
	user, ok := requesterFromRequest(w, r)
	if !ok || !requireAnyOption(w, r, user, "EmailIssuedDocument", blinvoiceissued.ViewOptions...) {
		return
	}
	issuedID, err := pathID(r, "issuedId")
	var input blinvoiceissued.EmailInput
	if err == nil {
		err = decodeBody(r, &input)
	}
	var result *blinvoiceissued.SendingResultView
	if err == nil {
		result, err = blinvoiceissued.BEmailDocument(user.CompanyID, issuedID, input)
	}
	if err != nil {
		status := writeError(w, err, "An internal error occurred while sending the e-mail")
		if status == http.StatusInternalServerError {
			log.Printf("[HEmailIssuedDocument] Failed: status=%d companyId=%s issuedId=%d error=%v", status, user.CompanyID, issuedID, err)
		}
		handlertracking.Record(r, "EmailIssuedDocumentFailed", handlertracking.Details{"status": status, "issuedId": issuedID})
		return
	}
	details := sendingDetails(issuedID, result)
	details["typedAddresses"] = strings.TrimSpace(input.To) != ""
	handlertracking.Record(r, "EmailIssuedDocument", details)
	writeResponse(w, http.StatusOK, result.Message, result)
}
