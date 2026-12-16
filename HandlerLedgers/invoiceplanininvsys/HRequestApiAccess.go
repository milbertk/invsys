package invoiceplanininvsys

import (
	"log"
	"net/http"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoiceplan"
)

// HRequestApiAccess saves an API access request (no plan) and emails sales +
// the customer.
//
//	POST /companies/{companyId}/invoicing/api-request
//	body: { contactName, contactEmail, contactPhone?, preferredContact?, message?, language? }
func HRequestApiAccess(w http.ResponseWriter, r *http.Request) {
	companyID, user, ok := requesterFromRequest(w, r)
	if !ok {
		return
	}
	var body blinvoiceplan.ContactInput
	if err := decodeBody(r, &body); err != nil {
		writeResponse(w, http.StatusBadRequest, err.Error(), nil)
		return
	}
	body.Language = languageOf(r, body.Language)

	result, err := blinvoiceplan.BRequestAPI(companyID, user, body)
	if err != nil {
		status := writeError(w, err, "An internal error occurred while saving the API request")
		log.Printf("[HRequestApiAccess] Failed: status=%d error=%v", status, err)
		handlertracking.Record(r, "RequestInvoicingApiFailed", handlertracking.Details{"status": status})
		return
	}
	handlertracking.Record(r, "RequestInvoicingApi", handlertracking.Details{
		"requestCode":     result.RequestCode,
		"emailsScheduled": result.EmailsScheduled,
	})
	writeResponse(w, http.StatusCreated, "API access request sent.", result)
}
