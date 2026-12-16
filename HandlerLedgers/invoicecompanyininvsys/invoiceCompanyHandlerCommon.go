package invoicecompanyininvsys

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/milbertk/invsys/bussunessLedger/blinvoicecompany"
	"github.com/milbertk/security"
)

// Invoicing setup of a company (invsys #1, 2026-11-16).
//
//	GET /companies/{companyId}/invoicing/setup             (any member)
//	PUT /companies/{companyId}/invoicing/setup/country     { "country": "CR" | "US" }   (OWNER / MANAGER)
//	PUT /companies/{companyId}/invoicing/setup/hacienda    multipart: data (JSON) + p12 (file, optional)   (OWNER / MANAGER)
//	PUT /companies/{companyId}/invoicing/setup/hacienda/activities  { "activities": [ {code, description?, isDefault} ] }  (OWNER / MANAGER)
//	PUT /companies/{companyId}/invoicing/setup/us          { taxName?, taxRate?, invoicePrefix? }      (OWNER / MANAGER)
//
// invsys #5 (2026-11-19):
//
//	PUT    /companies/{companyId}/invoicing/setup/company       multipart: data (JSON) + p12? + logo?   (OWNER / MANAGER)
//	PUT    /companies/{companyId}/invoicing/setup/hacienda/p12  multipart: p12? + p12Pin               (OWNER / MANAGER)
//	DELETE /companies/{companyId}/invoicing/setup/hacienda/p12                                         (OWNER / MANAGER)
//	GET    /companies/{companyId}/invoicing/setup/logo          the image (PNG / JPEG)                 (any member)
//
// invsys #48 (2026-12-11):
//
//	POST   /companies/{companyId}/invoicing/setup/hacienda/test-login  { environment?, atvUsername?, atvPassword?, identificationNumber? }  (OWNER / MANAGER)
//
// Secrets (P12, PIN, ATV password) are never returned, logged or tracked.

// SetupResponse is the standard JSON envelope of these handlers (same as shao).
type SetupResponse struct {
	Status  string      `json:"status"`
	Message string      `json:"message"`
	Result  interface{} `json:"result,omitempty"`
}

func writeResponse(w http.ResponseWriter, status int, message string, result interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(SetupResponse{Status: http.StatusText(status), Message: message, Result: result})
}

// errorStatus maps a business error to an HTTP status code.
func errorStatus(err error) int {
	switch {
	case err == nil:
		return http.StatusOK
	case errors.Is(err, blinvoicecompany.ErrCompanyNotFound),
		errors.Is(err, blinvoicecompany.ErrLogoNotFound):
		return http.StatusNotFound
	case errors.Is(err, blinvoicecompany.ErrSetupNotStarted),
		errors.Is(err, blinvoicecompany.ErrNoInvoicingSetup), // invsys #28
		errors.Is(err, blinvoicecompany.ErrWrongCountry),
		errors.Is(err, blinvoicecompany.ErrHaciendaDataFirst),
		errors.Is(err, blinvoicecompany.ErrIdentificationInUse): // invsys #44
		return http.StatusConflict
	case errors.Is(err, blinvoicecompany.ErrTooManyLoginTests): // invsys #48
		return http.StatusTooManyRequests
	case errors.Is(err, blinvoicecompany.ErrInvalidP12),
		errors.Is(err, blinvoicecompany.ErrP12Expired):
		return http.StatusBadRequest
	}
	m := strings.ToLower(err.Error())
	switch {
	case strings.HasPrefix(m, "server configuration error"):
		return http.StatusInternalServerError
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
	writeResponse(w, status, message, errorResult(err))
	return status
}

// errorResult adds a code the screen can translate (invsys #9): an expired
// .p12 -> { "code": "P12_EXPIRED", "validUntil": "YYYY-MM-DD" }. Other
// errors keep the answer without result, as before.
func errorResult(err error) interface{} {
	if details := blinvoicecompany.ErrorDetails(err); details != nil {
		return details
	}
	return nil // untyped nil: "result" stays out of the JSON
}

// p12StatusOf returns the .p12 key status of a setup for the tracking
// (invsys #9): VALID | EXPIRES_SOON | EXPIRED, "" = no key.
func p12StatusOf(setup *blinvoicecompany.SetupView) string {
	if setup == nil || setup.Hacienda == nil {
		return ""
	}
	return setup.Hacienda.P12Status
}

// companyFromRequest returns the validated company of the request (never the
// body), or answers 401/403 and returns "".
func companyFromRequest(w http.ResponseWriter, r *http.Request) string {
	claims, ok := security.GetClaims(r)
	if !ok || claims == nil || strings.TrimSpace(claims.UID) == "" {
		writeResponse(w, http.StatusUnauthorized, "Missing user claims", nil)
		return ""
	}
	companyID, ok := security.GetActiveCompanyID(r)
	companyID = strings.TrimSpace(companyID)
	if !ok || companyID == "" {
		writeResponse(w, http.StatusForbidden, "Missing validated company context", nil)
		return ""
	}
	return companyID
}

// decodeBody decodes exactly one JSON object (unknown fields refused).
func decodeBody(r *http.Request, target interface{}) error {
	if r.Body == nil {
		return errors.New("request body is required")
	}
	return decodeJSON(io.LimitReader(r.Body, 16*1024), target)
}

func decodeJSON(reader io.Reader, target interface{}) error {
	decoder := json.NewDecoder(reader)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("invalid JSON body: %w", err)
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return errors.New("body must contain a single JSON object")
	}
	return nil
}

func methodAllowed(w http.ResponseWriter, r *http.Request, method string) bool {
	if r.Method == method {
		return true
	}
	w.Header().Set("Allow", method)
	writeResponse(w, http.StatusMethodNotAllowed, "Use "+method, nil)
	return false
}
