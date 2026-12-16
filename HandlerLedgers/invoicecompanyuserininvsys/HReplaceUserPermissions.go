package invoicecompanyuserininvsys

import (
	"log"
	"net/http"
	"strings"

	"github.com/gorilla/mux"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicecompanyuser"
)

// replacePermissionsBody is the body of PUT .../users/{userId}/permissions.
type replacePermissionsBody struct {
	Permissions []string `json:"permissions"`
}

// HReplaceUserPermissions saves the invsys options of a member (the whole
// list; [] = no options) and adds him to the local users table when missing
// (OWNER / MANAGER only; owners and managers can not be changed: 409).
//
//	PUT /companies/{companyId}/invoicing/users/{userId}/permissions
func HReplaceUserPermissions(w http.ResponseWriter, r *http.Request) {
	user, ok := requesterFromRequest(w, r)
	if !ok {
		return
	}
	targetUserID := strings.TrimSpace(mux.Vars(r)["userId"])
	var body replacePermissionsBody
	if err := decodeBody(r, &body); err != nil {
		writeResponse(w, http.StatusBadRequest, err.Error(), nil)
		return
	}

	result, err := blinvoicecompanyuser.BReplaceUserPermissions(user.CompanyID, user.UID, targetUserID, body.Permissions)
	if err != nil {
		status := writeError(w, err, "An internal error occurred while saving the permissions")
		log.Printf("[HReplaceUserPermissions] Failed: status=%d targetUserId=%s error=%v", status, targetUserID, err)
		handlertracking.Record(r, "ReplaceInvoicingUserPermissionsFailed", handlertracking.Details{
			"targetUserId": targetUserID,
			"status":       status,
		})
		return
	}
	handlertracking.Record(r, "ReplaceInvoicingUserPermissions", handlertracking.Details{
		"targetUserId": targetUserID,
		"added":        result.Added,
		"permissions":  result.User.Permissions,
	})
	writeResponse(w, http.StatusOK, "Permissions saved.", result)
}
