package invoicevoiceininvsys

import (
	"net/http"
	"time"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicevoice"
)

// HGiveBackVoiceSentence gives back ONE sentence of today (invsys #38): the
// "Invoice by voice" panel counted it, but Aleph could not answer (no
// connection, an error of usersAppAK). Never below 0. 409 without an active
// plan. No body: the words never come to invsys.
//
//	POST /companies/{companyId}/invoicing/voice/usage/return
func HGiveBackVoiceSentence(w http.ResponseWriter, r *http.Request) {
	user, ok := requesterFromRequest(w, r)
	if !ok || !requireInvoices(w, r, user, "GiveBackVoiceSentence") {
		return
	}
	view, err := blinvoicevoice.BGiveBackVoiceSentence(user.CompanyID, time.Now())
	if err != nil {
		failed(w, r, err, "GiveBackVoiceSentence", "An internal error occurred while giving the sentence back", nil)
		return
	}
	handlertracking.Record(r, "GiveBackVoiceSentence", usageDetails(view))
	writeResponse(w, http.StatusOK, "Sentence given back.", view)
}
