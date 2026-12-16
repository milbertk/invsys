package invoicecashregisterininvsys

import (
	"net/http"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicecashregister"
)

// HCloseShift closes an open shift with the cash count (the cashier, an owner
// or a manager): expected cash, counted cash and the difference are saved
// with the totals of the shift.
//
//	POST /companies/{companyId}/invoicing/shifts/{shiftId}/close
//	{ "countedCash": 152500, "countedCashUsd": null, "notes": "" }
func HCloseShift(w http.ResponseWriter, r *http.Request) {
	companyID, user, ok := requesterFromRequest(w, r)
	if !ok || !requireOption(w, r, companyID, user, "CloseShift") {
		return
	}
	shiftID, err := pathID(r, "shiftId")
	var input blinvoicecashregister.CloseShiftInput
	if err == nil {
		err = decodeBody(r, &input)
	}
	var view *blinvoicecashregister.ShiftView
	if err == nil {
		view, err = blinvoicecashregister.BCloseShift(companyID, user, shiftID, input)
	}
	if err != nil {
		failed(w, r, err, "CloseShift", "An internal error occurred while closing the shift",
			handlertracking.Details{"shiftId": shiftID})
		return
	}
	handlertracking.Record(r, "CloseShift", handlertracking.Details{
		"shiftId": view.ShiftID, "cashRegisterId": view.CashRegisterID, "documents": view.DocumentCount,
		"expectedCash": view.ExpectedCash, "countedCash": view.CountedCash, "cashDifference": view.CashDifference,
	})
	writeResponse(w, http.StatusOK, "Shift closed.", view)
}
