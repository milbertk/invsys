package invoicereceivedininvsys

import (
	"log"
	"net/http"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicereceived"
)

// HCheckMailbox checks the mailbox of the company now.
//
//	POST /companies/{companyId}/invoicing/mailbox/check
func HCheckMailbox(w http.ResponseWriter, r *http.Request) {
	user, ok := requesterFromRequest(w, r)
	if !ok || !requireOption(w, r, user, "CheckInvoicingMailbox") {
		return
	}
	result, err := blinvoicereceived.BCheckNow(user.CompanyID)
	if err != nil {
		status := writeError(w, err, "An internal error occurred while checking the mailbox")
		log.Printf("[HCheckMailbox] Failed: status=%d companyId=%s error=%v", status, user.CompanyID, err)
		handlertracking.Record(r, "CheckInvoicingMailboxFailed", handlertracking.Details{"status": status})
		return
	}
	handlertracking.Record(r, "CheckInvoicingMailbox", handlertracking.Details{
		"ok": result.OK, "emailsRead": result.EmailsRead, "newDocuments": result.NewDocuments,
		"updated": result.Updated, "skipped": result.Skipped,
	})
	writeResponse(w, http.StatusOK, result.Message, result)
}
