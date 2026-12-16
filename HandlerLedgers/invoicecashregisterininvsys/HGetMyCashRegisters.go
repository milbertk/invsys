package invoicecashregisterininvsys

import (
	"net/http"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicecashregister"
)

// HGetMyCashRegisters returns the registers the user can issue on, the one
// the screens choose first and his open shift (the document forms use it).
//
//	GET /companies/{companyId}/invoicing/cash-registers/mine
func HGetMyCashRegisters(w http.ResponseWriter, r *http.Request) {
	companyID, user, ok := requesterFromRequest(w, r)
	if !ok {
		return
	}
	view, err := blinvoicecashregister.BGetMyRegisters(companyID, user)
	if err != nil {
		failed(w, r, err, "GetMyCashRegisters", "An internal error occurred while reading your cash registers", nil)
		return
	}
	details := handlertracking.Details{"count": len(view.Registers), "suggestedRegisterId": view.SuggestedRegisterID}
	if view.OpenShift != nil {
		details["openShiftId"] = view.OpenShift.ShiftID
	}
	handlertracking.Record(r, "GetMyCashRegisters", details)
	writeResponse(w, http.StatusOK, "Cash registers retrieved.", view)
}
