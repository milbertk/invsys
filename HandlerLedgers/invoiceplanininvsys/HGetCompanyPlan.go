package invoiceplanininvsys

import (
	"log"
	"net/http"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoiceplan"
)

// HGetCompanyPlan returns the plans of the company's invoice type (SIMPLE or
// ELECTRONIC), its current plan and the request pending activation.
//
//	GET /companies/{companyId}/invoicing/plan
func HGetCompanyPlan(w http.ResponseWriter, r *http.Request) {
	companyID, _, ok := requesterFromRequest(w, r)
	if !ok {
		return
	}

	view, err := blinvoiceplan.BGetCompanyPlan(companyID)
	if err != nil {
		status := writeError(w, err, "An internal error occurred while loading the invoicing plan")
		log.Printf("[HGetCompanyPlan] Failed: status=%d error=%v", status, err)
		return
	}
	pendingPlan := ""
	if view.PendingRequest != nil {
		pendingPlan = view.PendingRequest.PlanCode
	}
	handlertracking.Record(r, "GetInvoicingPlan", handlertracking.Details{
		"invoiceType": view.InvoiceType,
		"planCode":    view.Current.PlanCode,
		"active":      view.Current.Active,
		"pendingPlan": pendingPlan,
	})
	writeResponse(w, http.StatusOK, "Invoicing plan loaded.", view)
}
