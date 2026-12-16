package invoiceissuedininvsys

import (
	"log"
	"net/http"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoiceissued"
)

// HGetIssuedReceivers returns up to 10 customers of the issued documents
// whose name or identification contains the text (autocomplete of the
// "Issued documents" window, invsys #22).
//
//	GET /companies/{companyId}/invoicing/issued-documents/receivers?q=text
func HGetIssuedReceivers(w http.ResponseWriter, r *http.Request) {
	user, ok := requesterFromRequest(w, r)
	if !ok || !requireAnyOption(w, r, user, "GetIssuedReceivers", blinvoiceissued.QueryOption) {
		return
	}
	list, err := blinvoiceissued.BSearchReceivers(user.CompanyID, r.URL.Query().Get("q"))
	if err != nil {
		status := writeError(w, err, "An internal error occurred while loading the customers")
		if status == http.StatusInternalServerError {
			log.Printf("[HGetIssuedReceivers] Failed: status=%d companyId=%s error=%v", status, user.CompanyID, err)
		}
		handlertracking.Record(r, "GetIssuedReceiversFailed", handlertracking.Details{"status": status})
		return
	}
	handlertracking.Record(r, "GetIssuedReceivers", handlertracking.Details{"filters": handlertracking.SearchFilters(r), "count": len(list)})
	writeResponse(w, http.StatusOK, "Customers loaded.", list)
}
