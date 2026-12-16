package invoiceotherchargeininvsys

import (
	"log"
	"net/http"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoiceothercharge"
)

// HDeleteOtherCharge deletes a charge of the company. Issued invoices keep
// their own copy of each charge, so they are not affected.
//
//	DELETE /companies/{companyId}/invoicing/other-charges/{chargeId}
func HDeleteOtherCharge(w http.ResponseWriter, r *http.Request) {
	companyID, _, ok := requesterFromRequest(w, r)
	if !ok {
		return
	}
	chargeID, ok := chargeIDFromPath(w, r)
	if !ok {
		return
	}

	deleted, err := blinvoiceothercharge.BDeleteCharge(companyID, chargeID)
	if err != nil {
		status := writeError(w, err, "An internal error occurred while deleting the charge")
		log.Printf("[HDeleteOtherCharge] Failed: status=%d chargeId=%d error=%v", status, chargeID, err)
		handlertracking.Record(r, "DeleteInvoicingOtherChargeFailed", handlertracking.Details{
			"chargeId": chargeID,
			"status":   status,
		})
		return
	}
	handlertracking.Record(r, "DeleteInvoicingOtherCharge", handlertracking.Details{
		"chargeId":   deleted.ChargeID,
		"chargeType": deleted.ChargeType,
		"name":       deleted.Name,
	})
	writeResponse(w, http.StatusOK, "Charge deleted.", map[string]interface{}{
		"chargeId": deleted.ChargeID,
		"name":     deleted.Name,
	})
}
