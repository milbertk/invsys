package blinvoiceissued

import (
	"database/sql"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/milbertk/invsys/bussunessLedger/blhaciendaapi"
	"github.com/milbertk/invsys/bussunessLedger/blhaciendasign"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicecompany"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicereceived"
	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
	"github.com/milbertk/invsys/dataBasesLedger/invoiceissued"
)

// Sending the electronic documents to Hacienda (invsys #24, 2026-12-03).
//
// A saved document waits in the sending QUEUE (bQueue.go, invsys #37): the
// save only wakes the sender up and never waits. The workers of the queue
// do every next step that is due:
//
//	NOT_SENT          sign with the .p12 of the company (once: SIGNED_XML),
//	                  send -> SENT. A note waits until the document it points
//	                  to was sent. Hacienda not answering -> try again
//	                  (1, 2, 5, 10, 30 minutes, then every hour).
//	SENT / PROCESSING ask for the answer (10 s, 30 s, 2 min, 10 min, then
//	                  every hour; it stops after 48 hours: "Check now").
//	                  aceptado -> ACCEPTED, rechazado -> REJECTED, error ->
//	                  ERROR; the answer XML is saved (HACIENDA_XML).
//	ACCEPTED          e-mail to the customer (bSendEmail.go).
//
// A wrong ATV password or a bad / expired .p12 is a configuration problem:
// it is shown on the document and NOT retried in a loop (a wrong password
// many times could lock the ATV user); invsys tries again by itself when the
// Company configuration is saved again, or with "Send now".
//
// The buttons of Issued documents -> View: "Send now" (NOT_SENT or ERROR),
// "Check now" (SENT, PROCESSING or ERROR) and "Resend e-mail" (ACCEPTED).

const (
	sendLease      = 2 * time.Minute  // a step that stopped in the middle is retried after this
	jobBatch       = 25               // documents per round of RunDueSteps (tests)
	configWait     = 30 * time.Minute // configuration problems: look again (no call to Hacienda while unchanged)
	notFoundResend = 15 * time.Minute // Hacienda still does not have a sent document: send it again
	stopChecking   = 48 * time.Hour   // no answer after this: only "Check now"
	waitNoteRetry  = time.Minute      // a note waits for its document
)

const (
	actionAuto  = ""
	actionSend  = "send"
	actionCheck = "check"
)

var (
	sendNow       = time.Now
	setupFn       = blinvoicecompany.LoadSendingSetup
	submitFn      = blhaciendaapi.Send
	statusFn      = blhaciendaapi.GetStatus
	afterSaveFn   = func(companyID string, issuedID int64) { wakeQueue() } // #37: the queue sends it
	busyMu        sync.Mutex
	busy          = map[int64]bool{} // documents being sent / checked / e-mailed now
	blockedConfig sync.Map           // companyID -> fingerprint of a configuration Hacienda refused
)

// sendRetryWait: waits after the Nth failed sending (Hacienda not answering).
func sendRetryWait(attempts int) time.Duration {
	switch {
	case attempts <= 1:
		return time.Minute
	case attempts == 2:
		return 2 * time.Minute
	case attempts == 3:
		return 5 * time.Minute
	case attempts == 4:
		return 10 * time.Minute
	case attempts == 5:
		return 30 * time.Minute
	default:
		return time.Hour
	}
}

// checkWait: the wait before asking the answer again, by the time since the
// document was sent (pure, tested).
func checkWait(since time.Duration) time.Duration {
	switch {
	case since < time.Minute:
		return 10 * time.Second
	case since < 5*time.Minute:
		return 30 * time.Second
	case since < 30*time.Minute:
		return 2 * time.Minute
	case since < 2*time.Hour:
		return 10 * time.Minute
	default:
		return time.Hour
	}
}

// lockDocument: one step at a time per document (false = busy). The set
// only holds the documents being worked on.
func lockDocument(issuedID int64) (func(), bool) {
	busyMu.Lock()
	defer busyMu.Unlock()
	if busy[issuedID] {
		return nil, false
	}
	busy[issuedID] = true
	return func() {
		busyMu.Lock()
		delete(busy, issuedID)
		busyMu.Unlock()
	}, true
}

func strPtr(value string) *string {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	return &value
}

func timePtr(t time.Time) *time.Time { return &t }

// apiReason is a short reason of a Hacienda API error for the screen.
func apiReason(err error) string {
	if errors.Is(err, blhaciendaapi.ErrUnavailable) {
		detail := strings.TrimSpace(strings.TrimPrefix(err.Error(), blhaciendaapi.ErrUnavailable.Error()))
		return strings.TrimSpace("Hacienda is not answering " + detail)
	}
	return err.Error()
}

// isConfigError: errors that only change when the company configuration
// changes (never retried in a loop).
func isConfigError(err error) bool {
	return errors.Is(err, blhaciendaapi.ErrBadCredentials) || errors.Is(err, blhaciendaapi.ErrNotAllowed) ||
		errors.Is(err, blhaciendasign.ErrBadKey) || errors.Is(err, blhaciendasign.ErrKeyExpired) ||
		errors.Is(err, blhaciendasign.ErrNotRSA) ||
		errors.Is(err, blinvoicecompany.ErrSendingNotHacienda) || errors.Is(err, blinvoicecompany.ErrSendingNoCredentials) ||
		errors.Is(err, blinvoicecompany.ErrSendingNoKey)
}

// SendAfterSave tells the queue a new electronic document is waiting (the
// save does not wait for it; invsys #37: no sending of its own).
func SendAfterSave(companyID string, issuedID int64) {
	afterSaveFn(companyID, issuedID)
}

// safeAdvance runs one step; a panic is logged and the job goes on.
func safeAdvance(companyID string, issuedID int64, action string) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("[sending] panic: issuedId=%d: %v", issuedID, r)
		}
	}()
	if _, err := advance(companyID, issuedID, action); err != nil {
		log.Printf("[sending] issuedId=%d: %v", issuedID, err)
	}
}

// advance does the next step of one document and returns a message for the
// screen. action: actionAuto (RunDueSteps), actionSend or actionCheck.
func advance(companyID string, issuedID int64, action string) (string, error) {
	return advanceStep(companyID, issuedID, action, false)
}

// advanceStep: claimed = the queue already took the document (invsys #37).
func advanceStep(companyID string, issuedID int64, action string, claimed bool) (string, error) {
	unlock, ok := lockDocument(issuedID)
	if !ok {
		if claimed {
			// A button works on it right now: the queue looks again soon
			// instead of waiting for the lease (invsys #37).
			if db, err := dbmanager.GetPostgresDB(); err == nil {
				return "", invoiceissued.Release(db, companyID, issuedID, sendNow().Add(queueBusyRetry))
			}
			return "", nil
		}
		if action == actionAuto {
			return "", nil
		}
		return "", ErrSendingBusy
	}
	defer unlock()

	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return "", err
	}
	doc, err := invoiceissued.SelectDocument(db, companyID, issuedID, false)
	if err != nil {
		return "", err
	}
	if doc == nil {
		return "", ErrNotFound
	}
	if !doc.Electronic || doc.DocumentKey == nil {
		return "", invalid("internal documents are not sent to Hacienda")
	}
	status := doc.HaciendaStatus
	switch action {
	case actionSend:
		if status != invoiceissued.HaciendaNotSent && status != invoiceissued.HaciendaError {
			return "", invalid("this document was already sent to Hacienda; use Check now")
		}
	case actionCheck:
		if status != invoiceissued.HaciendaSent && status != invoiceissued.HaciendaProcessing &&
			(status != invoiceissued.HaciendaError || doc.SentAt == nil) {
			return "", invalid("this document has not been sent to Hacienda yet; use Send now")
		}
	}
	if !claimed {
		taken, err := invoiceissued.Claim(db, companyID, issuedID, action != actionAuto, sendLease)
		if err != nil || !taken {
			return "", err
		}
	}

	s := &sender{db: db, doc: doc, manual: action != actionAuto, now: sendNow()}
	switch {
	case action == actionSend || (action == actionAuto && status == invoiceissued.HaciendaNotSent):
		return s.send()
	case action == actionCheck || (action == actionAuto && (status == invoiceissued.HaciendaSent || status == invoiceissued.HaciendaProcessing)):
		return s.check()
	case action == actionAuto && status == invoiceissued.HaciendaAccepted:
		return s.emailAuto()
	}
	// Nothing automatic for this status.
	return "", invoiceissued.SetNextAttempt(db, companyID, issuedID, nil, doc.LastError)
}

// sender is one step on one document.
type sender struct {
	db     *sql.DB
	doc    *invoiceissued.IssuedDocumentS
	manual bool
	now    time.Time
}

func (s *sender) key() string { return *s.doc.DocumentKey }

// later keeps the status and plans the next try.
func (s *sender) later(wait time.Duration, message string) (string, error) {
	next := s.now.Add(wait)
	return message, invoiceissued.SetNextAttempt(s.db, s.doc.CompanyID, s.doc.IssuedID, &next, strPtr(message))
}

// configProblem records a configuration problem (no loop: see the top).
func (s *sender) configProblem(fingerprint string, err error) (string, error) {
	if fingerprint != "" && (errors.Is(err, blhaciendaapi.ErrBadCredentials) || errors.Is(err, blhaciendaapi.ErrNotAllowed) ||
		errors.Is(err, blhaciendasign.ErrBadKey) || errors.Is(err, blhaciendasign.ErrKeyExpired) || errors.Is(err, blhaciendasign.ErrNotRSA)) {
		blockedConfig.Store(s.doc.CompanyID, fingerprint)
	}
	return s.later(configWait, "Company configuration: "+err.Error())
}

// credentials loads the configuration; a document made in another Hacienda
// environment is never sent with these credentials.
func (s *sender) credentials() (*blinvoicecompany.SendingSetup, string, error) {
	setup, err := setupFn(s.doc.CompanyID)
	if err != nil {
		if isConfigError(err) {
			message, saveErr := s.configProblem("", err)
			return nil, message, saveErr
		}
		return nil, "", err
	}
	if s.doc.Environment != nil && !strings.EqualFold(strings.TrimSpace(*s.doc.Environment), setup.Environment) {
		detail := fmt.Sprintf("This document was made in %s and the company now uses %s: it is never sent or checked there. Issue a new document.",
			strings.ToUpper(*s.doc.Environment), setup.Environment)
		if s.doc.HaciendaStatus == invoiceissued.HaciendaNotSent || s.doc.HaciendaStatus == invoiceissued.HaciendaError {
			_, err := s.final(invoiceissued.HaciendaError, &detail, nil, invoiceissued.EventHaciendaError, detail)
			return nil, detail, err
		}
		return nil, detail, invoiceissued.SetNextAttempt(s.db, s.doc.CompanyID, s.doc.IssuedID, nil, &detail)
	}
	if s.manual {
		blhaciendaapi.ForgetRefused(s.apiCredentials(setup)) // the user asked: try the login again (invsys #37)
	}
	if blocked, ok := blockedConfig.Load(s.doc.CompanyID); ok {
		if blocked == setup.Fingerprint && !s.manual {
			message := ""
			if s.doc.LastError != nil {
				message = *s.doc.LastError
			}
			next := s.now.Add(configWait)
			return nil, message, invoiceissued.SetNextAttempt(s.db, s.doc.CompanyID, s.doc.IssuedID, &next, s.doc.LastError)
		}
		if blocked != setup.Fingerprint {
			blockedConfig.Delete(s.doc.CompanyID) // the configuration changed: try again
		}
	}
	return setup, "", nil
}

func (s *sender) apiCredentials(setup *blinvoicecompany.SendingSetup) blhaciendaapi.Credentials {
	return blhaciendaapi.Credentials{Environment: setup.Environment, Username: setup.Username, Password: setup.Password}
}

// signedXML returns the signed XML of the document (signed once, then kept).
func (s *sender) signedXML(setup *blinvoicecompany.SendingSetup) ([]byte, error) {
	file, err := invoiceissued.SelectFileContent(s.doc.CompanyID, s.doc.IssuedID, invoiceissued.FileSignedXML)
	if err != nil {
		return nil, err
	}
	if file != nil && len(file.Content) > 0 {
		return file.Content, nil
	}
	unsigned, err := invoiceissued.SelectFileContent(s.doc.CompanyID, s.doc.IssuedID, invoiceissued.FileXML)
	if err != nil {
		return nil, err
	}
	if unsigned == nil {
		return nil, errors.New("the document has no XML")
	}
	key, err := blhaciendasign.OpenKey(setup.P12, setup.PIN, s.now)
	if err != nil {
		return nil, err
	}
	signed, err := blhaciendasign.Sign(unsigned.Content, key, s.now)
	if err != nil {
		return nil, err
	}
	if err := invoiceissued.SaveFile(s.db, s.doc.IssuedID, invoiceissued.FileSignedXML, xmlFileName(s.key()), signed); err != nil {
		return nil, err
	}
	return signed, nil
}

// send signs and sends a NOT_SENT (or ERROR) document.
func (s *sender) send() (string, error) {
	doc := s.doc
	// 1. A note (or a replacement) waits for the document it points to.
	if doc.ReferenceIssuedID != nil {
		ref, err := invoiceissued.SelectDocument(s.db, doc.CompanyID, *doc.ReferenceIssuedID, false)
		if err != nil {
			return "", err
		}
		if ref != nil && ref.Electronic && ref.HaciendaStatus == invoiceissued.HaciendaNotSent {
			return s.later(waitNoteRetry, fmt.Sprintf("Waiting: the document it points to (%s) is not sent to Hacienda yet.", ref.Consecutive))
		}
	}
	// 2. Configuration.
	setup, message, err := s.credentials()
	if setup == nil {
		return message, err
	}
	creds := s.apiCredentials(setup)
	// 3. The signed XML.
	signed, err := s.signedXML(setup)
	if err != nil {
		if isConfigError(err) {
			return s.configProblem(setup.Fingerprint, err)
		}
		return s.later(time.Hour, "Could not sign the document: "+err.Error())
	}
	// 4. A try before may have reached Hacienda without its answer.
	if doc.SendAttempts > 0 || doc.SentAt != nil {
		answer, err := statusFn(creds, s.key())
		switch {
		case err == nil && answer.Found:
			return s.apply(answer, true)
		case err != nil && isConfigError(err):
			return s.configProblem(setup.Fingerprint, err)
		}
	}
	// 5. Send.
	submission, err := blhaciendaapi.SubmissionFromXML(signed)
	if err != nil {
		return s.later(time.Hour, "Could not read the signed XML: "+err.Error())
	}
	result, err := submitFn(creds, submission)
	if err != nil {
		if isConfigError(err) {
			return s.configProblem(setup.Fingerprint, err)
		}
		message := apiReason(err) + "; invsys tries again by itself."
		next := s.now.Add(sendRetryWait(doc.SendAttempts + 1))
		_, saveErr := invoiceissued.UpdateSending(s.db, doc.CompanyID, doc.IssuedID, invoiceissued.SendingUpdate{
			Status: doc.HaciendaStatus, Detail: doc.HaciendaDetail, AddAttempt: true, NextAttemptAt: &next,
			LastError: &message, ExpectedStatus: doc.HaciendaStatus,
		})
		return message, saveErr
	}
	blockedConfig.Delete(doc.CompanyID) // Hacienda took the credentials

	if result.Refused {
		detail := "Hacienda refused the sending: " + result.Cause
		return s.finalWith(invoiceissued.HaciendaError, &detail, nil, true, invoiceissued.EventHaciendaError, detail)
	}
	next := s.now.Add(checkWait(0))
	eventText := "Enviado a Hacienda (" + setup.Environment + ")"
	if result.AlreadyReceived {
		eventText += "; Hacienda ya lo tenía"
	}
	err = dbmanager.WithTx(func(tx *sql.Tx) error {
		changed, err := invoiceissued.UpdateSending(tx, doc.CompanyID, doc.IssuedID, invoiceissued.SendingUpdate{
			Status: invoiceissued.HaciendaSent, SentAt: timePtr(s.now), AddAttempt: true, NextAttemptAt: &next,
			ExpectedStatus: doc.HaciendaStatus,
		})
		if err != nil || !changed {
			return err
		}
		return invoiceissued.InsertEvent(tx, doc.IssuedID, invoiceissued.EventSent, &eventText, nil, "")
	})
	if err != nil {
		return "", err
	}
	return "Sent to Hacienda; waiting for its answer.", nil
}

// check asks Hacienda for the answer of a sent document.
func (s *sender) check() (string, error) {
	setup, message, err := s.credentials()
	if setup == nil {
		return message, err
	}
	answer, err := statusFn(s.apiCredentials(setup), s.key())
	if err != nil {
		if isConfigError(err) {
			return s.configProblem(setup.Fingerprint, err)
		}
		return s.later(checkWait(s.sinceSent()), apiReason(err)+"; invsys asks again by itself.")
	}
	blockedConfig.Delete(s.doc.CompanyID)
	return s.apply(answer, false)
}

func (s *sender) sinceSent() time.Duration {
	if s.doc.SentAt == nil {
		return 0
	}
	return s.now.Sub(*s.doc.SentAt)
}

// apply saves what Hacienda answered. fromSend: asked before sending again
// (the document is NOT_SENT or ERROR here).
func (s *sender) apply(answer *blhaciendaapi.StatusAnswer, fromSend bool) (string, error) {
	doc := s.doc
	var sentAt *time.Time
	if doc.SentAt == nil {
		sentAt = timePtr(s.now)
	}
	if !answer.Found {
		since := s.sinceSent()
		if since >= notFoundResend {
			message := "Hacienda does not have the document; invsys sends it again."
			next := s.now.Add(waitNoteRetry)
			_, err := invoiceissued.UpdateSending(s.db, doc.CompanyID, doc.IssuedID, invoiceissued.SendingUpdate{
				Status: invoiceissued.HaciendaNotSent, NextAttemptAt: &next, LastError: &message, ExpectedStatus: doc.HaciendaStatus,
			})
			return message, err
		}
		return s.later(checkWait(since), "Hacienda has not registered the document yet.")
	}

	var detail *string
	if len(answer.AnswerXML) > 0 {
		if parsed, err := blinvoicereceived.ReadHaciendaAnswer(answer.AnswerXML); err == nil {
			detail = strPtr(strings.TrimSpace(parsed.Detail))
		}
	}
	switch answer.State {
	case "aceptado":
		return s.finalAnswer(invoiceissued.HaciendaAccepted, detail, sentAt, answer.AnswerXML, invoiceissued.EventAccepted, "Aceptado por Hacienda")
	case "rechazado":
		text := "Rechazado por Hacienda"
		if detail != nil {
			text += ": " + *detail
		}
		return s.finalAnswer(invoiceissued.HaciendaRejected, detail, sentAt, answer.AnswerXML, invoiceissued.EventRejected, text)
	case "error":
		if detail == nil {
			detail = strPtr("Hacienda could not process the document (ind-estado: error).")
		}
		return s.finalAnswer(invoiceissued.HaciendaError, detail, sentAt, answer.AnswerXML, invoiceissued.EventHaciendaError, "Error en Hacienda: "+*detail)
	}
	// recibido / procesando: ask again later.
	since := s.sinceSent()
	var next *time.Time
	message := "Hacienda is processing the document."
	if since < stopChecking {
		next = timePtr(s.now.Add(checkWait(since)))
	} else {
		message = "Hacienda has not answered in 48 hours; press Check now later."
	}
	_, err := invoiceissued.UpdateSending(s.db, doc.CompanyID, doc.IssuedID, invoiceissued.SendingUpdate{
		Status: invoiceissued.HaciendaProcessing, SentAt: sentAt, NextAttemptAt: next, LastError: strPtr(message),
		ExpectedStatus: doc.HaciendaStatus,
	})
	return message, err
}

// final saves a final status without an answer XML.
func (s *sender) final(status string, detail *string, sentAt *time.Time, event, eventText string) (string, error) {
	return s.finalWith(status, detail, sentAt, false, event, eventText)
}

func (s *sender) finalWith(status string, detail *string, sentAt *time.Time, addAttempt bool, event, eventText string) (string, error) {
	err := dbmanager.WithTx(func(tx *sql.Tx) error {
		changed, err := invoiceissued.UpdateSending(tx, s.doc.CompanyID, s.doc.IssuedID, invoiceissued.SendingUpdate{
			Status: status, Detail: detail, SentAt: sentAt, AnsweredAt: timePtr(s.now), AddAttempt: addAttempt,
			LastError: nil, ExpectedStatus: s.doc.HaciendaStatus,
		})
		if err != nil || !changed {
			return err
		}
		return invoiceissued.InsertEvent(tx, s.doc.IssuedID, event, &eventText, nil, "")
	})
	if err != nil {
		return "", err
	}
	return eventText, nil
}

// finalAnswer saves ACCEPTED / REJECTED / ERROR with the answer of Hacienda.
// A rejected note or replacement releases the document it pointed to; an
// accepted document is e-mailed to the customer.
func (s *sender) finalAnswer(status string, detail *string, sentAt *time.Time, answerXML []byte, event, eventText string) (string, error) {
	doc := s.doc
	var next *time.Time
	emailPending := status == invoiceissued.HaciendaAccepted && doc.EmailSentAt == nil && len(documentEmails(doc)) > 0
	if emailPending {
		next = timePtr(s.now.Add(sendLease)) // the job e-mails it if this run stops
	}
	err := dbmanager.WithTx(func(tx *sql.Tx) error {
		changed, err := invoiceissued.UpdateSending(tx, doc.CompanyID, doc.IssuedID, invoiceissued.SendingUpdate{
			Status: status, Detail: detail, SentAt: sentAt, AnsweredAt: timePtr(s.now), NextAttemptAt: next,
			ExpectedStatus: doc.HaciendaStatus,
		})
		if err != nil || !changed {
			return err
		}
		if len(answerXML) > 0 {
			if err := invoiceissued.SaveFile(tx, doc.IssuedID, invoiceissued.FileHaciendaXML, answerFileName(s.key()), answerXML); err != nil {
				return err
			}
		}
		text := eventText
		if len([]rune(text)) > 480 {
			text = string([]rune(text)[:480]) + "…"
		}
		if err := invoiceissued.InsertEvent(tx, doc.IssuedID, event, &text, nil, ""); err != nil {
			return err
		}
		if status == invoiceissued.HaciendaRejected {
			return releaseRejected(tx, doc)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if emailPending {
		fresh, err := invoiceissued.SelectDocument(s.db, doc.CompanyID, doc.IssuedID, false)
		if err == nil && fresh != nil {
			s.doc = fresh
			if message, err := s.deliver(documentEmails(fresh), true); err != nil {
				log.Printf("[sending] e-mail issuedId=%d: %v", doc.IssuedID, err)
			} else if message != "" {
				return eventText + ". " + message, nil
			}
		}
	}
	return eventText, nil
}

// releaseRejected: a note or replacement that Hacienda rejected does not
// cancel / replace the document it points to anymore (invsys #24).
func releaseRejected(tx *sql.Tx, doc *invoiceissued.IssuedDocumentS) error {
	if doc.ReferenceIssuedID == nil {
		return nil
	}
	refID := *doc.ReferenceIssuedID
	noteID := doc.IssuedID
	name := documentName(doc.DocumentType, doc.Electronic) + " " + doc.Consecutive
	switch doc.Purpose {
	case invoiceissued.PurposeAnnulment:
		changed, err := invoiceissued.ClearCancelledBy(tx, doc.CompanyID, refID, noteID)
		if err != nil {
			return err
		}
		if changed {
			text := "La " + name + " que lo anulaba fue rechazada por Hacienda; el documento vuelve a estar activo"
			if err := invoiceissued.InsertEvent(tx, refID, invoiceissued.EventReactivated, &text, &noteID, ""); err != nil {
				return err
			}
		}
		// A debit note that cancelled a credit note: that credit note cancels
		// its own document again.
		if doc.DocumentType != TypeDebitNote {
			return nil
		}
		credit, err := invoiceissued.SelectDocument(tx, doc.CompanyID, refID, true)
		if err != nil || credit == nil {
			return err
		}
		if credit.DocumentType != TypeCreditNote || credit.Purpose != invoiceissued.PurposeAnnulment ||
			credit.ReferenceIssuedID == nil || !invoiceissued.NoteIsActive(*credit) {
			return nil
		}
		creditID := credit.IssuedID
		again, err := invoiceissued.SetCancelledBy(tx, doc.CompanyID, *credit.ReferenceIssuedID, creditID)
		if err != nil {
			return err
		}
		if again {
			text := "La " + name + " fue rechazada por Hacienda; la " + documentName(credit.DocumentType, credit.Electronic) +
				" " + credit.Consecutive + " vuelve a anular este documento"
			return invoiceissued.InsertEvent(tx, *credit.ReferenceIssuedID, invoiceissued.EventCancelled, &text, &creditID, "")
		}
	case invoiceissued.PurposeReplacement:
		changed, err := invoiceissued.ClearReplacedBy(tx, doc.CompanyID, refID, noteID)
		if err != nil {
			return err
		}
		if changed {
			text := "El documento que lo reemplazaba (" + name + ") fue rechazado por Hacienda; puede reemplazarse de nuevo"
			return invoiceissued.InsertEvent(tx, refID, invoiceissued.EventReactivated, &text, &noteID, "")
		}
	}
	return nil
}

func answerFileName(key string) string {
	return key + "_respuesta.xml"
}

// SendingResultView is the answer of the Send now / Check now / Resend
// e-mail buttons.
type SendingResultView struct {
	Message  string        `json:"message"`
	Document *DocumentView `json:"document"`
}

func resultOf(companyID string, issuedID int64, message string) (*SendingResultView, error) {
	view, err := BGetIssuedDocument(companyID, issuedID)
	if err != nil {
		return nil, err
	}
	if message == "" {
		message = "Nothing to do now."
	}
	return &SendingResultView{Message: message, Document: view}, nil
}

// BSendDocument is "Send now": signs and sends a NOT_SENT (or ERROR) document.
func BSendDocument(companyID string, issuedID int64) (*SendingResultView, error) {
	message, err := advance(strings.TrimSpace(companyID), issuedID, actionSend)
	if err != nil {
		return nil, err
	}
	return resultOf(companyID, issuedID, message)
}

// BCheckDocument is "Check now": asks Hacienda for the answer.
func BCheckDocument(companyID string, issuedID int64) (*SendingResultView, error) {
	message, err := advance(strings.TrimSpace(companyID), issuedID, actionCheck)
	if err != nil {
		return nil, err
	}
	return resultOf(companyID, issuedID, message)
}

// jobOnce starts the job only once.
var jobOnce sync.Once

// StartSendingJob starts the sending queue of this process with the .env
// values (main.go; invsys #37).
func StartSendingJob() {
	jobOnce.Do(func() {
		cfg, problems := LoadQueueConfig()
		for _, problem := range problems {
			log.Printf("Sending queue WARNING: %s", problem)
		}
		StartSendingQueue(cfg)
	})
}

// RunDueSteps does the due steps of up to jobBatch documents, one after the
// other (one round by hand; used by the integration tests).
func RunDueSteps() {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("[sending] panic in the job: %v", r)
		}
	}()
	due, err := invoiceissued.SelectDue(jobBatch)
	if err != nil {
		log.Printf("[sending] %v", err)
		return
	}
	for _, d := range due {
		safeAdvance(d.CompanyID, d.IssuedID, actionAuto)
	}
}

// SendingSummary is one log line for the startup (never a secret).
func SendingSummary() string {
	email := "customer e-mails on"
	if problem := emailConfigFn().SMTPProblem(); problem != "" {
		email = "customer e-mails off (" + problem + ")"
	}
	return fmt.Sprintf("queue %s; %s", QueueSummary(), email)
}
