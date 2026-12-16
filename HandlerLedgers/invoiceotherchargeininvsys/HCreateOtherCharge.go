package invoiceotherchargeininvsys

import (
	"log"
	"net/http"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoiceothercharge"
)

// HCreateOtherCharge creates a charge with the rules of the company's billing mode.
//
//	POST /companies/{companyId}/invoicing/other-charges
//	body: { chargeType? (HACIENDA), otherTypeName? (99), name, calculation, percentage? | amount?,
//	        currency?, thirdPartyIdType?, thirdPartyIdNumber?, thirdPartyName? (04),
//	        applyByDefault?, status? }
func HCreateOtherCharge(w http.ResponseWriter, r *http.Request) {
	companyID, user, ok := requesterFromRequest(w, r)
	if !ok {
		return
	}
	var body blinvoiceothercharge.ChargeInput
	if err := decodeBody(r, &body); err != nil {
		writeResponse(w, http.StatusBadRequest, err.Error(), nil)
		return
	}

	result, err := blinvoiceothercharge.BCreateCharge(companyID, user, body)
	if err != nil {
		status := writeError(w, err, "An internal error occurred while saving the charge")
		log.Printf("[HCreateOtherCharge] Failed: status=%d error=%v", status, err)
		handlertracking.Record(r, "CreateInvoicingOtherChargeFailed", handlertracking.Details{
			"chargeType": body.ChargeType,
			"name":       body.Name,
			"status":     status,
		})
		return
	}
	c := result.Charge
	handlertracking.Record(r, "CreateInvoicingOtherCharge", handlertracking.Details{
		"chargeId":       c.ChargeID,
		"chargeType":     c.ChargeType,
		"name":           c.Name,
		"calculation":    c.Calculation,
		"percentage":     c.Percentage,
		"amount":         c.Amount,
		"applyByDefault": c.ApplyByDefault,
		"billingMode":    result.BillingMode,
	})
	writeResponse(w, http.StatusCreated, "Charge created.", result)
}
