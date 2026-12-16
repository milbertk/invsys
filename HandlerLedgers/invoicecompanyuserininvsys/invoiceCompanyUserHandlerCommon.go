package invoicecompanyuserininvsys

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/milbertk/security"

	"github.com/milbertk/invsys/bussunessLedger/blinvoicecompanyuser"
)

// invsys users and permissions (invsys #14, 2026-11-30). Pattern: AlephTelos
// (shao HandlerLedgers/UsersInShao).
//
//	GET /companies/{companyId}/invoicing/my-access                       access of the current user + local sync   (any member)
//	GET /companies/{companyId}/invoicing/users-access                    AlephK members with their invsys options   (OWNER / MANAGER)
//	PUT /companies/{companyId}/invoicing/users/{userId}/permissions      replace the options of a user              (OWNER / MANAGER)
//	    { "permissions": ["INV_INVOICES_ACCESS", ...] }
//
// OWNER / MANAGER always have every option. User, company and role come from
// the security middleware, never from the request.

// CompanyUserResponse is the standard JSON envelope of these handlers (same as shao).
type CompanyUserResponse struct {
	Status  string      `json:"status"`
	Message string      `json:"message"`
	Result  interface{} `json:"result,omitempty"`
}

func writeResponse(w http.ResponseWriter, status int, message string, result interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(CompanyUserResponse{Status: http.StatusText(status), Message: message, Result: result})
}

// errorStatus maps a business error to an HTTP status code.
func errorStatus(err error) int {
	switch {
	case err == nil:
		return http.StatusOK
	case errors.Is(err, blinvoicecompanyuser.ErrNotMember):
		return http.StatusNotFound
	case errors.Is(err, blinvoicecompanyuser.ErrFullAccessRole),
		errors.Is(err, blinvoicecompanyuser.ErrNotActivated):
		return http.StatusConflict
	}
	m := strings.ToLower(err.Error())
	switch {
	case strings.Contains(m, "is required"), strings.Contains(m, "invalid"), strings.Contains(m, "violates check"):
		return http.StatusBadRequest
	default:
		return http.StatusInternalServerError
	}
}

// writeError answers a failed business operation (internal details hidden).
func writeError(w http.ResponseWriter, err error, internalMessage string) int {
	status := errorStatus(err)
	message := err.Error()
	if status == http.StatusInternalServerError {
		message = internalMessage
	}
	writeResponse(w, status, message, nil)
	return status
}

// requester is the validated user of the request.
type requester struct {
	CompanyID string
	UID       string
	Email     string
	Role      string
}

// requesterFromRequest returns the validated company, user and role of the
// request (never the body), or answers 401/403.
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
	email := strings.TrimSpace(claims.Email)
	if activeEmail, ok := security.GetActiveCompanyEmail(r); ok && strings.TrimSpace(activeEmail) != "" {
		email = strings.TrimSpace(activeEmail)
	}
	role, _ := security.GetActiveCompanyRole(r)
	return requester{CompanyID: companyID, UID: strings.TrimSpace(claims.UID), Email: email, Role: role}, true
}

// decodeBody decodes exactly one JSON object (unknown fields refused).
func decodeBody(r *http.Request, target interface{}) error {
	if r.Body == nil {
		return errors.New("request body is required")
	}
	decoder := json.NewDecoder(io.LimitReader(r.Body, 16*1024))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("invalid JSON body: %w", err)
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return errors.New("body must contain a single JSON object")
	}
	return nil
}
