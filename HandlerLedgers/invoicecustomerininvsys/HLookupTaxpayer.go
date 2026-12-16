package invoicecustomerininvsys

import (
	"log"
	"net/http"

	"github.com/gorilla/mux"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicecustomer"
)

// HLookupTaxpayer asks Hacienda for the name, situation and economic
// activities of a Costa Rica taxpayer (only companies with electronic invoice).
// A taxpayer that does not exist answers 200 with found = false.
//
//	GET /companies/{companyId}/invoicing/taxpayers/{identification}
func HLookupTaxpayer(w http.ResponseWriter, r *http.Request) {
	companyID, _, ok := requesterFromRequest(w, r)
	if !ok {
		return
	}
	identification := mux.Vars(r)["identification"]

	result, err := blinvoicecustomer.LookupTaxpayer(companyID, identification)
	if err != nil {
		status := writeError(w, err, "An internal error occurred while searching the taxpayer")
		log.Printf("[HLookupTaxpayer] Failed: status=%d error=%v", status, err)
		handlertracking.Record(r, "LookupTaxpayerFailed", handlertracking.Details{
			"identification": identification,
			"status":         status,
		})
		return
	}
	handlertracking.Record(r, "LookupTaxpayer", handlertracking.Details{
		"identification": result.Identification,
		"found":          result.Found,
		"activities":     len(result.Activities),
		"cached":         result.Cached,
	})
	message := "Taxpayer found."
	if !result.Found {
		message = "Hacienda has no taxpayer with this ID."
	}
	writeResponse(w, http.StatusOK, message, result)
}
