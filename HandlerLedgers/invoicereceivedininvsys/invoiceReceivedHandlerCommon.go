package invoicereceivedininvsys

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"

	"github.com/gorilla/mux"
	"github.com/milbertk/security"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicecompanyuser"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicereceived"
)

// Receiver messages: received documents + the mailbox of the company
// (invsys #15, 2026-11-30).
//
//	GET  /companies/{companyId}/invoicing/mailbox                                         settings (no password) + last check   (option)
//	PUT  /companies/{companyId}/invoicing/mailbox                                         save settings                         (OWNER / MANAGER)
//	POST /companies/{companyId}/invoicing/mailbox/test                                    test a connection (nothing saved)     (OWNER / MANAGER)
//	POST /companies/{companyId}/invoicing/mailbox/check                                   check the mailbox now                 (option)
//	GET  /companies/{companyId}/invoicing/received-documents?status=&hacienda=&q=&issuer=&number=&dateFrom=&dateTo=&page=&pageSize=
//	                                                                                      one page with their files              (option)
//	GET  /companies/{companyId}/invoicing/received-documents/issuers?q=                  suppliers for the autocomplete        (option)
//	GET  /companies/{companyId}/invoicing/received-documents/{receivedId}/files/{fileId}  the XML / PDF                         (option)
//	POST /companies/{companyId}/invoicing/received-documents/{receivedId}/answer          save the answer (05 / 06 / 07)        (option)
//	                                                                                      ("send": true also sends it, #39)
//	GET  /companies/{companyId}/invoicing/received-documents/{receivedId}                 one document + history (#39)          (option)
//	POST /companies/{companyId}/invoicing/received-documents/{receivedId}/answer/send     Send to Hacienda / Send now (#39)     (option)
//	POST /companies/{companyId}/invoicing/received-documents/{receivedId}/answer/check    Check now (#39)                       (option)
//
// "option" = INV_RECEIVER_MESSAGES_ACCESS (OWNER / MANAGER always have it).
// User, company and role come from the security middleware, never from the
// request.

const receiverOption = "INV_RECEIVER_MESSAGES_ACCESS"

// ReceivedResponse is the standard JSON envelope of these handlers (same as shao).
type ReceivedResponse struct {
	Status  string      `json:"status"`
	Message string      `json:"message"`
	Result  interface{} `json:"result,omitempty"`
}

func writeResponse(w http.ResponseWriter, status int, message string, result interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(ReceivedResponse{Status: http.StatusText(status), Message: message, Result: result})
}

// errorStatus maps a business error to an HTTP status code.
func errorStatus(err error) int {
	switch {
	case err == nil:
		return http.StatusOK
	case errors.Is(err, blinvoicereceived.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, blinvoicereceived.ErrFileRemoved):
		return http.StatusGone
	case errors.Is(err, blinvoicereceived.ErrNotHacienda),
		errors.Is(err, blinvoicereceived.ErrAlephKUnavailable),
		errors.Is(err, blinvoicereceived.ErrCheckRunning),
		errors.Is(err, blinvoicereceived.ErrMailboxOff),
		errors.Is(err, blinvoicereceived.ErrAnswerBusy):
		return http.StatusConflict
	}
	m := strings.ToLower(err.Error())
	switch {
	case strings.HasPrefix(m, "invalid"), strings.Contains(m, "is required"), strings.Contains(m, "violates check"):
		return http.StatusBadRequest
	default:
		return http.StatusInternalServerError
	}
}

// writeError answers a failed business operation (internal details hidden).
func writeError(w http.ResponseWriter, err error, internalMessage string) int {
	status := errorStatus(err)
	message := strings.TrimPrefix(err.Error(), "invalid: ")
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

// requireOption answers 403 when the user does not have the Receiver
// messages option (first step of the backend check of the options).
func requireOption(w http.ResponseWriter, r *http.Request, user requester, action string) bool {
	allowed, err := blinvoicecompanyuser.HasOption(user.CompanyID, user.UID, user.Role, receiverOption)
	if err != nil {
		log.Printf("[%s] option check failed: companyId=%s error=%v", action, user.CompanyID, err)
		writeResponse(w, http.StatusInternalServerError, "An internal error occurred while checking your options", nil)
		handlertracking.Record(r, action+"Failed", handlertracking.Details{"status": http.StatusInternalServerError})
		return false
	}
	if !allowed {
		writeResponse(w, http.StatusForbidden, "You do not have the Receiver messages option. Ask the owner or a manager of the company.", nil)
		handlertracking.Record(r, action+"Failed", handlertracking.Details{"status": http.StatusForbidden, "reason": "no option"})
		return false
	}
	return true
}

// pathID reads a numeric id of the path.
func pathID(r *http.Request, name string) (int64, error) {
	value := strings.TrimSpace(mux.Vars(r)[name])
	id, err := strconv.ParseInt(value, 10, 64)
	if err != nil || id <= 0 {
		return 0, fmt.Errorf("invalid: %s must be a positive number", name)
	}
	return id, nil
}

// decodeBody decodes exactly one JSON object (unknown fields refused).
func decodeBody(r *http.Request, target interface{}) error {
	if r.Body == nil {
		return errors.New("invalid: request body is required")
	}
	decoder := json.NewDecoder(io.LimitReader(r.Body, 16*1024))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("invalid: JSON body: %w", err)
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return errors.New("invalid: body must contain a single JSON object")
	}
	return nil
}
