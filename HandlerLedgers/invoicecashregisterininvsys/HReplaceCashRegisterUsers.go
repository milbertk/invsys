package invoicecashregisterininvsys

import (
	"net/http"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicecashregister"
)

// HReplaceCashRegisterUsers saves the users who can sell on a register (they
// must be members of the company). An empty list = nobody assigned.
//
//	PUT /companies/{companyId}/invoicing/cash-registers/{registerId}/users
//	{ "userIds": ["uid1", "uid2"] }
func HReplaceCashRegisterUsers(w http.ResponseWriter, r *http.Request) {
	companyID, user, ok := requesterFromRequest(w, r)
	if !ok {
		return
	}
	registerID, err := pathID(r, "registerId")
	var input blinvoicecashregister.RegisterUsersInput
	if err == nil {
		err = decodeBody(r, &input)
	}
	var view *blinvoicecashregister.RegisterView
	if err == nil {
		view, err = blinvoicecashregister.BReplaceRegisterUsers(companyID, user, registerID, input)
	}
	if err != nil {
		failed(w, r, err, "ReplaceCashRegisterUsers", "An internal error occurred while saving the users of the cash register",
			handlertracking.Details{"cashRegisterId": registerID, "users": len(input.UserIDs)})
		return
	}
	handlertracking.Record(r, "ReplaceCashRegisterUsers", handlertracking.Details{
		"cashRegisterId": registerID, "users": len(view.UserIDs),
	})
	writeResponse(w, http.StatusOK, "Users of the cash register saved.", view)
}
