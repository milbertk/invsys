package invoicereportininvsys

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"

	"github.com/milbertk/security"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicecompanyuser"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicereport"
)

// Reports (invsys #34, 2026-12-07).
//
//	GET /companies/{companyId}/invoicing/reports/options    users, branches, registers and other systems of the filters (option)
//	GET /companies/{companyId}/invoicing/reports/{report}?dateFrom=&dateTo=&userId=&branch=&registerId=&documentType=&hacienda=&currency=&origin=&brand=&view=BY_CURRENCY|LOCAL&groupBy=&top=&rankBy=&status=
//
// origin (#43) = FORM | POS | VOICE | IMPORT | EXTERNAL or the code of one other
// system; groupBy ORIGIN groups the summary by it.
// brand (#44) = a brand id, or COMPANY = the documents without brand;
// groupBy=BRAND groups by brand (key "COMPANY" = without brand).
//
// report = INVOICES, CREDIT_NOTES, DEBIT_NOTES, ANNULMENTS, MOVEMENTS,
// SUMMARY, PRODUCTS_SOLD, TOP_PRODUCTS, CATALOG, VAT, SHIFTS, TOP_CUSTOMERS.
// The user permissions report uses GET .../invoicing/users-access (OWNER /
// MANAGER only).
//
// option = INV_REPORTS_ACCESS (OWNER / MANAGER always). User, company and
// role come from the security middleware, never from the request. The
// tracking has the report, the filters (codes and ids only) and the number
// of rows: never customer data, names or e-mails.

// ReportResponse is the standard JSON envelope of these handlers (same as shao).
type ReportResponse struct {
	Status  string      `json:"status"`
	Message string      `json:"message"`
	Result  interface{} `json:"result,omitempty"`
}

func writeResponse(w http.ResponseWriter, status int, message string, result interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "private, no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(ReportResponse{Status: http.StatusText(status), Message: message, Result: result})
}

// errorStatus maps a business error to an HTTP status code.
func errorStatus(err error) int {
	switch {
	case err == nil:
		return http.StatusOK
	case errors.Is(err, blinvoicereport.ErrUnknownReport):
		return http.StatusNotFound
	case errors.Is(err, blinvoicereport.ErrSetupFirst):
		return http.StatusConflict
	}
	m := strings.ToLower(err.Error())
	switch {
	case strings.HasPrefix(m, "invalid"), strings.Contains(m, "is required"):
		return http.StatusBadRequest
	default:
		return http.StatusInternalServerError
	}
}

// writeError answers a failed business operation (internal details hidden).
func writeError(w http.ResponseWriter, err error, internalMessage string) int {
	status := errorStatus(err)
	message := strings.TrimPrefix(err.Error(), "invalid ")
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

// requireReports answers 403 when the user does not have the Reports option
// (OWNER / MANAGER always have it).
func requireReports(w http.ResponseWriter, r *http.Request, user requester, action string) bool {
	allowed, err := blinvoicecompanyuser.HasOption(user.CompanyID, user.UID, user.Role, blinvoicereport.ReportOption)
	if err != nil {
		log.Printf("[%s] option check failed: companyId=%s error=%v", action, user.CompanyID, err)
		writeResponse(w, http.StatusInternalServerError, "An internal error occurred while checking your options", nil)
		handlertracking.Record(r, action+"Failed", handlertracking.Details{"status": http.StatusInternalServerError})
		return false
	}
	if !allowed {
		writeResponse(w, http.StatusForbidden, "You do not have the Reports option. Ask the owner or a manager of the company.", nil)
		handlertracking.Record(r, action+"Failed", handlertracking.Details{"status": http.StatusForbidden, "reason": "no option"})
		return false
	}
	return true
}

// failed answers the error, logs internal ones and records the Failed tracking.
func failed(w http.ResponseWriter, r *http.Request, err error, action, internalMessage string, details handlertracking.Details) {
	status := writeError(w, err, internalMessage)
	if status == http.StatusInternalServerError {
		log.Printf("[H%s] Failed: status=%d error=%v", action, status, err)
	}
	if details == nil {
		details = handlertracking.Details{}
	}
	details["status"] = status
	if status != http.StatusInternalServerError {
		details["reason"] = err.Error()
	}
	handlertracking.Record(r, action+"Failed", details)
}
