package invoicecompanyininvsys

import (
	"log"
	"net/http"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicecompany"
)

// HDeleteP12 removes the saved P12 key of a Costa Rica company (invsys #5),
// e.g. a wrong or old key. The company data and the ATV user/password stay.
//
//	DELETE /companies/{companyId}/invoicing/setup/hacienda/p12
func HDeleteP12(w http.ResponseWriter, r *http.Request) {
	if !methodAllowed(w, r, http.MethodDelete) {
		return
	}
	companyID := companyFromRequest(w, r)
	if companyID == "" {
		return
	}

	result, err := blinvoicecompany.BDeleteP12(companyID)
	if err != nil {
		status := writeError(w, err, "An internal error occurred while removing the P12 key")
		log.Printf("[HDeleteP12] Failed: status=%d error=%v", status, err)
		return
	}
	details := handlertracking.Details{"removed": result.Removed}
	if result.Setup != nil {
		details["ready"] = result.Setup.Ready
	}
	handlertracking.Record(r, "DeleteP12", details)

	message := "P12 key removed."
	if !result.Removed {
		message = "There was no P12 key to remove."
	}
	writeResponse(w, http.StatusOK, message, result)
}
