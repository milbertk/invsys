package invoicecashregisterininvsys

import (
	"net/http"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicecashregister"
)

// HGetCashRegisterSettings returns the company rules of the cash registers
// (invsys #33, owners and managers).
//
//	GET /companies/{companyId}/invoicing/cash-registers/settings
func HGetCashRegisterSettings(w http.ResponseWriter, r *http.Request) {
	companyID, _, ok := requesterFromRequest(w, r)
	if !ok {
		return
	}
	view, err := blinvoicecashregister.BGetRegisterSettings(companyID)
	if err != nil {
		failed(w, r, err, "GetCashRegisterSettings", "An internal error occurred while reading the cash register settings", nil)
		return
	}
	handlertracking.Record(r, "GetCashRegisterSettings", handlertracking.Details{"onlyAssignedUsers": view.OnlyAssignedUsers, "multiShift": view.MultiShift})
	writeResponse(w, http.StatusOK, "Cash register settings retrieved.", view)
}

// HSaveCashRegisterSettings saves the company rules of the cash registers
// (invsys #33, owners and managers). onlyAssignedUsers = true: a user
// without registers assigned can not use any register (owners and managers
// still use every register). multiShift = true (invsys #35): a cashier can
// keep open shifts on several registers, one per register. A rule left out
// keeps its value.
//
//	PUT /companies/{companyId}/invoicing/cash-registers/settings
//	{ "onlyAssignedUsers": true, "multiShift": false }
func HSaveCashRegisterSettings(w http.ResponseWriter, r *http.Request) {
	companyID, _, ok := requesterFromRequest(w, r)
	if !ok {
		return
	}
	var input blinvoicecashregister.RegisterSettingsInput
	err := decodeBody(r, &input)
	var view *blinvoicecashregister.RegisterSettings
	if err == nil {
		view, err = blinvoicecashregister.BSaveRegisterSettings(companyID, input)
	}
	if err != nil {
		failed(w, r, err, "SaveCashRegisterSettings", "An internal error occurred while saving the cash register settings", nil)
		return
	}
	handlertracking.Record(r, "SaveCashRegisterSettings", handlertracking.Details{"onlyAssignedUsers": view.OnlyAssignedUsers, "multiShift": view.MultiShift})
	writeResponse(w, http.StatusOK, "Cash register settings saved.", view)
}
