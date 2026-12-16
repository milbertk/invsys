package invoicecashregisterininvsys

import (
	"net/http"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicecashregister"
	"github.com/milbertk/invsys/dataBasesLedger/invoicecashregister"
)

// HUpdateCashRegister saves a register (same body as HCreateCashRegister).
// The default can not be removed from a register (choose another default),
// and the codes of a register that issued documents can not change.
//
//	PUT /companies/{companyId}/invoicing/cash-registers/{registerId}
func HUpdateCashRegister(w http.ResponseWriter, r *http.Request) {
	companyID, user, ok := requesterFromRequest(w, r)
	if !ok {
		return
	}
	registerID, err := pathID(r, "registerId")
	var input blinvoicecashregister.RegisterInput
	if err == nil {
		err = decodeBody(r, &input)
	}
	var register *invoicecashregister.CashRegisterS
	if err == nil {
		register, err = blinvoicecashregister.BUpdateRegister(companyID, user, registerID, input)
	}
	if err != nil {
		failed(w, r, err, "UpdateCashRegister", "An internal error occurred while saving the cash register",
			handlertracking.Details{"cashRegisterId": registerID})
		return
	}
	handlertracking.Record(r, "UpdateCashRegister", handlertracking.Details{
		"cashRegisterId": register.CashRegisterID, "branchCode": register.BranchCode, "terminalCode": register.TerminalCode,
		"isDefault": register.IsDefault, "status": register.Status, "shiftControl": register.ShiftControl, // #51
	})
	writeResponse(w, http.StatusOK, "Cash register updated.", register)
}
