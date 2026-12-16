package invoicereceivedininvsys

import (
	"log"
	"net/http"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicereceived"
)

// HGetReceivedIssuers returns up to 10 suppliers of the received documents
// for the autocomplete of the filter (invsys #17).
//
//	GET /companies/{companyId}/invoicing/received-documents/issuers?q=text
func HGetReceivedIssuers(w http.ResponseWriter, r *http.Request) {
	user, ok := requesterFromRequest(w, r)
	if !ok || !requireOption(w, r, user, "GetReceivedIssuers") {
		return
	}
	list, err := blinvoicereceived.BSearchIssuers(user.CompanyID, r.URL.Query().Get("q"))
	if err != nil {
		status := writeError(w, err, "An internal error occurred while searching the suppliers")
		if status == http.StatusInternalServerError {
			log.Printf("[HGetReceivedIssuers] Failed: status=%d companyId=%s error=%v", status, user.CompanyID, err)
		}
		handlertracking.Record(r, "GetReceivedIssuersFailed", handlertracking.Details{"status": status})
		return
	}
	handlertracking.Record(r, "GetReceivedIssuers", handlertracking.Details{
		"filters": handlertracking.SearchFilters(r),
		"count":   len(list),
	})
	writeResponse(w, http.StatusOK, "Suppliers loaded.", list)
}
