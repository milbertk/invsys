package invoicecashregisterininvsys

import (
	"net/http"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicecashregister"
	"github.com/milbertk/invsys/dataBasesLedger/invoicecashregister"
)

// HUpdateBranch saves a branch (same body as HCreateBranch). Its code can not
// change after its registers issued documents.
//
//	PUT /companies/{companyId}/invoicing/branches/{branchId}
func HUpdateBranch(w http.ResponseWriter, r *http.Request) {
	companyID, user, ok := requesterFromRequest(w, r)
	if !ok {
		return
	}
	branchID, err := pathID(r, "branchId")
	var input blinvoicecashregister.BranchInput
	if err == nil {
		err = decodeBody(r, &input)
	}
	var branch *invoicecashregister.BranchS
	if err == nil {
		branch, err = blinvoicecashregister.BUpdateBranch(companyID, user, branchID, input)
	}
	if err != nil {
		failed(w, r, err, "UpdateBranch", "An internal error occurred while saving the branch",
			handlertracking.Details{"branchId": branchID})
		return
	}
	handlertracking.Record(r, "UpdateBranch", handlertracking.Details{
		"branchId": branch.BranchID, "branchCode": branch.BranchCode, "status": branch.Status,
	})
	writeResponse(w, http.StatusOK, "Branch updated.", branch)
}
