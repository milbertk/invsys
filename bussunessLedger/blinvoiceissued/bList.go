package blinvoiceissued

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/milbertk/invsys/dataBasesLedger/invoiceissued"
)

// The "Issued documents" window (invsys #22): every document the company
// issued, with filters and pages of 25 or 50 (at most 50).

// QueryOption: the option of the window.
const QueryOption = "INV_ISSUED_DOCUMENTS_ACCESS"

// ViewOptions: who can open the detail and the files of a document (the
// window, or any screen that issues documents).
var ViewOptions = append(append([]string{}, IssueOptions...), QueryOption)

// Page sizes of the window.
var pageSizes = map[int]bool{25: true, 50: true}

const defaultPageSize = 50

// ListQuery is the query of GET .../issued-documents.
type ListQuery struct {
	Kinds      string // kind: INVOICE,TICKET,EXPORT,PURCHASE,CREDIT_NOTE,DEBIT_NOTE,ANNULMENT,REPLACEMENT (comma list)
	Category   string // category: SALE | EXPORT | PURCHASE
	CustomerID string // customerId: customer chosen in the autocomplete
	ReceiverID string // receiver: identification chosen in the autocomplete
	Search     string // q: customer name or identification
	Number     string // number: internal number, consecutive or key
	Hacienda   string // hacienda: NOT_SENT | SENT | PROCESSING | ACCEPTED | REJECTED | ERROR | NA
	Origin     string // origin: FORM | POS | VOICE | IMPORT | EXTERNAL or one other system, e.g. SERVICE_HUB (#43)
	Brand      string // brand: a brand id, or COMPANY = without brand (#44)
	DateFrom   string // dateFrom: YYYY-MM-DD (Costa Rica, included)
	DateTo     string // dateTo: YYYY-MM-DD (included)
	Page       int    // page: 1..
	PageSize   int    // pageSize: 25 | 50
}

// ListItemView is one row of the window.
type ListItemView struct {
	CandidateView
	SentAt          *time.Time `json:"sentAt"`
	AnsweredAt      *time.Time `json:"answeredAt"`
	ReferenceCode   *string    `json:"referenceCode"`
	ReferenceReason *string    `json:"referenceReason"`
	HaciendaDetail  *string    `json:"haciendaDetail"`
	LastError       *string    `json:"lastError"`   // why the last sending try failed (#24)
	EmailSentAt     *time.Time `json:"emailSentAt"` // e-mailed to the customer (#24)
	// #43: the origin: where it was made and the system that sent it.
	Channel      string  `json:"channel"`
	SourceSystem string  `json:"sourceSystem"`
	ExternalID   *string `json:"externalId"`
	// #44: the brand of the company it was issued with (nil = the company).
	BrandID   *int64 `json:"brandId"`
	BrandName string `json:"brandName"`
}

// ListPage is the answer of GET .../issued-documents.
type ListPage struct {
	Items    []ListItemView `json:"items"`
	Total    int            `json:"total"`
	Page     int            `json:"page"`
	PageSize int            `json:"pageSize"`
	Pages    int            `json:"pages"`
	// Systems: the other systems that sent documents to the company, for the
	// Origin filter (#43).
	Systems []string `json:"systems"`
}

var haciendaStatuses = map[string]bool{
	invoiceissued.HaciendaNotSent: true, invoiceissued.HaciendaSent: true, invoiceissued.HaciendaProcessing: true,
	invoiceissued.HaciendaAccepted: true, invoiceissued.HaciendaRejected: true, invoiceissued.HaciendaError: true,
	invoiceissued.HaciendaNA: true,
}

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

// buildFilter checks the query and returns the filter (pure, tested).
func buildFilter(q ListQuery) (invoiceissued.IssuedFilter, int, int, error) {
	f := invoiceissued.IssuedFilter{
		Category:   strings.ToUpper(strings.TrimSpace(q.Category)),
		ReceiverID: strings.TrimSpace(q.ReceiverID),
		Search:     strings.TrimSpace(q.Search),
		Hacienda:   strings.ToUpper(strings.TrimSpace(q.Hacienda)),
		Number: strings.Map(func(r rune) rune {
			if r == ' ' || r == '-' {
				return -1
			}
			return r
		}, strings.TrimSpace(q.Number)),
	}
	for _, kind := range strings.Split(q.Kinds, ",") {
		kind = strings.ToUpper(strings.TrimSpace(kind))
		if kind == "" {
			continue
		}
		if !invoiceissued.KnownKind(kind) {
			return f, 0, 0, invalid("unknown kind %q", kind)
		}
		f.Kinds = append(f.Kinds, kind)
	}
	switch f.Category {
	case "", CategorySale, CategoryExport, CategoryPurchase:
	default:
		return f, 0, 0, invalid("category must be SALE, EXPORT or PURCHASE")
	}
	if f.Hacienda != "" && !haciendaStatuses[f.Hacienda] {
		return f, 0, 0, invalid("unknown Hacienda status %q", f.Hacienda)
	}
	channel, source, err := ParseOrigin(q.Origin)
	if err != nil {
		return f, 0, 0, err
	}
	f.Channel, f.Source = channel, source
	if f.BrandID, f.NoBrand, err = ParseBrand(q.Brand); err != nil { // #44
		return f, 0, 0, err
	}
	if id := strings.TrimSpace(q.CustomerID); id != "" {
		value, err := strconv.ParseInt(id, 10, 64)
		if err != nil || value <= 0 {
			return f, 0, 0, invalid("customerId must be a positive number")
		}
		f.CustomerID = &value
	}
	if len([]rune(f.Search)) > 100 || len(f.ReceiverID) > 20 || len(f.Number) > 50 {
		return f, 0, 0, invalid("a filter is too long")
	}
	from, err := parseDay(q.DateFrom, "dateFrom")
	if err != nil {
		return f, 0, 0, err
	}
	to, err := parseDay(q.DateTo, "dateTo")
	if err != nil {
		return f, 0, 0, err
	}
	if from != nil && to != nil && to.Before(*from) {
		return f, 0, 0, invalid("dateTo must be on or after dateFrom")
	}
	f.From = from
	if to != nil {
		next := to.AddDate(0, 0, 1) // the whole last day
		f.To = &next
	}

	page, size := q.Page, q.PageSize
	if page < 1 {
		page = 1
	}
	if !pageSizes[size] {
		size = defaultPageSize
	}
	f.Limit, f.Offset = size, (page-1)*size
	return f, page, size, nil
}

// BListIssuedDocuments returns one page of the documents of the company with
// the filters (newest first).
func BListIssuedDocuments(companyID string, q ListQuery) (*ListPage, error) {
	f, page, size, err := buildFilter(q)
	if err != nil {
		return nil, err
	}
	list, total, err := invoiceissued.SelectDocumentsPage(strings.TrimSpace(companyID), f)
	if err != nil {
		return nil, err
	}
	result := &ListPage{Items: make([]ListItemView, 0, len(list)), Total: total, Page: page, PageSize: size}
	result.Pages = (total + size - 1) / size
	for _, d := range list {
		result.Items = append(result.Items, ListItemView{
			CandidateView: CandidateView{
				LinkView: linkOf(d), InternalNumber: d.InternalNumber, Category: d.Category, CustomerID: d.CustomerID,
				ReceiverName: d.ReceiverName, ReceiverID: d.ReceiverID, CancelledByID: d.CancelledByID, ReplacedByID: d.ReplacedByID,
			},
			SentAt: d.SentAt, AnsweredAt: d.AnsweredAt, ReferenceCode: d.ReferenceCode, ReferenceReason: d.ReferenceReason,
			HaciendaDetail: d.HaciendaDetail, LastError: d.LastError, EmailSentAt: d.EmailSentAt,
			Channel: d.Channel, SourceSystem: d.SourceSystem, ExternalID: d.ExternalID,
			BrandID: d.BrandID, BrandName: brandNameOf(d.Parties),
		})
	}
	systems, err := invoiceissued.SelectSystems(companyID) // #43
	if err != nil {
		return nil, err
	}
	result.Systems = systems
	return result, nil
}

// ParseBrand reads the Brand filter (pure, tested; also used by Reports): a
// brand id, or COMPANY = the documents of the company itself (#44).
func ParseBrand(brand string) (*int64, bool, error) {
	brand = strings.ToUpper(strings.TrimSpace(brand))
	switch brand {
	case "":
		return nil, false, nil
	case "COMPANY":
		return nil, true, nil
	}
	value, err := strconv.ParseInt(brand, 10, 64)
	if err != nil || value <= 0 {
		return nil, false, invalid("brand: a brand id or COMPANY")
	}
	return &value, false, nil
}

// brandNameOf returns the brand name saved with a document ("" = the
// company itself, #44).
func brandNameOf(parties json.RawMessage) string {
	var view partiesView
	if err := json.Unmarshal(parties, &view); err != nil || view.Brand == nil {
		return ""
	}
	return view.Brand.Name
}

// ParseOrigin reads the Origin filter (pure, tested; also used by Reports):
// a channel (FORM, POS, VOICE, IMPORT, EXTERNAL = any other system) or the
// code of one other system (e.g. SERVICE_HUB).
func ParseOrigin(origin string) (channel, source string, err error) {
	origin = strings.ToUpper(strings.TrimSpace(origin))
	switch {
	case origin == "":
		return "", "", nil
	case invoiceissued.KnownChannel(origin):
		return origin, "", nil
	case origin == invoiceissued.SourceInvsys || !sourcePattern.MatchString(origin):
		return "", "", invalid("origin: FORM, POS, VOICE, IMPORT, EXTERNAL or the code of another system")
	}
	return invoiceissued.ChannelExternal, origin, nil
}

// BSearchReceivers returns up to 10 customers of the issued documents whose
// name or identification contains the text.
func BSearchReceivers(companyID, text string) ([]invoiceissued.ReceiverS, error) {
	if len([]rune(strings.TrimSpace(text))) > 100 {
		return nil, invalid("the search can have up to 100 characters")
	}
	return invoiceissued.SelectReceivers(strings.TrimSpace(companyID), text, 10)
}
