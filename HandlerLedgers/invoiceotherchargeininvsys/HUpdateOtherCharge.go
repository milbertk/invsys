package invoiceotherchargeininvsys

import (
	"log"
	"net/http"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoiceothercharge"
)

// HUpdateOtherCharge saves a charge of the company (same body as HCreateOtherCharge).
//
//	PUT /companies/{companyId}/invoicing/other-charges/{chargeId}
func HUpdateOtherCharge(w http.ResponseWriter, r *http.Request) {
	companyID, user, ok := requesterFromRequest(w, r)
	if !ok {
		return
	}
	chargeID, ok := chargeIDFromPath(w, r)
	if !ok {
		return
	}
	var body blinvoiceothercharge.ChargeInput
	if err := decodeBody(r, &body); err != nil {
		writeResponse(w, http.StatusBadRequest, err.Error(), nil)
		return
	}

	result, err := blinvoiceothercharge.BUpdateCharge(companyID, chargeID, user, body)
	if err != nil {
		status := writeError(w, err, "An internal error occurred while saving the charge")
		log.Printf("[HUpdateOtherCharge] Failed: status=%d chargeId=%d error=%v", status, chargeID, err)
		handlertracking.Record(r, "UpdateInvoicingOtherChargeFailed", handlertracking.Details{
			"chargeId": chargeID,
			"status":   status,
		})
		return
	}
	c := result.Charge
	handlertracking.Record(r, "UpdateInvoicingOtherCharge", handlertracking.Details{
		"chargeId":       c.ChargeID,
		"chargeType":     c.ChargeType,
		"name":           c.Name,
		"calculation":    c.Calculation,
		"percentage":     c.Percentage,
		"amount":         c.Amount,
		"applyByDefault": c.ApplyByDefault,
		"status":         c.Status,
		"billingMode":    result.BillingMode,
	})
	writeResponse(w, http.StatusOK, "Charge updated.", result)
}
