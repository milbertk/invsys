package invoiceotherchargeininvsys

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/gorilla/mux"
	"github.com/milbertk/security"

	"github.com/milbertk/invsys/bussunessLedger/blinvoiceothercharge"
)

// Catalog of other charges (OtrosCargos) (invsys #11, 2026-11-27).
//
//	GET    /companies/{companyId}/invoicing/other-charges?status=ACTIVE|INACTIVE|ALL  list    (any member)
//	POST   /companies/{companyId}/invoicing/other-charges                             create  (OWNER / MANAGER)
//	PUT    /companies/{companyId}/invoicing/other-charges/{chargeId}                  update  (OWNER / MANAGER)
//	DELETE /companies/{companyId}/invoicing/other-charges/{chargeId}                  delete  (OWNER / MANAGER)
//	GET    /companies/{companyId}/invoicing/other-charge-types?status=ACTIVE|ALL      types   (any member, invsys #12)
//
// The types (TipoDocumentoOC) come from tbl_inv_other_charge_type (SQL only).
//
// The rules depend on the billing mode of the company (see blinvoiceothercharge).

// ChargeResponse is the standard JSON envelope of these handlers (same as shao).
type ChargeResponse struct {
	Status  string      `json:"status"`
	Message string      `json:"message"`
	Result  interface{} `json:"result,omitempty"`
}

func writeResponse(w http.ResponseWriter, status int, message string, result interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(ChargeResponse{Status: http.StatusText(status), Message: message, Result: result})
}

// errorStatus maps a business error to an HTTP status code.
func errorStatus(err error) int {
	switch {
	case err == nil:
		return http.StatusOK
	case errors.Is(err, blinvoiceothercharge.ErrChargeNotFound):
		return http.StatusNotFound
	case errors.Is(err, blinvoiceothercharge.ErrSetupFirst),
		errors.Is(err, blinvoiceothercharge.ErrDuplicateName):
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
func requesterFromRequest(w http.ResponseWriter, r *http.Request) (string, blinvoiceothercharge.Requester, bool) {
	claims, ok := security.GetClaims(r)
	if !ok || claims == nil || strings.TrimSpace(claims.UID) == "" {
		writeResponse(w, http.StatusUnauthorized, "Missing user claims", nil)
		return "", blinvoiceothercharge.Requester{}, false
	}
	companyID, ok := security.GetActiveCompanyID(r)
	companyID = strings.TrimSpace(companyID)
	if !ok || companyID == "" {
		writeResponse(w, http.StatusForbidden, "Missing validated company context", nil)
		return "", blinvoiceothercharge.Requester{}, false
	}
	email := strings.TrimSpace(claims.Email)
	if activeEmail, ok := security.GetActiveCompanyEmail(r); ok && strings.TrimSpace(activeEmail) != "" {
		email = strings.TrimSpace(activeEmail)
	}
	return companyID, blinvoiceothercharge.Requester{UID: strings.TrimSpace(claims.UID), Email: email}, true
}

// chargeIDFromPath reads {chargeId} (positive number) or answers 400.
func chargeIDFromPath(w http.ResponseWriter, r *http.Request) (int64, bool) {
	raw := strings.TrimSpace(mux.Vars(r)["chargeId"])
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		writeResponse(w, http.StatusBadRequest, "invalid chargeId", nil)
		return 0, false
	}
	return id, true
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

// textOf returns the value of an optional pointer (for tracking).
func textOf(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
