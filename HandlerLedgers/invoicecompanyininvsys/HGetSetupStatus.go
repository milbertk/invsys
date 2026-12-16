package invoicecompanyininvsys

import (
	"log"
	"net/http"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicecompany"
)

// HGetSetupStatus returns the invoicing setup of the company and what is
// still missing (the wizard starts here).
//
//	GET /companies/{companyId}/invoicing/setup
func HGetSetupStatus(w http.ResponseWriter, r *http.Request) {
	if !methodAllowed(w, r, http.MethodGet) {
		return
	}
	companyID := companyFromRequest(w, r)
	if companyID == "" {
		return
	}

	setup, err := blinvoicecompany.BGetSetupStatus(companyID)
	if err != nil {
		status := writeError(w, err, "An internal error occurred while loading the invoicing setup")
		log.Printf("[HGetSetupStatus] Failed: status=%d error=%v", status, err)
		return
	}
	handlertracking.Record(r, "GetInvoicingSetup", handlertracking.Details{
		"activated": setup.Activated,
		"country":   setup.InvoicingCountry,
		"ready":     setup.Ready,
		"missing":   setup.Missing,
		"p12Status": p12StatusOf(setup), // invsys #9
	})
	writeResponse(w, http.StatusOK, "Invoicing setup loaded.", setup)
}
