package blinvoicereceived

import (
	"database/sql"
	"log"
	"strings"
	"time"

	"github.com/milbertk/invsys/bussunessLedger/blinvoicecompany"
	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
	"github.com/milbertk/invsys/dataBasesLedger/invoicereceived"
)

// Received documents of a company: list, files and the answer of the company
// (invsys #15, 2026-11-30). The answer is saved here; invsys #39 sends it to
// Hacienda (signed MensajeReceptor, bAnswerSend.go) with its VAT credit
// (bAnswerCredit.go).

// ReceivedDocumentView is one row of the Receiver messages screen.
type ReceivedDocumentView struct {
	invoicereceived.ReceivedDocumentS
	Files     []invoicereceived.ReceivedFileS `json:"files"`
	CanAnswer bool                            `json:"canAnswer"`
	// invsys #39: the buttons of the answer sent to Hacienda.
	CanSend           bool                     `json:"canSend"`  // Send to Hacienda / Send now
	CanCheck          bool                     `json:"canCheck"` // Check now
	SendBlockedReason string                   `json:"sendBlockedReason,omitempty"`
	Events            []invoicereceived.EventS `json:"events,omitempty"` // only in the detail
}

// newView builds the view of a document with its files.
func newView(d invoicereceived.ReceivedDocumentS, files []invoicereceived.ReceivedFileS) ReceivedDocumentView {
	if files == nil {
		files = []invoicereceived.ReceivedFileS{}
	}
	return ReceivedDocumentView{ReceivedDocumentS: d, Files: files, CanAnswer: canAnswer(&d),
		CanSend: canSendAnswer(&d), CanCheck: canCheckAnswer(&d), SendBlockedReason: sendBlockedReason(&d)}
}

// AnswerInput is the body of POST .../received-documents/{receivedId}/answer.
type AnswerInput struct {
	MessageType        string `json:"messageType"` // 05 accepted | 06 partially accepted | 07 rejected
	Reason             string `json:"reason"`
	TaxCreditCondition string `json:"taxCreditCondition"` // 01..05 (accepted / partially accepted)
	// Partially accepted (06) only, invsys #20: the chosen items with a
	// quantity or a percent. The amounts are calculated by the server.
	Lines []LineChoice `json:"lines"`
	// invsys #39: the percent of the VAT taken as credit (conditions 02 and
	// 05; for 05 the proportionality of the company is used when empty) and
	// "send": save and send to Hacienda at once (the answer becomes final).
	CreditPercent *float64 `json:"creditPercent"`
	Send          bool     `json:"send"`
}

// companyCreditPercentFn returns the proportionality percent saved by the
// company in Company configuration -> Fiscal credits (invsys #40), or nil.
var companyCreditPercentFn = blinvoicecompany.CompanyProportionality

var statusByMessage = map[string]string{
	"05": invoicereceived.StatusAccepted,
	"06": invoicereceived.StatusPartial,
	"07": invoicereceived.StatusRejected,
}

var taxCreditConditions = map[string]bool{"01": true, "02": true, "03": true, "04": true, "05": true}

// answerableTypes: invoices and notes have a receiver that answers them.
var answerableTypes = map[string]bool{"01": true, "02": true, "03": true}

// canAnswer: a document not answered yet, or whose answer Hacienda rejected
// (or ended in ERROR, invsys #39): the company answers it again.
func canAnswer(d *invoicereceived.ReceivedDocumentS) bool {
	if !d.HasDocumentXML || d.DocumentType == nil || !answerableTypes[*d.DocumentType] {
		return false
	}
	return !d.AnswerSent || d.AnswerHaciendaStatus == invoicereceived.AnswerRejected || d.AnswerHaciendaStatus == invoicereceived.AnswerError
}

// Page sizes of the list (invsys #17): 50 by default, 100 at most.
const DefaultPageSize = 50

var pageSizes = map[int]bool{25: true, 50: true, 100: true}

// ListQuery is the filter of GET .../received-documents (query parameters).
type ListQuery struct {
	Status   string // status: PENDING | ACCEPTED | PARTIAL | REJECTED (answer of the company)
	Hacienda string // hacienda: NONE | ACCEPTED | REJECTED
	Search   string // q: issuer name / ID / e-mail, sender, subject
	IssuerID string // issuer: exact issuer identification (autocomplete)
	Number   string // number: consecutive or key (digits)
	DateFrom string // dateFrom: YYYY-MM-DD (Costa Rica date, included)
	DateTo   string // dateTo: YYYY-MM-DD (included)
	Page     int    // page: 1..
	PageSize int    // pageSize: 25 | 50 | 100
}

// DocumentsPage is the answer of GET .../received-documents.
type DocumentsPage struct {
	Items    []ReceivedDocumentView `json:"items"`
	Total    int                    `json:"total"`
	Page     int                    `json:"page"`
	PageSize int                    `json:"pageSize"`
	Pages    int                    `json:"pages"`
}

var costaRica = time.FixedZone("CST", -6*3600)

// parseDay reads a YYYY-MM-DD date at 00:00 Costa Rica time.
func parseDay(value, name string) (*time.Time, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, nil
	}
	day, err := time.ParseInLocation("2006-01-02", value, costaRica)
	if err != nil || day.Year() < 2000 || day.Year() > 2100 {
		return nil, invalid("%s must be a date YYYY-MM-DD", name)
	}
	return &day, nil
}

// BListReceivedDocuments returns one page of the received documents of the
// company with the filters (newest first).
func BListReceivedDocuments(companyID string, q ListQuery) (*DocumentsPage, error) {
	filter := invoicereceived.DocumentFilter{
		Status:   strings.ToUpper(strings.TrimSpace(q.Status)),
		Hacienda: strings.ToUpper(strings.TrimSpace(q.Hacienda)),
		Search:   strings.TrimSpace(q.Search),
		IssuerID: digits(q.IssuerID),
		Number:   digits(q.Number),
	}
	switch filter.Status {
	case "", invoicereceived.StatusPending, invoicereceived.StatusAccepted, invoicereceived.StatusPartial, invoicereceived.StatusRejected:
	default:
		return nil, invalid("status must be PENDING, ACCEPTED, PARTIAL or REJECTED")
	}
	switch filter.Hacienda {
	case "", invoicereceived.HaciendaNone, invoicereceived.HaciendaAccepted, invoicereceived.HaciendaRejected:
	default:
		return nil, invalid("hacienda must be NONE, ACCEPTED or REJECTED")
	}
	if len([]rune(filter.Search)) > 100 {
		return nil, invalid("the search can have up to 100 characters")
	}
	if len(filter.IssuerID) > 20 || len(filter.Number) > 50 {
		return nil, invalid("the issuer or the number is too long")
	}
	from, err := parseDay(q.DateFrom, "dateFrom")
	if err != nil {
		return nil, err
	}
	to, err := parseDay(q.DateTo, "dateTo")
	if err != nil {
		return nil, err
	}
	if from != nil && to != nil && to.Before(*from) {
		return nil, invalid("dateTo can not be before dateFrom")
	}
	if to != nil {
		next := to.AddDate(0, 0, 1) // the whole last day
		to = &next
	}
	filter.From, filter.To = from, to

	page := q.Page
	if page < 1 {
		page = 1
	}
	if page > 100000 {
		return nil, invalid("page is too big")
	}
	size := q.PageSize
	if !pageSizes[size] {
		size = DefaultPageSize
	}
	filter.Limit, filter.Offset = size, (page-1)*size

	docs, total, err := invoicereceived.SelectDocuments(companyID, filter)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, len(docs))
	for i := range docs {
		ids[i] = docs[i].ReceivedID
	}
	files, err := invoicereceived.SelectFilesOfCompany(companyID, ids)
	if err != nil {
		return nil, err
	}
	views := make([]ReceivedDocumentView, len(docs))
	for i := range docs {
		views[i] = newView(docs[i], files[docs[i].ReceivedID])
	}
	pages := (total + size - 1) / size
	return &DocumentsPage{Items: views, Total: total, Page: page, PageSize: size, Pages: pages}, nil
}

// BSearchIssuers returns up to 10 suppliers of the received documents whose
// name, identification or e-mail contains the text (autocomplete of the
// filter; empty text = the suppliers with more documents).
func BSearchIssuers(companyID, text string) ([]invoicereceived.IssuerS, error) {
	text = strings.TrimSpace(text)
	if len([]rune(text)) > 100 {
		return nil, invalid("the search can have up to 100 characters")
	}
	return invoicereceived.SelectIssuers(companyID, text, 10)
}

// BGetReceivedFile returns a file (with content) of a received document.
func BGetReceivedFile(companyID string, receivedID, fileID int64) (*invoicereceived.ReceivedFileS, error) {
	file, err := invoicereceived.SelectFile(companyID, receivedID, fileID)
	if err != nil {
		return nil, err
	}
	if file == nil {
		return nil, ErrNotFound
	}
	if !file.Available {
		return nil, ErrFileRemoved
	}
	return file, nil
}

// BSaveAnswer saves the answer of the company to a received document and,
// with input.Send, sends it to Hacienda (invsys #39: the answer becomes
// final; the background sender signs and sends it at once).
func BSaveAnswer(companyID, userID string, receivedID int64, input AnswerInput) (*ReceivedDocumentView, error) {
	messageType := strings.TrimSpace(input.MessageType)
	status, ok := statusByMessage[messageType]
	if !ok {
		return nil, invalid("messageType must be 05 (accepted), 06 (partially accepted) or 07 (rejected)")
	}
	reason := strings.TrimSpace(input.Reason)
	if len([]rune(reason)) > 160 {
		return nil, invalid("the reason can have up to 160 characters")
	}
	if messageType != "05" && len([]rune(reason)) < 5 {
		return nil, invalid("write the reason of a partial acceptance or a rejection (at least 5 characters)")
	}
	taxCredit := strings.TrimSpace(input.TaxCreditCondition)
	if messageType == "07" {
		taxCredit = ""
	} else if !taxCreditConditions[taxCredit] {
		return nil, invalid("taxCreditCondition must be 01 to 05")
	}

	current, err := invoicereceived.SelectDocument(companyID, receivedID)
	if err != nil {
		return nil, err
	}
	if current == nil {
		return nil, ErrNotFound
	}
	if !canAnswer(current) {
		return nil, invalid("this document can not be answered (only invoices and notes with their XML, not sent to Hacienda yet)")
	}
	// Accepted items (invsys #20): 06 the chosen ones, 05 all at 100 %, 07 none.
	var accepted []AcceptedLine
	var acceptedAmount, acceptedTax *string
	switch messageType {
	case "06":
		lines, err := documentLines(companyID, receivedID)
		if err != nil {
			return nil, err
		}
		if accepted, acceptedAmount, acceptedTax, err = acceptLines(current, lines, input.Lines); err != nil {
			return nil, err
		}
	case "05":
		if lines, err := documentLines(companyID, receivedID); err == nil {
			accepted = fullLines(lines)
		} else { // the acceptance does not depend on reading the items
			log.Printf("[BSaveAnswer] accepted without items: receivedId=%d reason=%v", receivedID, err)
		}
	}

	// VAT credit of the answer (invsys #39).
	var creditPercent, creditTax, expense *string
	if messageType != "07" {
		percent := input.CreditPercent
		if !conditionNeedsPercent(taxCredit) {
			percent = nil
		} else if percent == nil && taxCredit == "05" {
			if percent, err = companyCreditPercentFn(companyID); err != nil {
				return nil, err
			}
		}
		amountUnits, taxUnits, known := acceptedUnits(messageType, current, acceptedAmount, acceptedTax)
		if !known && conditionNeedsPercent(taxCredit) && percent == nil {
			_, err := creditOf(taxCredit, 0, 0, nil) // the same message
			return nil, err
		}
		if known {
			credit, err := creditOf(taxCredit, amountUnits, taxUnits, percent)
			if err != nil {
				return nil, err
			}
			if credit.PercentUnits != nil {
				text := percentText(*credit.PercentUnits)
				creditPercent = &text
			}
			c, e := unitsText(credit.CreditUnits), unitsText(credit.ExpenseUnits)
			creditTax, expense = &c, &e
		}
	}

	var plan *submitPlan
	if input.Send {
		if plan, err = prepareSubmit(companyID, current); err != nil {
			return nil, err
		}
	}

	var updated *invoicereceived.ReceivedDocumentS
	err = dbmanager.WithTx(func(tx *sql.Tx) error {
		var err error
		if current.AnswerSent { // a new answer after Hacienda rejected the first one
			if err := invoicereceived.DeleteAnswerFiles(tx, receivedID); err != nil {
				return err
			}
		}
		updated, err = invoicereceived.SaveAnswer(tx, companyID, receivedID, status, messageType, optional(reason), taxCredit, userID,
			acceptedAmount, acceptedTax, creditPercent, creditTax, expense)
		if err != nil || updated == nil {
			return err
		}
		if err := invoicereceived.ReplaceAnswerLines(tx, receivedID, toAnswerLines(receivedID, accepted)); err != nil {
			return err
		}
		text := answerEventText(messageType, taxCredit, creditTax)
		if err := invoicereceived.InsertEvent(tx, receivedID, invoicereceived.EventAnswerSaved, &text, userID); err != nil {
			return err
		}
		if plan != nil {
			updated, err = applySubmit(tx, companyID, userID, updated, plan)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	if updated == nil {
		return nil, ErrNotFound
	}
	if plan != nil {
		wakeAnswers()
	}
	return BGetReceivedDocument(companyID, receivedID)
}

// answerEventText is the line of the history of a saved answer.
func answerEventText(messageType, condition string, credit *string) string {
	names := map[string]string{"05": "Aceptado", "06": "Aceptado parcialmente", "07": "Rechazado"}
	text := "Respuesta guardada: " + names[messageType]
	if condition != "" {
		text += ", condición del IVA " + condition
	}
	if credit != nil {
		text += ", crédito " + money(parseUnits(*credit))
	}
	return text
}

// BGetReceivedDocument returns one received document with its files and the
// history of its answer (invsys #39).
func BGetReceivedDocument(companyID string, receivedID int64) (*ReceivedDocumentView, error) {
	doc, err := invoicereceived.SelectDocument(companyID, receivedID)
	if err != nil {
		return nil, err
	}
	if doc == nil {
		return nil, ErrNotFound
	}
	files, err := invoicereceived.SelectFilesOfCompany(companyID, []int64{receivedID})
	if err != nil {
		return nil, err
	}
	events, err := invoicereceived.SelectEvents(companyID, receivedID)
	if err != nil {
		return nil, err
	}
	view := newView(*doc, files[receivedID])
	view.Events = events
	return &view, nil
}

// AnswerResultView is the answer of the Send / Check buttons.
type AnswerResultView struct {
	Message  string                `json:"message"`
	Document *ReceivedDocumentView `json:"document"`
}

// BSendAnswer is "Send to Hacienda" for a saved answer, or "Send now" for an
// answer waiting or in ERROR.
func BSendAnswer(companyID, userID string, receivedID int64) (*AnswerResultView, error) {
	companyID = strings.TrimSpace(companyID)
	current, err := invoicereceived.SelectDocument(companyID, receivedID)
	if err != nil {
		return nil, err
	}
	if current == nil {
		return nil, ErrNotFound
	}
	var message string
	if !current.AnswerSent {
		if current.AnswerMessageType == nil {
			return nil, invalid("save the answer first")
		}
		plan, err := prepareSubmit(companyID, current)
		if err != nil {
			return nil, err
		}
		err = dbmanager.WithTx(func(tx *sql.Tx) error {
			doc, err := invoicereceived.SelectDocumentForUpdate(tx, companyID, receivedID)
			if err != nil {
				return err
			}
			if doc == nil || doc.AnswerSent {
				return invalid("this answer was already sent to Hacienda")
			}
			_, err = applySubmit(tx, companyID, userID, doc, plan)
			return err
		})
		if err != nil {
			return nil, err
		}
	}
	message, err = answerAdvance(companyID, receivedID, answerActionSend, userID)
	if err != nil {
		return nil, err
	}
	return answerResult(companyID, receivedID, message)
}

// BCheckAnswer is "Check now": asks Hacienda for the answer.
func BCheckAnswer(companyID, userID string, receivedID int64) (*AnswerResultView, error) {
	companyID = strings.TrimSpace(companyID)
	message, err := answerAdvance(companyID, receivedID, answerActionCheck, userID)
	if err != nil {
		return nil, err
	}
	return answerResult(companyID, receivedID, message)
}

func answerResult(companyID string, receivedID int64, message string) (*AnswerResultView, error) {
	view, err := BGetReceivedDocument(companyID, receivedID)
	if err != nil {
		return nil, err
	}
	if message == "" {
		message = "Nothing to do now."
	}
	return &AnswerResultView{Message: message, Document: view}, nil
}
