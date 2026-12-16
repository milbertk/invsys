package invoiceplanininvsys

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/milbertk/invsys/bussunessLedger/blinvoiceplan"
	"github.com/milbertk/security"
)

// Invoicing plans (invsys #8, 2026-11-24).
//
//	GET  /companies/{companyId}/invoicing/plan           plans of the company's invoice type + current + pending   (any member)
//	POST /companies/{companyId}/invoicing/plan/request   { planCode, contactName, contactEmail, contactPhone?, preferredContact?, message?, language? }   (OWNER / MANAGER)
//	POST /companies/{companyId}/invoicing/api-request    { contactName, contactEmail, contactPhone?, preferredContact?, message?, language? }             (OWNER / MANAGER)
//
// A chosen plan stays PENDING until it is activated with sql/05_activate_plan.sql.
// Contact data (email, phone, message) is never written to the tracking table or the log.

// PlanResponse is the standard JSON envelope of these handlers (same as shao).
type PlanResponse struct {
	Status  string      `json:"status"`
	Message string      `json:"message"`
	Result  interface{} `json:"result,omitempty"`
}

func writeResponse(w http.ResponseWriter, status int, message string, result interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(PlanResponse{Status: http.StatusText(status), Message: message, Result: result})
}

// errorStatus maps a business error to an HTTP status code.
func errorStatus(err error) int {
	switch {
	case err == nil:
		return http.StatusOK
	case errors.Is(err, blinvoiceplan.ErrPlanNotFound):
		return http.StatusNotFound
	case errors.Is(err, blinvoiceplan.ErrSetupFirst),
		errors.Is(err, blinvoiceplan.ErrPlanWrongType),
		errors.Is(err, blinvoiceplan.ErrPlanPending),
		errors.Is(err, blinvoiceplan.ErrPlanAlreadyActive),
		errors.Is(err, blinvoiceplan.ErrTrialUsed):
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

// requesterFromRequest returns the validated company and user of the request
// (never the body), or answers 401/403.
func requesterFromRequest(w http.ResponseWriter, r *http.Request) (string, blinvoiceplan.Requester, bool) {
	claims, ok := security.GetClaims(r)
	if !ok || claims == nil || strings.TrimSpace(claims.UID) == "" {
		writeResponse(w, http.StatusUnauthorized, "Missing user claims", nil)
		return "", blinvoiceplan.Requester{}, false
	}
	companyID, ok := security.GetActiveCompanyID(r)
	companyID = strings.TrimSpace(companyID)
	if !ok || companyID == "" {
		writeResponse(w, http.StatusForbidden, "Missing validated company context", nil)
		return "", blinvoiceplan.Requester{}, false
	}
	email := strings.TrimSpace(claims.Email)
	if activeEmail, ok := security.GetActiveCompanyEmail(r); ok && strings.TrimSpace(activeEmail) != "" {
		email = strings.TrimSpace(activeEmail)
	}
	return companyID, blinvoiceplan.Requester{UID: strings.TrimSpace(claims.UID), Email: email}, true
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

// languageOf: the body language, else the browser language.
func languageOf(r *http.Request, bodyLanguage string) string {
	if strings.TrimSpace(bodyLanguage) != "" {
		return bodyLanguage
	}
	return r.Header.Get("Accept-Language")
}
