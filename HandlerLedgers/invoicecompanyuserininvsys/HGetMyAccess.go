package invoicecompanyuserininvsys

import (
	"log"
	"net/http"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicecompanyuser"
)

// HGetMyAccess returns the invsys access of the CURRENT user in the company
// ({ role, fullAccess, permissions, inInvsys, sync }) and keeps the local
// users table in sync: an OWNER / MANAGER is added when missing (or only
// checked); the role, name and e-mail are refreshed from AlephK.
//
//	GET /companies/{companyId}/invoicing/my-access
func HGetMyAccess(w http.ResponseWriter, r *http.Request) {
	user, ok := requesterFromRequest(w, r)
	if !ok {
		return
	}

	result, err := blinvoicecompanyuser.BGetMyAccess(user.CompanyID, user.UID, user.Email, user.Role)
	if err != nil {
		status := writeError(w, err, "An internal error occurred while reading your access")
		log.Printf("[HGetMyAccess] Failed: status=%d companyId=%s error=%v", status, user.CompanyID, err)
		handlertracking.Record(r, "GetInvoicingMyAccessFailed", handlertracking.Details{"status": status})
		return
	}
	handlertracking.Record(r, "GetInvoicingMyAccess", handlertracking.Details{
		"fullAccess":       result.FullAccess,
		"permissionsCount": len(result.Permissions),
		"sync":             result.Sync,
	})
	writeResponse(w, http.StatusOK, "Access retrieved.", result)
}
