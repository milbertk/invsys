package invoicecashregisterininvsys

import (
	"net/http"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicecashregister"
)

// HGetShift returns one shift (an open one with its totals so far): the
// cashier, an owner or a manager.
//
//	GET /companies/{companyId}/invoicing/shifts/{shiftId}
func HGetShift(w http.ResponseWriter, r *http.Request) {
	companyID, user, ok := requesterFromRequest(w, r)
	if !ok || !requireOption(w, r, companyID, user, "GetShift") {
		return
	}
	shiftID, err := pathID(r, "shiftId")
	var view *blinvoicecashregister.ShiftView
	if err == nil {
		view, err = blinvoicecashregister.BGetShift(companyID, user, shiftID)
	}
	if err != nil {
		failed(w, r, err, "GetShift", "An internal error occurred while reading the shift",
			handlertracking.Details{"shiftId": shiftID})
		return
	}
	handlertracking.Record(r, "GetShift", handlertracking.Details{"shiftId": view.ShiftID, "status": view.Status})
	writeResponse(w, http.StatusOK, "Shift retrieved.", view)
}
