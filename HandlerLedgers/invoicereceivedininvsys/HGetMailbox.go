package invoicereceivedininvsys

import (
	"log"
	"net/http"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicereceived"
)

// HGetMailbox returns the mailbox settings of the company (no password) and
// the result of its last check.
//
//	GET /companies/{companyId}/invoicing/mailbox
func HGetMailbox(w http.ResponseWriter, r *http.Request) {
	user, ok := requesterFromRequest(w, r)
	if !ok || !requireOption(w, r, user, "GetInvoicingMailbox") {
		return
	}
	view, err := blinvoicereceived.BGetMailbox(user.CompanyID)
	if err != nil {
		status := writeError(w, err, "An internal error occurred while loading the mailbox")
		log.Printf("[HGetMailbox] Failed: status=%d companyId=%s error=%v", status, user.CompanyID, err)
		handlertracking.Record(r, "GetInvoicingMailboxFailed", handlertracking.Details{"status": status})
		return
	}
	handlertracking.Record(r, "GetInvoicingMailbox", handlertracking.Details{"mode": view.Mode, "protocol": view.Protocol})
	writeResponse(w, http.StatusOK, "Mailbox loaded.", view)
}
