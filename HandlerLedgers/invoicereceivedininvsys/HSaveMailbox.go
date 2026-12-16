package invoicereceivedininvsys

import (
	"log"
	"net/http"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicereceived"
)

// HSaveMailbox saves the mailbox settings of the company (OWNER / MANAGER).
//
//	PUT /companies/{companyId}/invoicing/mailbox
//	{ "mode": "OFF|OWN|ALEPHK", "protocol": "IMAP|POP3", "host", "port", "security": "SSL|STARTTLS",
//	  "username", "password" (empty = keep), "folder" }
func HSaveMailbox(w http.ResponseWriter, r *http.Request) {
	user, ok := requesterFromRequest(w, r)
	if !ok {
		return
	}
	var input blinvoicereceived.MailboxInput
	if err := decodeBody(r, &input); err != nil {
		status := writeError(w, err, "")
		handlertracking.Record(r, "SaveInvoicingMailboxFailed", handlertracking.Details{"status": status})
		return
	}
	view, err := blinvoicereceived.BSaveMailbox(user.CompanyID, user.UID, input)
	if err != nil {
		status := writeError(w, err, "An internal error occurred while saving the mailbox")
		log.Printf("[HSaveMailbox] Failed: status=%d companyId=%s error=%v", status, user.CompanyID, err)
		handlertracking.Record(r, "SaveInvoicingMailboxFailed", handlertracking.Details{"status": status, "mode": input.Mode})
		return
	}
	// Never the password; the server and user help support.
	handlertracking.Record(r, "SaveInvoicingMailbox", handlertracking.Details{
		"mode": view.Mode, "protocol": view.Protocol, "host": view.Host, "port": view.Port,
		"security": view.Security, "username": view.Username, "folder": view.Folder,
		"passwordChanged": input.Password != "",
	})
	writeResponse(w, http.StatusOK, "Mailbox saved.", view)
}
