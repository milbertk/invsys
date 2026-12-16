package invoicekeystatusininvsys

import (
	"log"
	"net/http"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicekeystatus"
)

// HGetKeyStatus asks Hacienda the status of a key (invsys #18).
//
//	GET /companies/{companyId}/invoicing/key-status?key=<50 digits>
//
// The key may come with spaces or dashes. The tracking keeps the key, the
// status and the environment (never the ATV user or password).
func HGetKeyStatus(w http.ResponseWriter, r *http.Request) {
	user, ok := requesterFromRequest(w, r)
	if !ok || !requireOption(w, r, user, "GetKeyStatus") {
		return
	}
	key := blinvoicekeystatus.CleanKey(r.URL.Query().Get("key"))
	result, err := blinvoicekeystatus.BCheckKey(user.CompanyID, key)
	if err != nil {
		status := writeError(w, err, "An internal error occurred while checking the key")
		if status >= http.StatusInternalServerError {
			log.Printf("[HGetKeyStatus] Failed: status=%d companyId=%s error=%v", status, user.CompanyID, err)
		}
		handlertracking.Record(r, "GetKeyStatusFailed", handlertracking.Details{
			"status": status,
			"key":    key,
			"reason": errorReason(status),
		})
		return
	}
	handlertracking.Record(r, "GetKeyStatus", handlertracking.Details{
		"key":             result.Key,
		"documentType":    result.KeyInfo.DocumentType,
		"haciendaStatus":  result.Status,
		"environment":     result.Environment,
		"cached":          result.Cached,
		"receivedId":      result.ReceivedID,
		"receivedUpdated": result.ReceivedUpdated,
	})
	writeResponse(w, http.StatusOK, "Key checked.", result)
}

// errorReason: a short reason for the tracking (no technical details).
func errorReason(status int) string {
	switch status {
	case http.StatusBadRequest:
		return "invalid key"
	case http.StatusConflict:
		return "company setup or ATV credentials"
	case http.StatusTooManyRequests:
		return "hourly limit"
	case http.StatusServiceUnavailable:
		return "Hacienda unavailable"
	default:
		return "internal error"
	}
}
