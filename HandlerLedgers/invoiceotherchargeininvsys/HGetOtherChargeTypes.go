package invoiceotherchargeininvsys

import (
	"log"
	"net/http"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoiceothercharge"
)

// HGetOtherChargeTypes returns the types of other charges (Hacienda v4.4
// TipoDocumentoOC) from tbl_inv_other_charge_type (invsys #12, 2026-11-28).
// The types are changed with SQL only (sql/08); cached 5 minutes.
//
//	GET /companies/{companyId}/invoicing/other-charge-types?status=ACTIVE|ALL   (any member)
func HGetOtherChargeTypes(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := requesterFromRequest(w, r); !ok {
		return
	}
	status := r.URL.Query().Get("status")

	view, err := blinvoiceothercharge.BGetChargeTypes(status)
	if err != nil {
		code := writeError(w, err, "An internal error occurred while loading the charge types")
		log.Printf("[HGetOtherChargeTypes] Failed: status=%d error=%v", code, err)
		handlertracking.Record(r, "GetInvoicingOtherChargeTypesFailed", handlertracking.Details{
			"statusFilter": status,
			"status":       code,
		})
		return
	}
	handlertracking.Record(r, "GetInvoicingOtherChargeTypes", handlertracking.Details{
		"count":        view.Count,
		"statusFilter": status,
		"cached":       view.Cached,
	})
	writeResponse(w, http.StatusOK, "Charge types loaded.", view)
}
