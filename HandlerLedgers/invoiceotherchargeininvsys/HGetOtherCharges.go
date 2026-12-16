package invoiceotherchargeininvsys

import (
	"log"
	"net/http"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoiceothercharge"
)

// HGetOtherCharges returns the charges of the company and its billing mode.
//
//	GET /companies/{companyId}/invoicing/other-charges?status=ACTIVE|INACTIVE|ALL
func HGetOtherCharges(w http.ResponseWriter, r *http.Request) {
	companyID, _, ok := requesterFromRequest(w, r)
	if !ok {
		return
	}
	status := r.URL.Query().Get("status")

	view, err := blinvoiceothercharge.BGetCharges(companyID, status)
	if err != nil {
		code := writeError(w, err, "An internal error occurred while loading the charges")
		log.Printf("[HGetOtherCharges] Failed: status=%d error=%v", code, err)
		handlertracking.Record(r, "GetInvoicingOtherChargesFailed", handlertracking.Details{
			"status": code,
		})
		return
	}
	handlertracking.Record(r, "GetInvoicingOtherCharges", handlertracking.Details{
		"billingMode":  view.BillingMode,
		"count":        view.Count,
		"statusFilter": status,
	})
	writeResponse(w, http.StatusOK, "Charges loaded.", view)
}
