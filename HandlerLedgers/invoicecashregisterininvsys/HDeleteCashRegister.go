package invoicecashregisterininvsys

import (
	"net/http"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicecashregister"
)

// HDeleteCashRegister deletes a register that was never used and is not the
// default (a used one is made inactive instead).
//
//	DELETE /companies/{companyId}/invoicing/cash-registers/{registerId}
func HDeleteCashRegister(w http.ResponseWriter, r *http.Request) {
	companyID, _, ok := requesterFromRequest(w, r)
	if !ok {
		return
	}
	registerID, err := pathID(r, "registerId")
	if err == nil {
		_, err = blinvoicecashregister.BDeleteRegister(companyID, registerID)
	}
	if err != nil {
		failed(w, r, err, "DeleteCashRegister", "An internal error occurred while deleting the cash register",
			handlertracking.Details{"cashRegisterId": registerID})
		return
	}
	handlertracking.Record(r, "DeleteCashRegister", handlertracking.Details{"cashRegisterId": registerID})
	writeResponse(w, http.StatusOK, "Cash register deleted.", map[string]int64{"cashRegisterId": registerID})
}
