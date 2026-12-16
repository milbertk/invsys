package invoicecashregisterininvsys

import (
	"net/http"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicecashregister"
)

// HCreateCashRegister creates a register (terminal / punto de venta) in a
// branch. isDefault moves the default mark (and the Company configuration
// codes) to it.
//
//	POST /companies/{companyId}/invoicing/cash-registers
//	{ "branchId": 1, "terminalCode": "00002", "name": "Caja 2", "isDefault": false, "status": "ACTIVE" }
func HCreateCashRegister(w http.ResponseWriter, r *http.Request) {
	companyID, user, ok := requesterFromRequest(w, r)
	if !ok {
		return
	}
	var input blinvoicecashregister.RegisterInput
	if err := decodeBody(r, &input); err != nil {
		failed(w, r, err, "CreateCashRegister", "An internal error occurred while reading the cash register", nil)
		return
	}
	register, err := blinvoicecashregister.BCreateRegister(companyID, user, input)
	if err != nil {
		failed(w, r, err, "CreateCashRegister", "An internal error occurred while saving the cash register",
			handlertracking.Details{"branchId": input.BranchID, "terminalCode": input.TerminalCode})
		return
	}
	handlertracking.Record(r, "CreateCashRegister", handlertracking.Details{
		"cashRegisterId": register.CashRegisterID, "branchCode": register.BranchCode, "terminalCode": register.TerminalCode,
		"isDefault": register.IsDefault, "status": register.Status, "shiftControl": register.ShiftControl, // #51
	})
	writeResponse(w, http.StatusCreated, "Cash register created.", register)
}
