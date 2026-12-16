package invoicecashregisterininvsys

import (
	"net/http"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicecashregister"
)

// HGetBranches returns the branches of the company with their registers count.
//
//	GET /companies/{companyId}/invoicing/branches
func HGetBranches(w http.ResponseWriter, r *http.Request) {
	companyID, _, ok := requesterFromRequest(w, r)
	if !ok {
		return
	}
	view, err := blinvoicecashregister.BGetBranches(companyID)
	if err != nil {
		failed(w, r, err, "GetBranches", "An internal error occurred while reading the branches", nil)
		return
	}
	handlertracking.Record(r, "GetBranches", handlertracking.Details{"count": view.Count})
	writeResponse(w, http.StatusOK, "Branches retrieved.", view)
}
