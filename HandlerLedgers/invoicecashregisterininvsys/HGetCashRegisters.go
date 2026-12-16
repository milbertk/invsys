package invoicecashregisterininvsys

import (
	"net/http"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicecashregister"
)

// HGetCashRegisters returns the registers of the company with their users and
// open shifts (the first register is created when the company has none).
//
//	GET /companies/{companyId}/invoicing/cash-registers
func HGetCashRegisters(w http.ResponseWriter, r *http.Request) {
	companyID, _, ok := requesterFromRequest(w, r)
	if !ok {
		return
	}
	view, err := blinvoicecashregister.BGetRegisters(companyID)
	if err != nil {
		failed(w, r, err, "GetCashRegisters", "An internal error occurred while reading the cash registers", nil)
		return
	}
	handlertracking.Record(r, "GetCashRegisters", handlertracking.Details{"count": view.Count})
	writeResponse(w, http.StatusOK, "Cash registers retrieved.", view)
}
