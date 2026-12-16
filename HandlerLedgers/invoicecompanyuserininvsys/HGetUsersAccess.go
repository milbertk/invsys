package invoicecompanyuserininvsys

import (
	"log"
	"net/http"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicecompanyuser"
)

// HGetUsersAccess returns every active member of the company in AlephK with
// his invsys options, for the Permissions screen (OWNER / MANAGER only). It
// also refreshes the local copy (role, name, e-mail; removed = inactive).
//
//	GET /companies/{companyId}/invoicing/users-access
func HGetUsersAccess(w http.ResponseWriter, r *http.Request) {
	user, ok := requesterFromRequest(w, r)
	if !ok {
		return
	}

	result, err := blinvoicecompanyuser.BGetUsersAccess(user.CompanyID)
	if err != nil {
		status := writeError(w, err, "An internal error occurred while loading the users")
		log.Printf("[HGetUsersAccess] Failed: status=%d companyId=%s error=%v", status, user.CompanyID, err)
		handlertracking.Record(r, "GetInvoicingUsersAccessFailed", handlertracking.Details{"status": status})
		return
	}
	handlertracking.Record(r, "GetInvoicingUsersAccess", handlertracking.Details{
		"count":     result.Count,
		"activated": result.Activated,
		"updated":   result.Updated,
		"removed":   result.Removed,
	})
	writeResponse(w, http.StatusOK, "Users loaded.", result)
}
