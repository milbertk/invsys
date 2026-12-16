package invoicecashregisterininvsys

import (
	"net/http"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicecashregister"
)

// HDeleteBranch deletes a branch without registers (a used one is made
// inactive instead).
//
//	DELETE /companies/{companyId}/invoicing/branches/{branchId}
func HDeleteBranch(w http.ResponseWriter, r *http.Request) {
	companyID, _, ok := requesterFromRequest(w, r)
	if !ok {
		return
	}
	branchID, err := pathID(r, "branchId")
	if err == nil {
		_, err = blinvoicecashregister.BDeleteBranch(companyID, branchID)
	}
	if err != nil {
		failed(w, r, err, "DeleteBranch", "An internal error occurred while deleting the branch",
			handlertracking.Details{"branchId": branchID})
		return
	}
	handlertracking.Record(r, "DeleteBranch", handlertracking.Details{"branchId": branchID})
	writeResponse(w, http.StatusOK, "Branch deleted.", map[string]int64{"branchId": branchID})
}
