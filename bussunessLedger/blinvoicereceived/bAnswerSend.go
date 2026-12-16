package blinvoicereceived

import (
	"database/sql"
	"errors"
	"fmt"
	"log"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/milbertk/invsys/bussunessLedger/blhaciendaapi"
	"github.com/milbertk/invsys/bussunessLedger/blhaciendasign"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicecompany"
	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
	"github.com/milbertk/invsys/dataBasesLedger/invoicecashregister"
	"github.com/milbertk/invsys/dataBasesLedger/invoicecompany"
	"github.com/milbertk/invsys/dataBasesLedger/invoiceissued"
	"github.com/milbertk/invsys/dataBasesLedger/invoicereceived"
)

// Sending the answers of the company to Hacienda (invsys #39, 2026-12-07).
//
// "Send to Hacienda" makes the answer final: it takes its consecutive
// (branch + terminal of the default cash register, type 05 / 06 / 07), its
// date, the activity of the company and the Hacienda environment, and it can
// not be changed anymore. The background sender of this file then:
//
//	NOT_SENT          builds and signs the MensajeReceptor once (ANSWER_XML)
//	                  and sends it (POST recepcion with consecutivoReceptor)
//	                  -> SENT. Hacienda not answering: 1, 2, 5, 10, 30
//	                  minutes, then every hour.
//	SENT / PROCESSING asks for the answer (GET recepcion/{clave}-{consecutivo}):
//	                  10 s, 30 s, 2 min, 10 min, then every hour; it stops
//	                  after 48 hours ("Check now").
//	                  aceptado -> ACCEPTED, rechazado -> REJECTED, error ->
//	                  ERROR; the answer of Hacienda is kept (ANSWER_HACIENDA_XML).
//	REJECTED / ERROR  the company can answer again (new consecutive).
//
// A wrong ATV password or a bad .p12 is a configuration problem: it is shown
// and looked at again after 30 minutes (blhaciendaapi does not repeat a
// refused login), or at once with "Send now". The same credentials as the
// issued documents are used (Company configuration).

const (
	answerLease          = 2 * time.Minute
	answerBatch          = 25
	answerConfigWait     = 30 * time.Minute
	answerNotFoundResend = 15 * time.Minute
	answerStopChecking   = 48 * time.Hour
	answerTick           = 30 * time.Second
	answerNotFoundRetry  = time.Minute
)

const (
	answerActionAuto  = ""
	answerActionSend  = "send"
	answerActionCheck = "check"
)

var (
	answerNow      = time.Now
	answerSetupFn  = blinvoicecompany.LoadSendingSetup
	answerSubmitFn = blhaciendaapi.Send
	answerStatusFn = blhaciendaapi.GetStatus
	answerBusyMu   sync.Mutex
	answerBusy     = map[int64]bool{}
	answerWake     = make(chan struct{}, 1)
)

// Errors of the sending of an answer.
var (
	// ErrAnswerBusy: a step of the same answer is running right now.
	ErrAnswerBusy = errors.New("this answer is being sent or checked right now; try again in a moment")
)

// answerRetryWait: waits after the Nth failed sending (Hacienda not answering).
func answerRetryWait(attempts int) time.Duration {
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

// answerCheckWait: the wait before asking again, by the time since sending.
func answerCheckWait(since time.Duration) time.Duration {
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

func lockAnswer(receivedID int64) (func(), bool) {
	answerBusyMu.Lock()
	defer answerBusyMu.Unlock()
	if answerBusy[receivedID] {
		return nil, false
	}
	answerBusy[receivedID] = true
	return func() {
		answerBusyMu.Lock()
		delete(answerBusy, receivedID)
		answerBusyMu.Unlock()
	}, true
}

func textPtr(value string) *string {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	return &value
}

func whenPtr(t time.Time) *time.Time { return &t }

func answerAPIReason(err error) string {
	if errors.Is(err, blhaciendaapi.ErrUnavailable) {
		detail := strings.TrimSpace(strings.TrimPrefix(err.Error(), blhaciendaapi.ErrUnavailable.Error()))
		return strings.TrimSpace("Hacienda is not answering " + detail)
	}
	return err.Error()
}

func answerConfigError(err error) bool {
	return errors.Is(err, blhaciendaapi.ErrBadCredentials) || errors.Is(err, blhaciendaapi.ErrNotAllowed) ||
		errors.Is(err, blhaciendasign.ErrBadKey) || errors.Is(err, blhaciendasign.ErrKeyExpired) ||
		errors.Is(err, blhaciendasign.ErrNotRSA) ||
		errors.Is(err, blinvoicecompany.ErrSendingNotHacienda) || errors.Is(err, blinvoicecompany.ErrSendingNoCredentials) ||
		errors.Is(err, blinvoicecompany.ErrSendingNoKey)
}

// setupProblem turns a configuration error into a message for the screen.
func setupProblem(err error) error {
	switch {
	case errors.Is(err, blinvoicecompany.ErrSendingNotHacienda):
		return ErrNotHacienda
	case errors.Is(err, blinvoicecompany.ErrSendingNoCredentials):
		return invalid("save the ATV user and password of Hacienda in Company configuration first")
	case errors.Is(err, blinvoicecompany.ErrSendingNoKey):
		return invalid("save the signing key (.p12) and its PIN in Company configuration first")
	}
	return err
}

// sendBlockedReason says why an answer of this document can not be sent to
// Hacienda (pure; "" = it can). The configuration of the company is checked
// when the answer is sent.
func sendBlockedReason(d *invoicereceived.ReceivedDocumentS) string {
	switch {
	case d.ReceiverMatches == nil || !*d.ReceiverMatches:
		return "This document was not issued to the identification of your company; Hacienda only takes the answer of its receiver."
	case d.HaciendaStatus == invoicereceived.HaciendaRejected:
		return "Hacienda rejected this document of the supplier; it can not be answered."
	case d.Total == nil:
		return "The XML of the document has no total."
	case d.IssuerID == nil || strings.TrimSpace(*d.IssuerID) == "" || d.IssuerIDType == nil:
		return "The XML of the document has no identification of the supplier."
	case d.ReceiverID == nil || !answerReceiverPattern.MatchString(strings.TrimSpace(*d.ReceiverID)) || d.ReceiverIDType == nil:
		return "The identification of the receiver in the XML is not valid for an answer."
	}
	return ""
}

// canSendAnswer: "Send to Hacienda" (a saved answer) or "Send now".
func canSendAnswer(d *invoicereceived.ReceivedDocumentS) bool {
	if d.AnswerMessageType == nil || sendBlockedReason(d) != "" {
		return false
	}
	if !d.AnswerSent {
		return true
	}
	return d.AnswerHaciendaStatus == invoicereceived.AnswerNotSent || d.AnswerHaciendaStatus == invoicereceived.AnswerError
}

// canCheckAnswer: "Check now".
func canCheckAnswer(d *invoicereceived.ReceivedDocumentS) bool {
	if !d.AnswerSent {
		return false
	}
	switch d.AnswerHaciendaStatus {
	case invoicereceived.AnswerSent, invoicereceived.AnswerProcessing:
		return true
	case invoicereceived.AnswerError:
		return d.AnswerSentAt != nil
	}
	return false
}

// submitPlan is what the submit of an answer needs (read before the
// transaction).
type submitPlan struct {
	Environment string
	Activity    string
	Branch      string // of the Hacienda configuration (when there is no default register)
	Terminal    string
}

var activityPattern = regexp.MustCompile(`^[0-9.]{1,6}$`)

// prepareSubmit checks the document and the configuration of the company.
func prepareSubmit(companyID string, d *invoicereceived.ReceivedDocumentS) (*submitPlan, error) {
	if reason := sendBlockedReason(d); reason != "" {
		return nil, invalid("%s", reason)
	}
	setup, err := answerSetupFn(companyID)
	if err != nil {
		return nil, setupProblem(err)
	}
	config := invoicecompany.HaciendaConfigS{CompanyID: companyID}
	if err := config.Select(); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotHacienda
		}
		return nil, err
	}
	companyNumber := digits(config.IdentificationNumber)
	if companyNumber != "" && d.ReceiverID != nil && digits(*d.ReceiverID) != companyNumber {
		return nil, invalid("this document was issued to %s and your company is %s in Company configuration", digits(*d.ReceiverID), companyNumber)
	}
	plan := &submitPlan{Environment: setup.Environment, Branch: config.BranchCode, Terminal: config.TerminalCode}
	activities, err := invoicecompany.SelectActivities(companyID, false)
	if err != nil {
		return nil, err
	}
	for _, a := range activities {
		code := strings.TrimSpace(a.ActivityCode)
		if !activityPattern.MatchString(code) {
			continue
		}
		if a.IsDefault || plan.Activity == "" {
			plan.Activity = code
		}
	}
	return plan, nil
}

// applySubmit takes the consecutive and marks the answer as final (in the
// transaction of the save).
func applySubmit(tx *sql.Tx, companyID, userID string, d *invoicereceived.ReceivedDocumentS, plan *submitPlan) (*invoicereceived.ReceivedDocumentS, error) {
	if d.AnswerMessageType == nil {
		return nil, invalid("save the answer first")
	}
	messageType := *d.AnswerMessageType
	branch, terminal := plan.Branch, plan.Terminal
	if register, err := invoicecashregister.SelectDefaultRegister(tx, companyID); err != nil {
		return nil, err
	} else if register != nil {
		branch, terminal = register.BranchCode, register.TerminalCode
	}
	if strings.TrimSpace(branch) == "" {
		branch = "001"
	}
	if strings.TrimSpace(terminal) == "" {
		terminal = "00001"
	}
	branch, terminal = fmt.Sprintf("%03s", strings.TrimSpace(branch)), fmt.Sprintf("%05s", strings.TrimSpace(terminal))
	number, err := invoiceissued.NextNumber(tx, companyID, messageType, branch, terminal)
	if err != nil {
		return nil, err
	}
	consecutive, err := answerConsecutive(branch, terminal, messageType, number)
	if err != nil {
		return nil, err
	}
	submitted, err := invoicereceived.SubmitAnswer(tx, companyID, d.ReceivedID, consecutive, plan.Activity, plan.Environment, answerNow())
	if err != nil {
		return nil, err
	}
	if submitted == nil {
		return nil, invalid("this answer was already sent to Hacienda")
	}
	text := fmt.Sprintf("Respuesta %s lista para enviar a Hacienda (%s), consecutivo %s", messageType, plan.Environment, consecutive)
	if err := invoicereceived.InsertEvent(tx, d.ReceivedID, invoicereceived.EventAnswerSubmitted, &text, userID); err != nil {
		return nil, err
	}
	return submitted, nil
}

// wakeAnswers tells the sender an answer is waiting.
func wakeAnswers() {
	select {
	case answerWake <- struct{}{}:
	default:
	}
}

// answerAdvance does the next step of one answer and returns a message for
// the screen. userID: who pressed the button ("" = the background sender).
func answerAdvance(companyID string, receivedID int64, action, userID string) (string, error) {
	unlock, ok := lockAnswer(receivedID)
	if !ok {
		if action == answerActionAuto {
			return "", nil
		}
		return "", ErrAnswerBusy
	}
	defer unlock()

	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return "", err
	}
	doc, err := invoicereceived.SelectDocument(companyID, receivedID)
	if err != nil {
		return "", err
	}
	if doc == nil {
		return "", ErrNotFound
	}
	if !doc.AnswerSent || doc.AnswerConsecutive == nil {
		if action == answerActionAuto {
			return "", invoicereceived.SetAnswerNextAttempt(db, companyID, receivedID, nil, nil)
		}
		return "", invalid("this answer has not been sent to Hacienda; use Send to Hacienda")
	}
	status := doc.AnswerHaciendaStatus
	switch action {
	case answerActionSend:
		if status != invoicereceived.AnswerNotSent && status != invoicereceived.AnswerError {
			return "", invalid("this answer was already sent to Hacienda; use Check now")
		}
	case answerActionCheck:
		if !canCheckAnswer(doc) {
			return "", invalid("this answer has not reached Hacienda yet; use Send now")
		}
	}
	taken, err := invoicereceived.ClaimAnswer(db, companyID, receivedID, action != answerActionAuto, answerLease)
	if err != nil || !taken {
		return "", err
	}
	if action != answerActionAuto {
		text := "Send now"
		if action == answerActionCheck {
			text = "Check now"
		}
		if err := invoicereceived.InsertEvent(db, receivedID, invoicereceived.EventAnswerRetry, &text, userID); err != nil {
			return "", err
		}
	}
	s := &answerSender{db: db, doc: doc, manual: action != answerActionAuto, now: answerNow()}
	switch {
	case action == answerActionSend || (action == answerActionAuto && status == invoicereceived.AnswerNotSent):
		return s.send()
	case action == answerActionCheck || (action == answerActionAuto && (status == invoicereceived.AnswerSent || status == invoicereceived.AnswerProcessing)):
		return s.check()
	}
	return "", invoicereceived.SetAnswerNextAttempt(db, companyID, receivedID, nil, doc.AnswerLastError)
}

// answerSender is one step on one answer.
type answerSender struct {
	db     *sql.DB
	doc    *invoicereceived.ReceivedDocumentS
	manual bool
	now    time.Time
}

func (s *answerSender) statusKey() string {
	return s.doc.DocumentKey + "-" + *s.doc.AnswerConsecutive
}

func (s *answerSender) later(wait time.Duration, message string) (string, error) {
	next := s.now.Add(wait)
	return message, invoicereceived.SetAnswerNextAttempt(s.db, s.doc.CompanyID, s.doc.ReceivedID, &next, textPtr(message))
}

func (s *answerSender) configProblem(err error) (string, error) {
	return s.later(answerConfigWait, "Company configuration: "+setupProblem(err).Error())
}

// credentials loads the configuration; an answer made in another Hacienda
// environment is never sent with these credentials.
func (s *answerSender) credentials() (*blinvoicecompany.SendingSetup, string, error) {
	setup, err := answerSetupFn(s.doc.CompanyID)
	if err != nil {
		if answerConfigError(err) {
			message, saveErr := s.configProblem(err)
			return nil, message, saveErr
		}
		return nil, "", err
	}
	if s.doc.AnswerEnvironment != nil && !strings.EqualFold(strings.TrimSpace(*s.doc.AnswerEnvironment), setup.Environment) {
		detail := fmt.Sprintf("This answer was made in %s and the company now uses %s: it is never sent or checked there. Answer the document again.",
			strings.ToUpper(*s.doc.AnswerEnvironment), setup.Environment)
		_, err := s.final(invoicereceived.AnswerError, &detail, nil, nil, false, invoicereceived.EventAnswerError, detail)
		return nil, detail, err
	}
	if s.manual {
		blhaciendaapi.ForgetRefused(blhaciendaapi.Credentials{Environment: setup.Environment, Username: setup.Username, Password: setup.Password})
	}
	return setup, "", nil
}

func (s *answerSender) apiCredentials(setup *blinvoicecompany.SendingSetup) blhaciendaapi.Credentials {
	return blhaciendaapi.Credentials{Environment: setup.Environment, Username: setup.Username, Password: setup.Password}
}

// message returns what the MensajeReceptor says (from the saved answer).
func (s *answerSender) message() (answerMessage, error) {
	d := s.doc
	m := answerMessage{Key: d.DocumentKey, Consecutive: *d.AnswerConsecutive, MessageType: *d.AnswerMessageType}
	if d.IssuerID != nil {
		m.IssuerID = digits(*d.IssuerID)
		if m.IssuerID == "" {
			m.IssuerID = strings.TrimSpace(*d.IssuerID)
		}
	}
	if d.ReceiverID != nil {
		m.ReceiverID = digits(*d.ReceiverID)
	}
	if d.AnswerIssuedAt != nil {
		m.IssuedAt = *d.AnswerIssuedAt
	} else {
		m.IssuedAt = s.now
	}
	if d.AnswerReason != nil {
		m.Detail = *d.AnswerReason
	}
	if d.TotalTax != nil && *d.TotalTax > 0 {
		tax := toUnits(*d.TotalTax)
		m.TaxUnits = &tax
	}
	if d.AnswerActivityCode != nil {
		m.Activity = *d.AnswerActivityCode
	}
	if d.Total == nil {
		return m, invalid("the XML of the document has no total")
	}
	m.TotalUnits = toUnits(*d.Total)
	if m.MessageType != "07" {
		if d.AnswerTaxCredit != nil {
			m.Condition = *d.AnswerTaxCredit
		}
		if d.CreditTax != nil {
			m.CreditUnits = toUnits(*d.CreditTax)
		}
		if d.Expense != nil {
			m.ExpenseUnits = toUnits(*d.Expense)
		} else {
			m.ExpenseUnits = m.TotalUnits - m.CreditUnits
		}
	}
	return m, nil
}

// signedXML returns the signed MensajeReceptor (signed once, then kept).
func (s *answerSender) signedXML(setup *blinvoicecompany.SendingSetup) ([]byte, error) {
	kept, err := invoicereceived.SelectFileContentByKind(s.db, s.doc.ReceivedID, invoicereceived.FileAnswerXML)
	if err != nil {
		return nil, err
	}
	if len(kept) > 0 {
		return kept, nil
	}
	m, err := s.message()
	if err != nil {
		return nil, err
	}
	unsigned, err := buildAnswerXML(m)
	if err != nil {
		return nil, err
	}
	key, err := blhaciendasign.OpenKey(setup.P12, setup.PIN, s.now)
	if err != nil {
		return nil, err
	}
	signed, err := blhaciendasign.Sign(unsigned, key, s.now)
	if err != nil {
		return nil, err
	}
	if err := invoicereceived.SaveAnswerFile(s.db, s.doc.ReceivedID, invoicereceived.FileAnswerXML, answerFileName(s.doc.DocumentKey), signed); err != nil {
		return nil, err
	}
	return signed, nil
}

// send signs and sends a NOT_SENT (or ERROR) answer.
func (s *answerSender) send() (string, error) {
	d := s.doc
	setup, message, err := s.credentials()
	if setup == nil {
		return message, err
	}
	creds := s.apiCredentials(setup)
	signed, err := s.signedXML(setup)
	if err != nil {
		if answerConfigError(err) {
			return s.configProblem(err)
		}
		if strings.HasPrefix(err.Error(), "invalid") {
			detail := "The answer can not be built: " + strings.TrimPrefix(err.Error(), "invalid: ")
			return s.final(invoicereceived.AnswerError, &detail, nil, nil, false, invoicereceived.EventAnswerError, detail)
		}
		return s.later(time.Hour, "Could not sign the answer: "+err.Error())
	}
	// A try before may have reached Hacienda without its answer.
	if d.AnswerSendAttempts > 0 || d.AnswerSentAt != nil {
		answer, err := answerStatusFn(creds, s.statusKey())
		switch {
		case err == nil && answer.Found:
			return s.apply(answer)
		case err != nil && answerConfigError(err):
			return s.configProblem(err)
		}
	}
	issuedAt := s.now
	if d.AnswerIssuedAt != nil {
		issuedAt = *d.AnswerIssuedAt
	}
	submission := blhaciendaapi.Submission{
		Key:                 d.DocumentKey,
		Date:                issuedAt.In(costaRica).Format("2006-01-02T15:04:05-07:00"),
		Issuer:              blhaciendaapi.Identification{Type: strings.TrimSpace(*d.IssuerIDType), Number: digitsOr(*d.IssuerID)},
		Receiver:            &blhaciendaapi.Identification{Type: strings.TrimSpace(*d.ReceiverIDType), Number: digits(*d.ReceiverID)},
		SignedXML:           signed,
		ReceiverConsecutive: *d.AnswerConsecutive,
	}
	result, err := answerSubmitFn(creds, submission)
	if err != nil {
		if answerConfigError(err) {
			return s.configProblem(err)
		}
		message := answerAPIReason(err) + "; invsys tries again by itself."
		next := s.now.Add(answerRetryWait(d.AnswerSendAttempts + 1))
		return message, invoicereceived.UpdateAnswerStatus(s.db, d.CompanyID, d.ReceivedID, invoicereceived.AnswerUpdate{
			Status: d.AnswerHaciendaStatus, AddAttempt: true, Next: &next, LastError: &message,
		})
	}
	if result.Refused {
		detail := "Hacienda refused the answer: " + result.Cause
		return s.final(invoicereceived.AnswerError, &detail, nil, nil, true, invoicereceived.EventAnswerError, detail)
	}
	next := s.now.Add(answerCheckWait(0))
	eventText := "Respuesta enviada a Hacienda (" + setup.Environment + ")"
	if result.AlreadyReceived {
		eventText += "; Hacienda ya la tenía"
	}
	err = dbmanager.WithTx(func(tx *sql.Tx) error {
		if err := invoicereceived.UpdateAnswerStatus(tx, d.CompanyID, d.ReceivedID, invoicereceived.AnswerUpdate{
			Status: invoicereceived.AnswerSent, SentAt: whenPtr(s.now), AddAttempt: true, Next: &next,
		}); err != nil {
			return err
		}
		return invoicereceived.InsertEvent(tx, d.ReceivedID, invoicereceived.EventAnswerSent, &eventText, "")
	})
	if err != nil {
		return "", err
	}
	return "Answer sent to Hacienda; waiting for its answer.", nil
}

// digitsOr returns the digits of an identification, or the text when it has
// none (a foreign identification).
func digitsOr(value string) string {
	if d := digits(value); d != "" {
		return d
	}
	return strings.TrimSpace(value)
}

// check asks Hacienda for the answer of a sent answer.
func (s *answerSender) check() (string, error) {
	setup, message, err := s.credentials()
	if setup == nil {
		return message, err
	}
	answer, err := answerStatusFn(s.apiCredentials(setup), s.statusKey())
	if err != nil {
		if answerConfigError(err) {
			return s.configProblem(err)
		}
		return s.later(answerCheckWait(s.sinceSent()), answerAPIReason(err)+"; invsys asks again by itself.")
	}
	return s.apply(answer)
}

func (s *answerSender) sinceSent() time.Duration {
	if s.doc.AnswerSentAt == nil {
		return 0
	}
	return s.now.Sub(*s.doc.AnswerSentAt)
}

// apply saves what Hacienda answered.
func (s *answerSender) apply(answer *blhaciendaapi.StatusAnswer) (string, error) {
	d := s.doc
	var sentAt *time.Time
	if d.AnswerSentAt == nil {
		sentAt = whenPtr(s.now)
	}
	if !answer.Found {
		since := s.sinceSent()
		if since >= answerNotFoundResend {
			message := "Hacienda does not have the answer; invsys sends it again."
			next := s.now.Add(answerNotFoundRetry)
			return message, invoicereceived.UpdateAnswerStatus(s.db, d.CompanyID, d.ReceivedID, invoicereceived.AnswerUpdate{
				Status: invoicereceived.AnswerNotSent, Next: &next, LastError: &message,
			})
		}
		return s.later(answerCheckWait(since), "Hacienda has not registered the answer yet.")
	}
	var detail *string
	if len(answer.AnswerXML) > 0 {
		if parsed, err := ReadHaciendaAnswer(answer.AnswerXML); err == nil {
			detail = textPtr(parsed.Detail)
		}
	}
	switch answer.State {
	case "aceptado":
		return s.final(invoicereceived.AnswerAccepted, detail, sentAt, answer.AnswerXML, false, invoicereceived.EventAnswerAccepted, "Respuesta aceptada por Hacienda")
	case "rechazado":
		text := "Respuesta rechazada por Hacienda"
		if detail != nil {
			text += ": " + *detail
		}
		return s.final(invoicereceived.AnswerRejected, detail, sentAt, answer.AnswerXML, false, invoicereceived.EventAnswerRejected, text)
	case "error":
		if detail == nil {
			detail = textPtr("Hacienda could not process the answer (ind-estado: error).")
		}
		return s.final(invoicereceived.AnswerError, detail, sentAt, answer.AnswerXML, false, invoicereceived.EventAnswerError, "Error en Hacienda: "+*detail)
	}
	since := s.sinceSent()
	var next *time.Time
	message := "Hacienda is processing the answer."
	if since < answerStopChecking {
		next = whenPtr(s.now.Add(answerCheckWait(since)))
	} else {
		message = "Hacienda has not answered in 48 hours; press Check now later."
	}
	return message, invoicereceived.UpdateAnswerStatus(s.db, d.CompanyID, d.ReceivedID, invoicereceived.AnswerUpdate{
		Status: invoicereceived.AnswerProcessing, SentAt: sentAt, Next: next, LastError: textPtr(message),
	})
}

// final saves ACCEPTED / REJECTED / ERROR (with the answer XML of Hacienda
// when it came).
func (s *answerSender) final(status string, detail *string, sentAt *time.Time, answerXML []byte, addAttempt bool, event, eventText string) (string, error) {
	d := s.doc
	err := dbmanager.WithTx(func(tx *sql.Tx) error {
		if err := invoicereceived.UpdateAnswerStatus(tx, d.CompanyID, d.ReceivedID, invoicereceived.AnswerUpdate{
			Status: status, Detail: detail, SentAt: sentAt, AddAttempt: addAttempt,
		}); err != nil {
			return err
		}
		if len(answerXML) > 0 {
			if err := invoicereceived.SaveAnswerFile(tx, d.ReceivedID, invoicereceived.FileAnswerHaciendaXML, answerHaciendaFileName(d.DocumentKey), answerXML); err != nil {
				return err
			}
		}
		text := eventText
		if len([]rune(text)) > 480 {
			text = string([]rune(text)[:480]) + "…"
		}
		return invoicereceived.InsertEvent(tx, d.ReceivedID, event, &text, "")
	})
	if err != nil {
		return "", err
	}
	return eventText, nil
}

// safeAnswerStep runs one step; a panic is logged and the sender goes on.
func safeAnswerStep(companyID string, receivedID int64) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("[answers] panic: receivedId=%d: %v", receivedID, r)
		}
	}()
	if _, err := answerAdvance(companyID, receivedID, answerActionAuto, ""); err != nil {
		log.Printf("[answers] receivedId=%d: %v", receivedID, err)
	}
}

// RunDueAnswers does the due steps of up to answerBatch answers.
func RunDueAnswers() {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("[answers] panic in the sender: %v", r)
		}
	}()
	due, err := invoicereceived.SelectDueAnswers(answerBatch)
	if err != nil {
		log.Printf("[answers] %v", err)
		return
	}
	for _, d := range due {
		safeAnswerStep(d.CompanyID, d.ReceivedID)
	}
}

var answerSenderOnce sync.Once

// StartAnswerSender starts the background sender of the answers (main.go,
// when this process does the background work).
func StartAnswerSender() {
	answerSenderOnce.Do(func() {
		go func() {
			time.Sleep(15 * time.Second) // let invsys start first
			ticker := time.NewTicker(answerTick)
			defer ticker.Stop()
			for {
				RunDueAnswers()
				select {
				case <-answerWake:
				case <-ticker.C:
				}
			}
		}()
	})
}

// AnswerSenderSummary is one log line for the startup.
func AnswerSenderSummary() string {
	now, later, err := invoicereceived.CountAnswersInQueue()
	if err != nil {
		return "answers to Hacienda: queue not readable (" + err.Error() + ")"
	}
	return fmt.Sprintf("answers to Hacienda: %d due now, %d later (checked every %s)", now, later, answerTick)
}
