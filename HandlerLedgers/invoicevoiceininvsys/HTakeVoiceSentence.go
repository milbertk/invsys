package invoicevoiceininvsys

import (
	"net/http"
	"time"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicevoice"
)

// HTakeVoiceSentence counts ONE sentence of the "Invoice by voice" panel
// before the browser sends it to Aleph (invsys #36). 429 when the sentences
// of today are used, 403 when the plan does not include voice, 409 without
// an active plan. No body: the words never come to invsys.
//
//	POST /companies/{companyId}/invoicing/voice/usage
func HTakeVoiceSentence(w http.ResponseWriter, r *http.Request) {
	user, ok := requesterFromRequest(w, r)
	if !ok || !requireInvoices(w, r, user, "TakeVoiceSentence") {
		return
	}
	view, err := blinvoicevoice.BTakeVoiceSentence(user.CompanyID, time.Now())
	if err != nil {
		failed(w, r, err, "TakeVoiceSentence", "An internal error occurred while counting the sentence", nil)
		return
	}
	handlertracking.Record(r, "TakeVoiceSentence", usageDetails(view))
	writeResponse(w, http.StatusOK, "Sentence counted.", view)
}
