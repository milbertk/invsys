package invoicecustomerininvsys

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

	"github.com/milbertk/invsys/bussunessLedger/blinvoicecustomer"
)

// Customers (receivers) catalog (invsys #11, 2026-11-27).
//
//	GET    /companies/{companyId}/invoicing/customers?term=&status=&supplier=&limit=  list     (any member)
//	POST   /companies/{companyId}/invoicing/customers                                create   (any member: the cashier registers new customers)
//	PUT    /companies/{companyId}/invoicing/customers/{customerId}                   update   (any member)
//	DELETE /companies/{companyId}/invoicing/customers/{customerId}                   delete   (OWNER / MANAGER)
//	GET    /companies/{companyId}/invoicing/taxpayers/{identification}               Hacienda taxpayer search (any member, HACIENDA mode)
//
// The rules depend on the billing mode of the company (see blinvoicecustomer).

// CustomerResponse is the standard JSON envelope of these handlers (same as shao).
type CustomerResponse struct {
	Status  string      `json:"status"`
	Message string      `json:"message"`
	Result  interface{} `json:"result,omitempty"`
}

func writeResponse(w http.ResponseWriter, status int, message string, result interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(CustomerResponse{Status: http.StatusText(status), Message: message, Result: result})
}

// errorStatus maps a business error to an HTTP status code.
func errorStatus(err error) int {
	switch {
	case err == nil:
		return http.StatusOK
	case errors.Is(err, blinvoicecustomer.ErrCustomerNotFound):
		return http.StatusNotFound
	case errors.Is(err, blinvoicecustomer.ErrSetupFirst),
		errors.Is(err, blinvoicecustomer.ErrDuplicateIdentification),
		errors.Is(err, blinvoicecustomer.ErrHaciendaOnly):
		return http.StatusConflict
	case errors.Is(err, blinvoicecustomer.ErrTaxpayerBusy),
		errors.Is(err, blinvoicecustomer.ErrTaxpayerUnavailable):
		return http.StatusServiceUnavailable
	case errors.Is(err, blinvoicecustomer.ErrTaxpayerQuery):
		return http.StatusBadRequest
	}
	m := strings.ToLower(err.Error())
	switch {
	case strings.Contains(m, "is required"), strings.Contains(m, "invalid"), strings.Contains(m, "violates check"):
		return http.StatusBadRequest
	default:
		return http.StatusInternalServerError
	}
}

// writeError answers a failed business operation (internal details hidden;
// for the Hacienda service only the friendly message is shown).
func writeError(w http.ResponseWriter, err error, internalMessage string) int {
	status := errorStatus(err)
	message := err.Error()
	switch {
	case status == http.StatusInternalServerError:
		message = internalMessage
	case errors.Is(err, blinvoicecustomer.ErrTaxpayerBusy):
		message = blinvoicecustomer.ErrTaxpayerBusy.Error()
	case errors.Is(err, blinvoicecustomer.ErrTaxpayerUnavailable):
		message = blinvoicecustomer.ErrTaxpayerUnavailable.Error()
	}
	writeResponse(w, status, message, nil)
	return status
}

// requesterFromRequest returns the validated company and user of the request
// (never the body), or answers 401/403.
func requesterFromRequest(w http.ResponseWriter, r *http.Request) (string, blinvoicecustomer.Requester, bool) {
	claims, ok := security.GetClaims(r)
	if !ok || claims == nil || strings.TrimSpace(claims.UID) == "" {
		writeResponse(w, http.StatusUnauthorized, "Missing user claims", nil)
		return "", blinvoicecustomer.Requester{}, false
	}
	companyID, ok := security.GetActiveCompanyID(r)
	companyID = strings.TrimSpace(companyID)
	if !ok || companyID == "" {
		writeResponse(w, http.StatusForbidden, "Missing validated company context", nil)
		return "", blinvoicecustomer.Requester{}, false
	}
	email := strings.TrimSpace(claims.Email)
	if activeEmail, ok := security.GetActiveCompanyEmail(r); ok && strings.TrimSpace(activeEmail) != "" {
		email = strings.TrimSpace(activeEmail)
	}
	return companyID, blinvoicecustomer.Requester{UID: strings.TrimSpace(claims.UID), Email: email}, true
}

// customerIDFromPath reads {customerId} (positive number) or answers 400.
func customerIDFromPath(w http.ResponseWriter, r *http.Request) (int64, bool) {
	raw := strings.TrimSpace(mux.Vars(r)["customerId"])
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		writeResponse(w, http.StatusBadRequest, "invalid customerId", nil)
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
