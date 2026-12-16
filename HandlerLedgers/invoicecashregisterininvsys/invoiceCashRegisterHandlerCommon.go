package invoicecashregisterininvsys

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
	"github.com/milbertk/invsys/bussunessLedger/blinvoicecashregister"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicecompanyuser"
)

// Branches, cash registers and cashier shifts (invsys #26, 2026-12-05).
//
//	GET    /companies/{companyId}/invoicing/branches                                 list                 (OWNER / MANAGER)
//	POST   /companies/{companyId}/invoicing/branches                                 create               (OWNER / MANAGER)
//	PUT    /companies/{companyId}/invoicing/branches/{branchId}                      update               (OWNER / MANAGER)
//	DELETE /companies/{companyId}/invoicing/branches/{branchId}                      delete (no registers) (OWNER / MANAGER)
//	GET    /companies/{companyId}/invoicing/cash-registers                           list                 (OWNER / MANAGER)
//	POST   /companies/{companyId}/invoicing/cash-registers                           create               (OWNER / MANAGER)
//	PUT    /companies/{companyId}/invoicing/cash-registers/{registerId}              update               (OWNER / MANAGER)
//	DELETE /companies/{companyId}/invoicing/cash-registers/{registerId}              delete (never used)  (OWNER / MANAGER)
//	PUT    /companies/{companyId}/invoicing/cash-registers/{registerId}/users        users of a register  (OWNER / MANAGER)
//	GET    /companies/{companyId}/invoicing/cash-registers/mine                      registers I can use  (any member)
//	POST   /companies/{companyId}/invoicing/cash-registers/{registerId}/shifts       open my shift        (option)
//	GET    /companies/{companyId}/invoicing/shifts?registerId=&status=&dateFrom=&dateTo=  shifts (a cashier only his) (option)
//	GET    /companies/{companyId}/invoicing/shifts/{shiftId}                         one shift            (option)
//	POST   /companies/{companyId}/invoicing/shifts/{shiftId}/close                   close with the count (option)
//
// Cash closing (invsys #33):
//
//	GET    /companies/{companyId}/invoicing/cash-registers/settings                  "only assigned users" (OWNER / MANAGER)
//	PUT    /companies/{companyId}/invoicing/cash-registers/settings                  save it              (OWNER / MANAGER)
//	POST   /companies/{companyId}/invoicing/shifts/{shiftId}/movements               pickup / cash added  (option; his shift or OWNER / MANAGER)
//	POST   /companies/{companyId}/invoicing/cash-movements/{movementId}/cancel       cancel with a reason (option + OWNER / MANAGER)
//	GET    /companies/{companyId}/invoicing/cash-movements?registerId=&shiftId=&movementType=&status=&dateFrom=&dateTo=  (option; a cashier only his)
//
// option = INV_CASH_REGISTERS_ACCESS, INV_POS_ACCESS (the point of sale, #28)
// or INV_CASH_CLOSING_ACCESS (Cash closing, #33).
//
// User, company and role come from the security middleware, never from the
// request. The tracking never has e-mails or amounts typed as notes.

// CashRegisterResponse is the standard JSON envelope of these handlers (same as shao).
type CashRegisterResponse struct {
	Status  string      `json:"status"`
	Message string      `json:"message"`
	Result  interface{} `json:"result,omitempty"`
}

// OptionCashRegisters is the invsys option of the shifts (menu key).
const OptionCashRegisters = "INV_CASH_REGISTERS_ACCESS"

// OptionPOS: the point of sale (#28) also opens and closes the shift of its cashier.
const OptionPOS = "INV_POS_ACCESS"

// OptionCashClosing: Cash closing (#33): the cash of the shifts, pickups and the close.
const OptionCashClosing = "INV_CASH_CLOSING_ACCESS"

func writeResponse(w http.ResponseWriter, status int, message string, result interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(CashRegisterResponse{Status: http.StatusText(status), Message: message, Result: result})
}

// errorStatus maps a business error to an HTTP status code.
func errorStatus(err error) int {
	switch {
	case err == nil:
		return http.StatusOK
	case errors.Is(err, blinvoicecashregister.ErrBranchNotFound),
		errors.Is(err, blinvoicecashregister.ErrRegisterNotFound),
		errors.Is(err, blinvoicecashregister.ErrShiftNotFound),
		errors.Is(err, blinvoicecashregister.ErrMovementNotFound):
		return http.StatusNotFound
	case errors.Is(err, blinvoicecashregister.ErrRegisterNotAllowed),
		errors.Is(err, blinvoicecashregister.ErrNotYourShift),
		errors.Is(err, blinvoicecashregister.ErrOnlyFullAccess):
		return http.StatusForbidden
	case errors.Is(err, blinvoicecashregister.ErrSetupFirst),
		errors.Is(err, blinvoicecashregister.ErrDuplicateBranchCode),
		errors.Is(err, blinvoicecashregister.ErrDuplicateTerminalCode),
		errors.Is(err, blinvoicecashregister.ErrBranchInUse),
		errors.Is(err, blinvoicecashregister.ErrBranchHasActiveRegisters),
		errors.Is(err, blinvoicecashregister.ErrBranchUsed),
		errors.Is(err, blinvoicecashregister.ErrBranchInactive),
		errors.Is(err, blinvoicecashregister.ErrRegisterInUse),
		errors.Is(err, blinvoicecashregister.ErrRegisterUsed),
		errors.Is(err, blinvoicecashregister.ErrDefaultRegister),
		errors.Is(err, blinvoicecashregister.ErrRegisterOpenShift),
		errors.Is(err, blinvoicecashregister.ErrRegisterInactive),
		errors.Is(err, blinvoicecashregister.ErrNoRegister),
		errors.Is(err, blinvoicecashregister.ErrRegisterHasOpenShift),
		errors.Is(err, blinvoicecashregister.ErrUserHasOpenShift),
		errors.Is(err, blinvoicecashregister.ErrShiftClosed),
		errors.Is(err, blinvoicecashregister.ErrShiftOnOtherRegister),
		errors.Is(err, blinvoicecashregister.ErrRegisterBusy),            // #51
		errors.Is(err, blinvoicecashregister.ErrSecondShiftNotConfirmed), // #52
		errors.Is(err, blinvoicecashregister.ErrPickupTooBig),
		errors.Is(err, blinvoicecashregister.ErrMovementCancelled):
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
	message := err.Error()
	if status == http.StatusInternalServerError {
		message = internalMessage
	}
	writeResponse(w, status, message, nil)
	return status
}

// requesterFromRequest returns the validated company and user (with the
// session role), or answers 401/403.
func requesterFromRequest(w http.ResponseWriter, r *http.Request) (string, blinvoicecashregister.Requester, bool) {
	claims, ok := security.GetClaims(r)
	if !ok || claims == nil || strings.TrimSpace(claims.UID) == "" {
		writeResponse(w, http.StatusUnauthorized, "Missing user claims", nil)
		return "", blinvoicecashregister.Requester{}, false
	}
	companyID, ok := security.GetActiveCompanyID(r)
	companyID = strings.TrimSpace(companyID)
	if !ok || companyID == "" {
		writeResponse(w, http.StatusForbidden, "Missing validated company context", nil)
		return "", blinvoicecashregister.Requester{}, false
	}
	email := strings.TrimSpace(claims.Email)
	if activeEmail, ok := security.GetActiveCompanyEmail(r); ok && strings.TrimSpace(activeEmail) != "" {
		email = strings.TrimSpace(activeEmail)
	}
	role, _ := security.GetActiveCompanyRole(r)
	return companyID, blinvoicecashregister.Requester{UID: strings.TrimSpace(claims.UID), Email: email, Role: role}, true
}

// requireOption answers 403 when the user has none of the shifts options:
// Cash registers, Point of sale or Cash closing (OWNER / MANAGER always have
// them).
func requireOption(w http.ResponseWriter, r *http.Request, companyID string, user blinvoicecashregister.Requester, action string) bool {
	allowed, err := false, error(nil)
	for _, option := range []string{OptionCashRegisters, OptionPOS, OptionCashClosing} {
		if allowed, err = blinvoicecompanyuser.HasOption(companyID, user.UID, user.Role, option); err != nil || allowed {
			break
		}
	}
	if err != nil {
		log.Printf("[%s] option check failed: companyId=%s error=%v", action, companyID, err)
		writeResponse(w, http.StatusInternalServerError, "An internal error occurred while checking your options", nil)
		handlertracking.Record(r, action+"Failed", handlertracking.Details{"status": http.StatusInternalServerError})
		return false
	}
	if !allowed {
		writeResponse(w, http.StatusForbidden, "You do not have the Cash registers, Point of sale or Cash closing option. Ask the owner or a manager of the company.", nil)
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
		return 0, fmt.Errorf("invalid %s: it must be a positive number", name)
	}
	return id, nil
}

// decodeBody decodes exactly one JSON object (unknown fields refused).
func decodeBody(r *http.Request, target interface{}) error {
	if r.Body == nil {
		return errors.New("invalid body: request body is required")
	}
	decoder := json.NewDecoder(io.LimitReader(r.Body, 16*1024))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("invalid JSON body: %w", err)
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return errors.New("invalid body: it must contain a single JSON object")
	}
	return nil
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
