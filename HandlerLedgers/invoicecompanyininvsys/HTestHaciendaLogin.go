package invoicecompanyininvsys

import (
	"errors"
	"log"
	"net/http"
	"strconv"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicecompany"
)

// HTestHaciendaLogin tests the ATV API user and password with Hacienda
// without saving them (invsys #48, "Test connection" in Company
// configuration).
//
//	POST /companies/{companyId}/invoicing/setup/hacienda/test-login
//	{ "environment"?: "SANDBOX" | "PRODUCTION", "atvUsername"?, "atvPassword"?, "identificationNumber"? }
//
// Empty fields use the saved values. The answer is 200 also when Hacienda
// refuses the login (the test worked: result.ok = false and result.code
// says why); 429 when the company tested too many times (result.code
// TOO_MANY_LOGIN_TESTS, result.retryAfterSeconds).
func HTestHaciendaLogin(w http.ResponseWriter, r *http.Request) {
	if !methodAllowed(w, r, http.MethodPost) {
		return
	}
	companyID := companyFromRequest(w, r)
	if companyID == "" {
		return
	}

	var input blinvoicecompany.HaciendaLoginTestInput
	if err := decodeBody(r, &input); err != nil {
		writeResponse(w, http.StatusBadRequest, err.Error(), nil)
		handlertracking.Record(r, "TestHaciendaLoginFailed", handlertracking.Details{"status": http.StatusBadRequest})
		return
	}

	result, err := blinvoicecompany.BTestHaciendaLogin(companyID, input)
	if err != nil {
		var tooMany *blinvoicecompany.TooManyLoginTestsError
		if errors.As(err, &tooMany) {
			w.Header().Set("Retry-After", strconv.Itoa(blinvoicecompany.RetryAfterSeconds(tooMany.RetryAfter)))
		}
		status := writeError(w, err, "An internal error occurred while testing the connection with Hacienda")
		log.Printf("[HTestHaciendaLogin] Failed: status=%d error=%v", status, err)
		handlertracking.Record(r, "TestHaciendaLoginFailed", handlertracking.Details{"status": status})
		return
	}

	// Tracking: the result only. NEVER the user, the password, the token or
	// the text Hacienda answered.
	details := handlertracking.Details{
		"environment":       result.Environment,
		"code":              result.Code,
		"calledHacienda":    result.CalledHacienda,
		"usedSavedUser":     result.UsedSavedUser,
		"usedSavedPassword": result.UsedSavedPassword,
		"warnings":          len(result.Warnings),
	}
	if result.Login != nil {
		details["httpStatus"] = result.Login.HTTPStatus
		details["durationMs"] = result.Login.DurationMs
	}
	handlertracking.Record(r, "TestHaciendaLogin", details)

	message := "Hacienda refused the connection."
	switch {
	case result.OK:
		message = "Hacienda accepted the ATV user and password."
	case !result.CalledHacienda:
		message = "The connection was not tested with Hacienda: check the data first."
	}
	writeResponse(w, http.StatusOK, message, result)
}
