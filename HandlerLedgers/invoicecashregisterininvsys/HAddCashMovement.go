package invoicecashregisterininvsys

import (
	"net/http"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicecashregister"
)

// HAddCashMovement saves a cash pickup (money to the safe) or cash added on
// an open shift (invsys #33): its cashier, an owner or a manager. A pickup
// can not be more than the expected cash of its currency (409).
//
//	POST /companies/{companyId}/invoicing/shifts/{shiftId}/movements
//	{ "movementType": "PICKUP", "currency": "CRC", "amount": 150000, "handedTo": "Ana", "notes": "" }
func HAddCashMovement(w http.ResponseWriter, r *http.Request) {
	companyID, user, ok := requesterFromRequest(w, r)
	if !ok || !requireOption(w, r, companyID, user, "AddCashMovement") {
		return
	}
	shiftID, err := pathID(r, "shiftId")
	var input blinvoicecashregister.MovementInput
	if err == nil {
		err = decodeBody(r, &input)
	}
	var result *blinvoicecashregister.MovementResult
	if err == nil {
		result, err = blinvoicecashregister.BAddMovement(companyID, user, shiftID, input)
	}
	if err != nil {
		failed(w, r, err, "AddCashMovement", "An internal error occurred while saving the cash movement",
			handlertracking.Details{"shiftId": shiftID, "movementType": input.MovementType})
		return
	}
	m := result.Movement
	handlertracking.Record(r, "AddCashMovement", handlertracking.Details{
		"movementId": m.MovementID, "shiftId": m.ShiftID, "cashRegisterId": m.CashRegisterID,
		"movementType": m.MovementType, "currency": m.Currency, "amount": m.Amount,
	})
	writeResponse(w, http.StatusCreated, "Cash movement saved.", result)
}
