package invoicekeystatusininvsys

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"

	"github.com/milbertk/security"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicecompanyuser"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicekeystatus"
)

// Check a key (invsys #18, 2026-12-02): the status at Hacienda of any
// electronic document, by its key (clave numérica).
//
//	GET /companies/{companyId}/invoicing/key-status?key=<50 digits>   (option)
//
// "option" = INV_KEY_STATUS_ACCESS (OWNER / MANAGER always have it). User,
// company and role come from the security middleware, never from the request.

const keyStatusOption = "INV_KEY_STATUS_ACCESS"

// KeyStatusResponse is the standard JSON envelope of these handlers (same as shao).
type KeyStatusResponse struct {
	Status  string      `json:"status"`
	Message string      `json:"message"`
	Result  interface{} `json:"result,omitempty"`
}

func writeResponse(w http.ResponseWriter, status int, message string, result interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(KeyStatusResponse{Status: http.StatusText(status), Message: message, Result: result})
}

// errorStatus maps a business error to an HTTP status code.
func errorStatus(err error) int {
	switch {
	case err == nil:
		return http.StatusOK
	case errors.Is(err, blinvoicekeystatus.ErrTooManyChecks):
		return http.StatusTooManyRequests
	case errors.Is(err, blinvoicekeystatus.ErrUnavailable):
		return http.StatusServiceUnavailable
	case errors.Is(err, blinvoicekeystatus.ErrNotHacienda),
		errors.Is(err, blinvoicekeystatus.ErrNoCredentials),
		errors.Is(err, blinvoicekeystatus.ErrBadCredentials),
		errors.Is(err, blinvoicekeystatus.ErrNotAllowed):
		return http.StatusConflict
	case strings.HasPrefix(strings.ToLower(err.Error()), "invalid"):
		return http.StatusBadRequest
	default:
		return http.StatusInternalServerError
	}
}

// writeError answers a failed business operation (internal details hidden).
func writeError(w http.ResponseWriter, err error, internalMessage string) int {
	status := errorStatus(err)
	message := strings.TrimPrefix(err.Error(), "invalid: ")
	switch status {
	case http.StatusInternalServerError:
		message = internalMessage
	case http.StatusServiceUnavailable:
		message = blinvoicekeystatus.ErrUnavailable.Error() // the technical part stays in the log
	}
	writeResponse(w, status, message, nil)
	return status
}

// requester is the validated user of the request.
type requester struct {
	CompanyID string
	UID       string
	Role      string
}

// requesterFromRequest returns the validated company, user and role, or
// answers 401/403.
func requesterFromRequest(w http.ResponseWriter, r *http.Request) (requester, bool) {
	claims, ok := security.GetClaims(r)
	if !ok || claims == nil || strings.TrimSpace(claims.UID) == "" {
		writeResponse(w, http.StatusUnauthorized, "Missing user claims", nil)
		return requester{}, false
	}
	companyID, ok := security.GetActiveCompanyID(r)
	companyID = strings.TrimSpace(companyID)
	if !ok || companyID == "" {
		writeResponse(w, http.StatusForbidden, "Missing validated company context", nil)
		return requester{}, false
	}
	role, _ := security.GetActiveCompanyRole(r)
	return requester{CompanyID: companyID, UID: strings.TrimSpace(claims.UID), Role: role}, true
}

// requireOption answers 403 when the user does not have the Check a key option.
func requireOption(w http.ResponseWriter, r *http.Request, user requester, action string) bool {
	allowed, err := blinvoicecompanyuser.HasOption(user.CompanyID, user.UID, user.Role, keyStatusOption)
	if err != nil {
		log.Printf("[%s] option check failed: companyId=%s error=%v", action, user.CompanyID, err)
		writeResponse(w, http.StatusInternalServerError, "An internal error occurred while checking your options", nil)
		handlertracking.Record(r, action+"Failed", handlertracking.Details{"status": http.StatusInternalServerError})
		return false
	}
	if !allowed {
		writeResponse(w, http.StatusForbidden, "You do not have the Check a key option. Ask the owner or a manager of the company.", nil)
		handlertracking.Record(r, action+"Failed", handlertracking.Details{"status": http.StatusForbidden, "reason": "no option"})
		return false
	}
	return true
}
