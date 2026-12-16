package blinvoiceissued

import (
	"strings"
	"time"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
	"github.com/milbertk/invsys/dataBasesLedger/invoiceissued"
)

// Reading issued documents (invsys #21): the full detail, the documents a
// new one can point to, and the files (XML stored, PDF made when asked).

// LinkView is a short view of a related document.
type LinkView struct {
	IssuedID       int64                 `json:"issuedId"`
	DocumentType   string                `json:"documentType"`
	DocumentName   string                `json:"documentName"`
	Electronic     bool                  `json:"electronic"`
	Purpose        string                `json:"purpose"`
	Consecutive    string                `json:"consecutive"`
	Key            *string               `json:"key"`
	IssuedAt       time.Time             `json:"issuedAt"`
	Currency       string                `json:"currency"`
	Total          invoiceissued.Decimal `json:"total"`
	HaciendaStatus string                `json:"haciendaStatus"`
}

func linkOf(d invoiceissued.IssuedDocumentS) *LinkView {
	return &LinkView{
		IssuedID: d.IssuedID, DocumentType: d.DocumentType, DocumentName: documentName(d.DocumentType, d.Electronic),
		Electronic: d.Electronic, Purpose: d.Purpose, Consecutive: d.Consecutive, Key: d.DocumentKey,
		IssuedAt: d.IssuedAt, Currency: d.Currency, Total: d.Total, HaciendaStatus: d.HaciendaStatus,
	}
}

// DocumentView is the full detail of a document.
type DocumentView struct {
	invoiceissued.IssuedDocumentS
	DocumentName      string                         `json:"documentName"`
	Lines             []invoiceissued.IssuedLineS    `json:"lines"`
	OtherCharges      []invoiceissued.IssuedChargeS  `json:"otherCharges"`
	Payments          []invoiceissued.IssuedPaymentS `json:"payments"` // #27
	Files             []invoiceissued.IssuedFileS    `json:"files"`
	Events            []invoiceissued.IssuedEventS   `json:"events"`
	ReferenceDocument *LinkView                      `json:"referenceDocument"`
	CancelledBy       *LinkView                      `json:"cancelledBy"`
	ReplacedBy        *LinkView                      `json:"replacedBy"`
	// Balance: total, credited, debited, what is left and the notes (#23).
	Balance *BalanceView `json:"balance"`
	// Sending: the buttons of the sending to Hacienda and the e-mail (#24).
	Sending *SendingActionsView `json:"sending"`
	// Warnings: only in the answer of a new document: what to check (the
	// document was saved anyway), e.g. a VAT rate different from the CABYS (#29).
	Warnings []string `json:"warnings,omitempty"`
}

// SendingActionsView says which sending buttons the screen shows (#24).
type SendingActionsView struct {
	CanSend   bool     `json:"canSend"`   // "Send now": not sent yet, or ERROR
	CanCheck  bool     `json:"canCheck"`  // "Check now": sent and waiting, or ERROR after sending
	CanEmail  bool     `json:"canEmail"`  // "Resend e-mail": accepted
	Automatic bool     `json:"automatic"` // invsys does the next step by itself (at nextAttemptAt)
	Waiting   bool     `json:"waiting"`   // still waiting for Hacienda (the screen refreshes)
	EmailTo   []string `json:"emailTo"`   // the e-mails of the customer saved with the document
}

// sendingActions (pure, tested).
func sendingActions(doc *invoiceissued.IssuedDocumentS) *SendingActionsView {
	if !doc.Electronic || doc.DocumentKey == nil {
		return nil
	}
	s := doc.HaciendaStatus
	return &SendingActionsView{
		CanSend: s == invoiceissued.HaciendaNotSent || s == invoiceissued.HaciendaError,
		CanCheck: s == invoiceissued.HaciendaSent || s == invoiceissued.HaciendaProcessing ||
			(s == invoiceissued.HaciendaError && doc.SentAt != nil),
		CanEmail:  s == invoiceissued.HaciendaAccepted,
		Automatic: doc.NextAttemptAt != nil,
		Waiting:   s == invoiceissued.HaciendaSent || s == invoiceissued.HaciendaProcessing,
		EmailTo:   documentEmails(doc),
	}
}

// BGetIssuedDocument returns the full detail of a document of the company.
func BGetIssuedDocument(companyID string, issuedID int64) (*DocumentView, error) {
	companyID = strings.TrimSpace(companyID)
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, err
	}
	doc, err := invoiceissued.SelectDocument(db, companyID, issuedID, false)
	if err != nil {
		return nil, err
	}
	if doc == nil {
		return nil, ErrNotFound
	}
	view := &DocumentView{IssuedDocumentS: *doc, DocumentName: documentName(doc.DocumentType, doc.Electronic)}
	if view.Lines, err = invoiceissued.SelectLines(db, issuedID); err != nil {
		return nil, err
	}
	if view.OtherCharges, err = invoiceissued.SelectCharges(db, issuedID); err != nil {
		return nil, err
	}
	if view.Payments, err = invoiceissued.SelectPayments(db, issuedID); err != nil { // #27
		return nil, err
	}
	if view.Files, err = invoiceissued.SelectFiles(db, issuedID); err != nil {
		return nil, err
	}
	if view.Events, err = invoiceissued.SelectEvents(db, issuedID); err != nil {
		return nil, err
	}

	ids := []int64{}
	for _, id := range []*int64{doc.ReferenceIssuedID, doc.CancelledByID, doc.ReplacedByID} {
		if id != nil {
			ids = append(ids, *id)
		}
	}
	related, err := invoiceissued.SelectDocumentsByIDs(companyID, ids)
	if err != nil {
		return nil, err
	}
	link := func(id *int64) *LinkView {
		if id == nil {
			return nil
		}
		if d, ok := related[*id]; ok {
			return linkOf(d)
		}
		return nil
	}
	view.ReferenceDocument = link(doc.ReferenceIssuedID)
	view.CancelledBy = link(doc.CancelledByID)
	view.ReplacedBy = link(doc.ReplacedByID)

	balance, err := loadBalance(db, companyID, doc)
	if err != nil {
		return nil, err
	}
	if view.Balance, err = balanceView(db, balance, false); err != nil {
		return nil, err
	}
	view.Sending = sendingActions(doc)
	return view, nil
}

// CandidateView is a document a new one can point to.
type CandidateView struct {
	*LinkView
	InternalNumber int64   `json:"internalNumber"`
	Category       string  `json:"category"`
	CustomerID     *int64  `json:"customerId"`
	ReceiverName   *string `json:"receiverName"`
	ReceiverID     *string `json:"receiverIdentification"`
	CancelledByID  *int64  `json:"cancelledById"`
	ReplacedByID   *int64  `json:"replacedById"`
}

// ReferenceQuery is the query of GET .../issued-documents/references.
type ReferenceQuery struct {
	Types  string // types: "01,04" ("" = every type)
	Search string // q: consecutive, key, customer name or ID, internal number
	// Advanced search (2026-12-12): each one is optional.
	Number   string // number: consecutive, key or internal number
	Customer string // customer: name or identification
	DateFrom string // dateFrom: YYYY-MM-DD (Costa Rica, included)
	DateTo   string // dateTo: YYYY-MM-DD (included)
}

// advanced tells if any filter of the advanced search was sent.
func (q ReferenceQuery) advanced() bool {
	return strings.TrimSpace(q.Number) != "" || strings.TrimSpace(q.Customer) != "" ||
		strings.TrimSpace(q.DateFrom) != "" || strings.TrimSpace(q.DateTo) != ""
}

// referenceFilter checks the query and returns the filter (pure, tested).
func referenceFilter(q ReferenceQuery) (invoiceissued.ReferenceFilter, error) {
	filter := invoiceissued.ReferenceFilter{
		Search:   q.Search,
		Limit:    20,
		Customer: strings.TrimSpace(q.Customer),
		Number: strings.Map(func(r rune) rune {
			if r == ' ' || r == '-' {
				return -1
			}
			return r
		}, strings.TrimSpace(q.Number)),
	}
	if q.advanced() {
		filter.Limit = 50
	}
	for _, t := range strings.Split(q.Types, ",") {
		t = NormalizeType(t)
		if t == "" {
			continue
		}
		if _, ok := typeRules[t]; !ok {
			return filter, invalid("unknown document type %q", t)
		}
		filter.Types = append(filter.Types, t)
	}
	if len([]rune(filter.Customer)) > 100 || len(filter.Number) > 50 {
		return filter, invalid("a filter is too long")
	}
	from, err := parseDay(q.DateFrom, "dateFrom")
	if err != nil {
		return filter, err
	}
	to, err := parseDay(q.DateTo, "dateTo")
	if err != nil {
		return filter, err
	}
	if from != nil && to != nil && to.Before(*from) {
		return filter, invalid("dateTo must be on or after dateFrom")
	}
	filter.From = from
	if to != nil {
		next := to.AddDate(0, 0, 1) // the whole last day
		filter.To = &next
	}
	return filter, nil
}

// BReferenceCandidates returns the documents of the company a new one can
// point to, newest first: up to 20 that match the text (consecutive, key,
// customer name or ID, internal number), or up to 50 with the advanced
// search (number, customer, range of dates).
func BReferenceCandidates(companyID string, q ReferenceQuery) ([]CandidateView, error) {
	filter, err := referenceFilter(q)
	if err != nil {
		return nil, err
	}
	list, err := invoiceissued.SelectReferenceCandidates(strings.TrimSpace(companyID), filter)
	if err != nil {
		return nil, err
	}
	result := make([]CandidateView, 0, len(list))
	for _, d := range list {
		result = append(result, CandidateView{
			LinkView: linkOf(d), InternalNumber: d.InternalNumber, Category: d.Category, CustomerID: d.CustomerID,
			ReceiverName: d.ReceiverName, ReceiverID: d.ReceiverID, CancelledByID: d.CancelledByID, ReplacedByID: d.ReplacedByID,
		})
	}
	return result, nil
}

// FileView is a file to download.
type FileView struct {
	FileName    string
	ContentType string
	Content     []byte
}

// BGetIssuedFile returns the XML (stored), the PDF (made now) or the answer of
// Hacienda (stored when it arrives, #24) of a document. kind: XML | PDF | HACIENDA.
// #24: the XML is the signed one once the document was signed.
func BGetIssuedFile(companyID string, issuedID int64, kind string) (*FileView, error) {
	companyID = strings.TrimSpace(companyID)
	switch strings.ToUpper(strings.TrimSpace(kind)) {
	case "XML":
		file, err := invoiceissued.SelectFileContent(companyID, issuedID, invoiceissued.FileSignedXML)
		if err != nil {
			return nil, err
		}
		if file == nil {
			file, err = invoiceissued.SelectFileContent(companyID, issuedID, invoiceissued.FileXML)
		}
		if err != nil {
			return nil, err
		}
		if file == nil {
			return nil, ErrNotFound
		}
		return &FileView{FileName: file.FileName, ContentType: "application/xml; charset=utf-8", Content: file.Content}, nil
	case "HACIENDA":
		file, err := invoiceissued.SelectFileContent(companyID, issuedID, invoiceissued.FileHaciendaXML)
		if err != nil {
			return nil, err
		}
		if file == nil {
			return nil, ErrNotFound
		}
		return &FileView{FileName: file.FileName, ContentType: "application/xml; charset=utf-8", Content: file.Content}, nil
	case "PDF":
		view, err := BGetIssuedDocument(companyID, issuedID)
		if err != nil {
			return nil, err
		}
		content, err := buildPDF(view, loadDocumentLogo(companyID, view.Parties)) // #44
		if err != nil {
			return nil, err
		}
		name := view.Consecutive
		if view.DocumentKey != nil {
			name = *view.DocumentKey
		}
		return &FileView{FileName: name + ".pdf", ContentType: "application/pdf", Content: content}, nil
	}
	return nil, invalid("the file must be XML, PDF or HACIENDA")
}
