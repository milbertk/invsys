package invoicereceivedininvsys

import (
	"log"
	"net/http"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicereceived"
)

// HTestMailbox tests a mailbox connection (nothing saved) (OWNER / MANAGER).
//
//	POST /companies/{companyId}/invoicing/mailbox/test   (same body as PUT)
func HTestMailbox(w http.ResponseWriter, r *http.Request) {
	user, ok := requesterFromRequest(w, r)
	if !ok {
		return
	}
	var input blinvoicereceived.MailboxInput
	if err := decodeBody(r, &input); err != nil {
		status := writeError(w, err, "")
		handlertracking.Record(r, "TestInvoicingMailboxFailed", handlertracking.Details{"status": status})
		return
	}
	result, err := blinvoicereceived.BTestMailbox(user.CompanyID, input)
	if err != nil {
		status := writeError(w, err, "An internal error occurred while testing the mailbox")
		log.Printf("[HTestMailbox] Failed: status=%d companyId=%s error=%v", status, user.CompanyID, err)
		handlertracking.Record(r, "TestInvoicingMailboxFailed", handlertracking.Details{"status": status})
		return
	}
	handlertracking.Record(r, "TestInvoicingMailbox", handlertracking.Details{
		"mode": input.Mode, "protocol": input.Protocol, "host": input.Host, "ok": result.OK, "messages": result.Messages,
	})
	writeResponse(w, http.StatusOK, result.Message, result)
}
