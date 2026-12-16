package invoiceissuedininvsys

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/gorilla/mux"
	"github.com/milbertk/security"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicecashregister"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicecompanyuser"
	"github.com/milbertk/invsys/bussunessLedger/blinvoiceissued"
)

// Issued documents (invsys #21, 2026-12-02).
//
//	POST /companies/{companyId}/invoicing/issued-documents                          issue a document          (option of its type)
//	GET  /companies/{companyId}/invoicing/issued-documents?kind=&category=&...    the window (#22)           (INV_ISSUED_DOCUMENTS_ACCESS)
//	GET  /companies/{companyId}/invoicing/issued-documents/receivers?q=             customers (#22)            (INV_ISSUED_DOCUMENTS_ACCESS)
//	GET  /companies/{companyId}/invoicing/issued-documents/references?types=&q=     documents to point to     (any issuing option)
//	GET  /companies/{companyId}/invoicing/issued-documents/{issuedId}               full detail               (any issuing option or the window)
//	GET  /companies/{companyId}/invoicing/issued-documents/{issuedId}/files/{kind}  xml | pdf | hacienda      (any issuing option or the window)
//	GET  /companies/{companyId}/invoicing/issued-documents/{issuedId}/balance       balance + what is left (#23) (any issuing option or the window)
//	POST /companies/{companyId}/invoicing/issued-documents/{issuedId}/cancel        cancel with a note (#23: a credit note with a debit note) (INV_CANCELLATIONS_ACCESS)
//	POST /companies/{companyId}/invoicing/issued-documents/{issuedId}/send          "Send now" to Hacienda (#24)   (any issuing option or the window)
//	POST /companies/{companyId}/invoicing/issued-documents/{issuedId}/check         "Check now" at Hacienda (#24)  (any issuing option or the window)
//	POST /companies/{companyId}/invoicing/issued-documents/{issuedId}/email         "Resend e-mail" (#24)          (any issuing option or the window)
//	GET  /companies/{companyId}/invoicing/issued-documents/import/template          template of the import (#30)   (INV_IMPORT_DOCUMENTS_ACCESS)
//	POST /companies/{companyId}/invoicing/issued-documents/import/check             check an Excel / CSV file (#30) (INV_IMPORT_DOCUMENTS_ACCESS)
//
// Options of each type: 01 / 04 / IN invoices, 03 credit notes, 02 debit
// notes, 08 purchase invoices, 09 export invoices (OWNER / MANAGER always).
// User, company and role come from the security middleware, never from the
// request.

// IssuedResponse is the standard JSON envelope of these handlers (same as shao).
type IssuedResponse struct {
	Status  string      `json:"status"`
	Message string      `json:"message"`
	Result  interface{} `json:"result,omitempty"`
}

func writeResponse(w http.ResponseWriter, status int, message string, result interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(IssuedResponse{Status: http.StatusText(status), Message: message, Result: result})
}

// planProblem returns the code of a plan problem (#43): NO_ACTIVE_PLAN or
// PLAN_LIMIT, so another system (Service Hub, a restaurant) can tell it apart
// from other conflicts; "" for any other error.
func planProblem(err error) string {
	switch {
	case errors.Is(err, blinvoiceissued.ErrNoActivePlan):
		return "NO_ACTIVE_PLAN"
	case errors.Is(err, blinvoiceissued.ErrPlanLimit):
		return "PLAN_LIMIT"
	}
	return ""
}

// errorStatus maps a business error to an HTTP status code.
func errorStatus(err error) int {
	switch {
	case err == nil:
		return http.StatusOK
	case errors.Is(err, blinvoiceissued.ErrNotFound),
		errors.Is(err, blinvoicecashregister.ErrRegisterNotFound):
		return http.StatusNotFound
	case errors.Is(err, blinvoicecashregister.ErrRegisterNotAllowed):
		return http.StatusForbidden
	case errors.Is(err, blinvoicecashregister.ErrRegisterInactive),
		errors.Is(err, blinvoicecashregister.ErrNoRegister),
		errors.Is(err, blinvoicecashregister.ErrShiftOnOtherRegister),
		errors.Is(err, blinvoicecashregister.ErrShiftClosedWhileSaving),
		errors.Is(err, blinvoicecashregister.ErrSetupFirst),
		errors.Is(err, blinvoicecashregister.ErrRegisterBusy),            // #51
		errors.Is(err, blinvoicecashregister.ErrUserHasOpenShift),        // #51
		errors.Is(err, blinvoicecashregister.ErrSecondShiftNotConfirmed): // #52
		return http.StatusConflict
	case errors.Is(err, blinvoiceissued.ErrSetupIncomplete),
		errors.Is(err, blinvoiceissued.ErrNoActivePlan),
		errors.Is(err, blinvoiceissued.ErrPlanLimit),
		errors.Is(err, blinvoiceissued.ErrTypeNotAllowed),
		errors.Is(err, blinvoiceissued.ErrAlreadyCancelled),
		errors.Is(err, blinvoiceissued.ErrAlreadyReplaced),
		errors.Is(err, blinvoiceissued.ErrSendingBusy),
		errors.Is(err, blinvoiceissued.ErrPosShiftRequired),
		errors.Is(err, blinvoiceissued.ErrEmailOff),
		errors.Is(err, blinvoiceissued.ErrDuplicateExternal), // #29
		errors.Is(err, blinvoiceissued.ErrReceiverConflict):  // #29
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

// OptionPOS is the invsys option of the point of sale (menu key, #28).
const OptionPOS = "INV_POS_ACCESS"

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

// issuer: the user for the business layer (the role decides the cash
// registers he can use, #26).
func (u requester) issuer() blinvoiceissued.Issuer {
	return blinvoiceissued.Issuer{UID: u.UID, Role: u.Role}
}

// requireAnyOption answers 403 when the user has none of the options.
func requireAnyOption(w http.ResponseWriter, r *http.Request, user requester, action string, options ...string) bool {
	for _, option := range options {
		allowed, err := blinvoicecompanyuser.HasOption(user.CompanyID, user.UID, user.Role, option)
		if err != nil {
			log.Printf("[%s] option check failed: companyId=%s error=%v", action, user.CompanyID, err)
			writeResponse(w, http.StatusInternalServerError, "An internal error occurred while checking your options", nil)
			handlertracking.Record(r, action+"Failed", handlertracking.Details{"status": http.StatusInternalServerError})
			return false
		}
		if allowed {
			return true
		}
	}
	writeResponse(w, http.StatusForbidden, "You do not have the option for this document. Ask the owner or a manager of the company.", nil)
	handlertracking.Record(r, action+"Failed", handlertracking.Details{"status": http.StatusForbidden, "reason": "no option", "options": options})
	return false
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

// maxBody: a document can have up to 1000 lines.
const maxBody = 1 << 20

// decodeBody decodes exactly one JSON object (unknown fields refused).
func decodeBody(r *http.Request, target interface{}) error {
	if r.Body == nil {
		return errors.New("invalid: request body is required")
	}
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBody))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("invalid: JSON body: %w", err)
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return errors.New("invalid: body must contain a single JSON object")
	}
	return nil
}

// attachmentHeader builds a safe Content-Disposition with the file name.
func attachmentHeader(name string) string {
	ascii := strings.Map(func(r rune) rune {
		if r < 32 || r > 126 || r == '"' || r == '\\' || r == ';' {
			return '_'
		}
		return r
	}, name)
	if ascii == "" {
		ascii = "file"
	}
	return fmt.Sprintf(`attachment; filename="%s"; filename*=UTF-8''%s`, ascii, url.PathEscape(name))
}

// keyOf returns the key of a document for the tracking ("" when internal).
func keyOf(key *string) string {
	if key == nil {
		return ""
	}
	return *key
}
