package invoicecashregisterininvsys

import (
	"net/http"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicecashregister"
)

// HCancelCashMovement cancels a pickup or cash added of an open shift with a
// reason (invsys #33, owners and managers). The movement is never deleted.
//
//	POST /companies/{companyId}/invoicing/cash-movements/{movementId}/cancel
//	{ "reason": "typed twice" }
func HCancelCashMovement(w http.ResponseWriter, r *http.Request) {
	companyID, user, ok := requesterFromRequest(w, r)
	if !ok || !requireOption(w, r, companyID, user, "CancelCashMovement") {
		return
	}
	movementID, err := pathID(r, "movementId")
	var input blinvoicecashregister.CancelMovementInput
	if err == nil {
		err = decodeBody(r, &input)
	}
	var result *blinvoicecashregister.MovementResult
	if err == nil {
		result, err = blinvoicecashregister.BCancelMovement(companyID, user, movementID, input)
	}
	if err != nil {
		failed(w, r, err, "CancelCashMovement", "An internal error occurred while cancelling the cash movement",
			handlertracking.Details{"movementId": movementID})
		return
	}
	m := result.Movement
	handlertracking.Record(r, "CancelCashMovement", handlertracking.Details{
		"movementId": m.MovementID, "shiftId": m.ShiftID, "cashRegisterId": m.CashRegisterID,
		"movementType": m.MovementType, "currency": m.Currency, "amount": m.Amount,
	})
	writeResponse(w, http.StatusOK, "Cash movement cancelled.", result)
}
