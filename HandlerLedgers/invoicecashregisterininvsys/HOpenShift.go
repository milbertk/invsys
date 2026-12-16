package invoicecashregisterininvsys

import (
	"net/http"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicecashregister"
)

// HOpenShift opens a shift of the user on a register he can use, with the
// colones in the drawer.
//
//	POST /companies/{companyId}/invoicing/cash-registers/{registerId}/shifts
//	{ "openingCash": 50000, "notes": "" }
func HOpenShift(w http.ResponseWriter, r *http.Request) {
	companyID, user, ok := requesterFromRequest(w, r)
	if !ok || !requireOption(w, r, companyID, user, "OpenShift") {
		return
	}
	registerID, err := pathID(r, "registerId")
	var input blinvoicecashregister.OpenShiftInput
	if err == nil {
		err = decodeBody(r, &input)
	}
	var view *blinvoicecashregister.ShiftView
	if err == nil {
		view, err = blinvoicecashregister.BOpenShift(companyID, user, registerID, input)
	}
	if err != nil {
		failed(w, r, err, "OpenShift", "An internal error occurred while opening the shift",
			handlertracking.Details{"cashRegisterId": registerID})
		return
	}
	handlertracking.Record(r, "OpenShift", handlertracking.Details{
		"shiftId": view.ShiftID, "cashRegisterId": view.CashRegisterID, "openingCash": view.OpeningCash,
		"confirmSecondShift": input.ConfirmSecondShift, // #52
	})
	writeResponse(w, http.StatusCreated, "Shift opened.", view)
}
