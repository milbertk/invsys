package invoicevoiceininvsys

import (
	"net/http"
	"time"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicevoice"
)

// HGetVoiceUsage returns the sentences by voice of today and the daily limit
// of the plan (invsys #36).
//
//	GET /companies/{companyId}/invoicing/voice/usage
func HGetVoiceUsage(w http.ResponseWriter, r *http.Request) {
	user, ok := requesterFromRequest(w, r)
	if !ok || !requireInvoices(w, r, user, "GetVoiceUsage") {
		return
	}
	view, err := blinvoicevoice.BGetVoiceUsage(user.CompanyID, time.Now())
	if err != nil {
		failed(w, r, err, "GetVoiceUsage", "An internal error occurred while reading the voice usage", nil)
		return
	}
	handlertracking.Record(r, "GetVoiceUsage", usageDetails(view))
	writeResponse(w, http.StatusOK, "Voice usage retrieved.", view)
}
