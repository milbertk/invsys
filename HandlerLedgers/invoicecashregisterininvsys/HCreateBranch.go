package invoicecashregisterininvsys

import (
	"net/http"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicecashregister"
)

// HCreateBranch creates a branch (sucursal) of the company.
//
//	POST /companies/{companyId}/invoicing/branches
//	{ "branchCode": "002", "name": "Heredia", "address": "...", "status": "ACTIVE" }
func HCreateBranch(w http.ResponseWriter, r *http.Request) {
	companyID, user, ok := requesterFromRequest(w, r)
	if !ok {
		return
	}
	var input blinvoicecashregister.BranchInput
	if err := decodeBody(r, &input); err != nil {
		failed(w, r, err, "CreateBranch", "An internal error occurred while reading the branch", nil)
		return
	}
	branch, err := blinvoicecashregister.BCreateBranch(companyID, user, input)
	if err != nil {
		failed(w, r, err, "CreateBranch", "An internal error occurred while saving the branch",
			handlertracking.Details{"branchCode": input.BranchCode})
		return
	}
	handlertracking.Record(r, "CreateBranch", handlertracking.Details{
		"branchId": branch.BranchID, "branchCode": branch.BranchCode, "status": branch.Status,
	})
	writeResponse(w, http.StatusCreated, "Branch created.", branch)
}
