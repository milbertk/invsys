package invoiceissuedininvsys

import (
	"log"
	"net/http"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoiceissued"
)

// HCheckIssuedDocument is "Check now" (invsys #24): asks Hacienda for the
// answer of a sent document (SENT, PROCESSING or ERROR) and saves it.
//
//	POST /companies/{companyId}/invoicing/issued-documents/{issuedId}/check
func HCheckIssuedDocument(w http.ResponseWriter, r *http.Request) {
	user, ok := requesterFromRequest(w, r)
	if !ok || !requireAnyOption(w, r, user, "CheckIssuedDocument", blinvoiceissued.ViewOptions...) {
		return
	}
	issuedID, err := pathID(r, "issuedId")
	var result *blinvoiceissued.SendingResultView
	if err == nil {
		result, err = blinvoiceissued.BCheckDocument(user.CompanyID, issuedID)
	}
	if err != nil {
		status := writeError(w, err, "An internal error occurred while asking Hacienda")
		if status == http.StatusInternalServerError {
			log.Printf("[HCheckIssuedDocument] Failed: status=%d companyId=%s issuedId=%d error=%v", status, user.CompanyID, issuedID, err)
		}
		handlertracking.Record(r, "CheckIssuedDocumentFailed", handlertracking.Details{"status": status, "issuedId": issuedID})
		return
	}
	handlertracking.Record(r, "CheckIssuedDocument", sendingDetails(issuedID, result))
	writeResponse(w, http.StatusOK, result.Message, result)
}
