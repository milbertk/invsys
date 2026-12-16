package blinvoicereport

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/milbertk/invsys/dataBasesLedger/invoiceissued"
	"github.com/milbertk/invsys/dataBasesLedger/invoicereport"
)

// Reports of invsys (invsys #34, 2026-12-07).
//
//   - Option INV_REPORTS_ACCESS (owners and managers always have it). Whoever
//     has it sees every document of the company (not only his own); the
//     report of user permissions is only for owners and managers (it uses
//     the Permissions endpoint).
//   - Filters: date range (Costa Rica time, default this month), who issued
//     the document, branch, cash register, document type, Hacienda status
//     and currency.
//   - Sign of a document: sales and their debit notes add, their credit
//     notes and annulments subtract; purchases subtract and their credit
//     notes add (the same rule as the cash shifts).
//   - Documents rejected by Hacienda are listed but never summed.
//   - View: BY_CURRENCY (default) shows the real amounts with separate totals
//     per currency (no conversion); LOCAL converts every document to the local
//     currency (colones for a Costa Rica company, dollars for a US company)
//     with its own exchange rate. The VAT report is always in the local
//     currency; the cash shifts are always by currency (cash is counted per
//     currency).

// ReportOption is the menu key of the Reports screen.
const ReportOption = "INV_REPORTS_ACCESS"

// Reports.
const (
	ReportInvoices     = "INVOICES"      // invoices, tickets and exports
	ReportCreditNotes  = "CREDIT_NOTES"  // credit notes that do not cancel a document
	ReportDebitNotes   = "DEBIT_NOTES"   // debit notes
	ReportAnnulments   = "ANNULMENTS"    // cancellations (notes with purpose ANNULMENT)
	ReportMovements    = "MOVEMENTS"     // every document, signed, with the net of each day
	ReportSummary      = "SUMMARY"       // grouped (chart + table)
	ReportProductsSold = "PRODUCTS_SOLD" // what was sold of each product
	ReportTopProducts  = "TOP_PRODUCTS"  // top N products by amount or quantity
	ReportCatalog      = "CATALOG"       // the products of the catalog
	ReportVat          = "VAT"           // VAT by rate (help for the D-104)
	ReportShifts       = "SHIFTS"        // cash shifts: expected, counted, difference, pickups
	ReportTopCustomers = "TOP_CUSTOMERS" // top N customers by amount
	// invsys #40: the VAT credit of the purchases (answers sent to Hacienda).
	ReportFiscalCredits = "FISCAL_CREDITS"
	// invsys #53: the invoices received from suppliers by the answer of the
	// company, and the balance sales - purchases.
	ReportReceived = "RECEIVED"
	ReportBalance  = "BALANCE"
)

// Reports lists the reports of this package (the permissions report is
// built by the screen from the Permissions endpoint).
var Reports = []string{
	ReportInvoices, ReportCreditNotes, ReportDebitNotes, ReportAnnulments, ReportMovements, ReportSummary,
	ReportProductsSold, ReportTopProducts, ReportCatalog, ReportVat, ReportShifts, ReportTopCustomers,
	ReportFiscalCredits, ReportReceived, ReportBalance,
}

// Views of the amounts.
const (
	ViewByCurrency = "BY_CURRENCY"
	ViewLocal      = "LOCAL"
)

// Groups of the summary.
const (
	GroupUser          = "USER"
	GroupRegister      = "REGISTER"
	GroupBranch        = "BRANCH"
	GroupDay           = "DAY"
	GroupMonth         = "MONTH"
	GroupDocumentType  = "DOCUMENT_TYPE"
	GroupPaymentMethod = "PAYMENT_METHOD"
	GroupOrigin        = "ORIGIN" // where it was made, or the other system (#43)
	GroupBrand         = "BRAND"  // the brand of the company (#44)
)

var groups = map[string]bool{
	GroupUser: true, GroupRegister: true, GroupBranch: true, GroupDay: true, GroupMonth: true,
	GroupDocumentType: true, GroupPaymentMethod: true, GroupOrigin: true, GroupBrand: true,
}

// systemPattern: the code of another system (same rule as the documents, #29).
var systemPattern = regexp.MustCompile(`^[A-Z][A-Z0-9_]{1,29}$`)

// Rankings of the top reports.
const (
	RankAmount   = "AMOUNT"
	RankQuantity = "QUANTITY"
)

// Limits.
const (
	MaxDocuments = 20000 // documents of one report
	MaxDays      = 366   // days of the range
	MaxCatalog   = 10000 // products of the catalog report
	DefaultTop   = 10
)

var tops = map[int]bool{10: true, 20: true, 50: true, 100: true}

var documentTypes = map[string]bool{"01": true, "02": true, "03": true, "04": true, "08": true, "09": true, "IN": true}

var haciendaStatuses = map[string]bool{
	"NOT_SENT": true, "SENT": true, "PROCESSING": true, "ACCEPTED": true, "REJECTED": true, "ERROR": true, "NA": true,
}

// ErrTooManyDocuments: the filter has more documents than a report can show.
var ErrTooManyDocuments = fmt.Errorf("invalid filter: there are more than %d documents; choose a shorter period or more filters", MaxDocuments)

// ErrUnknownReport: the report does not exist.
var ErrUnknownReport = errors.New("report not found")

func invalid(format string, args ...any) error {
	return fmt.Errorf("invalid "+format, args...)
}

// ReportInput is the query of GET .../invoicing/reports/{report}.
type ReportInput struct {
	DateFrom     string // dateFrom: YYYY-MM-DD (included; default the 1st of this month)
	DateTo       string // dateTo: YYYY-MM-DD (included; default today)
	UserID       string // userId: who issued the documents (cashier for the shifts)
	BranchCode   string // branch: 3 digits
	RegisterID   string // registerId
	DocumentType string // documentType: 01 02 03 04 08 09 IN
	Hacienda     string // hacienda: Hacienda status
	Currency     string // currency: CRC | USD
	Origin       string // origin: FORM | POS | VOICE | IMPORT | EXTERNAL or one other system (#43)
	Brand        string // brand: a brand id, or COMPANY = without brand (#44)
	View         string // view: BY_CURRENCY | LOCAL
	GroupBy      string // groupBy (summary)
	Top          string // top: 10 | 20 | 50 | 100 (top reports)
	RankBy       string // rankBy: AMOUNT | QUANTITY (top products)
	Status       string // status: ACTIVE | INACTIVE | ALL (catalog)
	// invsys #53: received = the answer of the company to the received
	// documents (RECEIVED, BALANCE); sales / purchases = the Hacienda status of
	// the sales and of the purchase invoices of the company (BALANCE).
	Received  string // ALL | PENDING | ACCEPTED_ANY | ACCEPTED | PARTIAL | REJECTED
	Sales     string // ALL | ACCEPTED | REJECTED | PENDING
	Purchases string // ALL | ACCEPTED | REJECTED | PENDING
}

// Filters of the received documents and of the balance (invsys #53).
const (
	FilterAll         = "ALL"
	FilterPending     = "PENDING"
	FilterAcceptedAny = "ACCEPTED_ANY" // accepted totally or partially
	FilterAccepted    = "ACCEPTED"
	FilterPartial     = "PARTIAL"
	FilterRejected    = "REJECTED"
)

// receivedStatuses: the status column values of a received filter (nil = all).
var receivedStatuses = map[string][]string{
	FilterAll: nil, FilterPending: {"PENDING"}, FilterAcceptedAny: {"ACCEPTED", "PARTIAL"},
	FilterAccepted: {"ACCEPTED"}, FilterPartial: {"PARTIAL"}, FilterRejected: {"REJECTED"},
}

// issuedStatuses: the Hacienda statuses of a sales / purchases filter (nil =
// all). An internal document (NA, company without electronic invoice) counts
// as accepted.
var issuedStatuses = map[string][]string{
	FilterAll: nil, FilterAccepted: {"ACCEPTED", "NA"}, FilterRejected: {"REJECTED"},
	FilterPending: {"NOT_SENT", "SENT", "PROCESSING", "ERROR"},
}

// options are the checked filters of a report.
type options struct {
	Filter   invoicereport.ReportFilter
	DateFrom string // as shown (YYYY-MM-DD)
	DateTo   string
	View     string
	GroupBy  string
	Top      int
	RankBy   string
	Status   string
	// invsys #53
	Received  string
	Sales     string
	Purchases string
}

var costaRica = time.FixedZone("CST", -6*3600)

// now is replaced in the tests.
var now = time.Now

// parseDay reads a YYYY-MM-DD date at 00:00 Costa Rica time.
func parseDay(value, name string) (time.Time, error) {
	day, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(value), costaRica)
	if err != nil || day.Year() < 2000 || day.Year() > 2100 {
		return time.Time{}, invalid("%s: it must be a date YYYY-MM-DD", name)
	}
	return day, nil
}

// checkInput validates the query of a report (pure, tested).
func checkInput(report string, in ReportInput) (options, error) {
	var o options
	today := now().In(costaRica)
	from := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, costaRica)
	to := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, costaRica)
	var err error
	if strings.TrimSpace(in.DateFrom) != "" {
		if from, err = parseDay(in.DateFrom, "dateFrom"); err != nil {
			return o, err
		}
	}
	if strings.TrimSpace(in.DateTo) != "" {
		if to, err = parseDay(in.DateTo, "dateTo"); err != nil {
			return o, err
		}
	}
	if to.Before(from) {
		return o, invalid("dates: the end date must be on or after the start date")
	}
	if days := int(to.Sub(from).Hours()/24) + 1; days > MaxDays {
		return o, invalid("dates: at most %d days in one report", MaxDays)
	}
	o.DateFrom, o.DateTo = from.Format("2006-01-02"), to.Format("2006-01-02")
	o.Filter.From, o.Filter.To = from, to.AddDate(0, 0, 1) // the whole last day

	o.Filter.UserID = strings.TrimSpace(in.UserID)
	if len(o.Filter.UserID) > 128 {
		return o, invalid("userId: it is too long")
	}
	if code := strings.TrimSpace(in.BranchCode); code != "" {
		if len(code) != 3 || strings.Trim(code, "0123456789") != "" {
			return o, invalid("branch: it must have 3 digits")
		}
		o.Filter.BranchCode = code
	}
	if text := strings.TrimSpace(in.RegisterID); text != "" {
		id, err := strconv.ParseInt(text, 10, 64)
		if err != nil || id <= 0 {
			return o, invalid("registerId: it must be a positive number")
		}
		o.Filter.RegisterID = id
	}
	if value := strings.ToUpper(strings.TrimSpace(in.DocumentType)); value != "" {
		if !documentTypes[value] {
			return o, invalid("documentType: unknown type %q", value)
		}
		o.Filter.DocumentType = value
	}
	if value := strings.ToUpper(strings.TrimSpace(in.Hacienda)); value != "" {
		if !haciendaStatuses[value] {
			return o, invalid("hacienda: unknown status %q", value)
		}
		o.Filter.Hacienda = value
	}
	if value := strings.ToUpper(strings.TrimSpace(in.Currency)); value != "" {
		if value != "CRC" && value != "USD" {
			return o, invalid("currency: CRC or USD")
		}
		o.Filter.Currency = value
	}
	if value := strings.ToUpper(strings.TrimSpace(in.Origin)); value != "" { // #43
		switch {
		case invoiceissued.KnownChannel(value):
			o.Filter.Channel = value
		case value != invoiceissued.SourceInvsys && systemPattern.MatchString(value):
			o.Filter.Channel, o.Filter.Source = invoiceissued.ChannelExternal, value
		default:
			return o, invalid("origin: FORM, POS, VOICE, IMPORT, EXTERNAL or the code of another system")
		}
	}
	if value := strings.ToUpper(strings.TrimSpace(in.Brand)); value != "" { // #44
		if value == "COMPANY" {
			o.Filter.NoBrand = true
		} else if id, err := strconv.ParseInt(value, 10, 64); err == nil && id > 0 {
			o.Filter.BrandID = &id
		} else {
			return o, invalid("brand: a brand id or COMPANY")
		}
	}
	switch o.View = strings.ToUpper(strings.TrimSpace(in.View)); o.View {
	case "":
		o.View = ViewByCurrency
	case ViewByCurrency, ViewLocal:
	default:
		return o, invalid("view: BY_CURRENCY or LOCAL")
	}

	switch report {
	case ReportInvoices:
		o.Filter.Kinds = []string{"SALES"}
	case ReportCreditNotes:
		o.Filter.Kinds = []string{"CREDIT_NOTE"}
	case ReportDebitNotes:
		o.Filter.Kinds = []string{"DEBIT_NOTE"}
	case ReportAnnulments:
		o.Filter.Kinds = []string{"ANNULMENT"}
	case ReportMovements, ReportShifts, ReportCatalog, ReportFiscalCredits:
	case ReportReceived, ReportBalance: // invsys #53
		received := FilterAll
		if report == ReportBalance {
			received = FilterAcceptedAny
		}
		if o.Received, err = filterValue("received", in.Received, received, receivedStatuses); err != nil {
			return o, err
		}
		if report == ReportBalance {
			if o.Sales, err = filterValue("sales", in.Sales, FilterAccepted, issuedStatuses); err != nil {
				return o, err
			}
			if o.Purchases, err = filterValue("purchases", in.Purchases, FilterAccepted, issuedStatuses); err != nil {
				return o, err
			}
		}
	case ReportSummary:
		o.GroupBy = strings.ToUpper(strings.TrimSpace(in.GroupBy))
		if o.GroupBy == "" {
			o.GroupBy = GroupDay
		}
		if !groups[o.GroupBy] {
			return o, invalid("groupBy: unknown group %q", o.GroupBy)
		}
	case ReportProductsSold, ReportTopProducts, ReportVat, ReportTopCustomers:
		// Sales side: what the company sold (the purchases side is FISCAL_CREDITS, invsys #40).
		o.Filter.Categories = []string{"SALE", "EXPORT"}
	default:
		return o, ErrUnknownReport
	}
	if report == ReportTopProducts || report == ReportTopCustomers {
		o.Top = DefaultTop
		if text := strings.TrimSpace(in.Top); text != "" {
			value, err := strconv.Atoi(text)
			if err != nil || !tops[value] {
				return o, invalid("top: 10, 20, 50 or 100")
			}
			o.Top = value
		}
	}
	if report == ReportTopProducts || report == ReportProductsSold {
		switch o.RankBy = strings.ToUpper(strings.TrimSpace(in.RankBy)); o.RankBy {
		case "":
			o.RankBy = RankAmount
		case RankAmount, RankQuantity:
		default:
			return o, invalid("rankBy: AMOUNT or QUANTITY")
		}
	}
	if report == ReportCatalog {
		switch o.Status = strings.ToUpper(strings.TrimSpace(in.Status)); o.Status {
		case "", "ALL":
			o.Status = ""
		case "ACTIVE", "INACTIVE":
		default:
			return o, invalid("status: ACTIVE, INACTIVE or ALL")
		}
	}
	switch report {
	case ReportVat, ReportFiscalCredits, ReportReceived, ReportBalance:
		o.View = ViewLocal // always in the local currency
	case ReportShifts, ReportCatalog:
		o.View = ViewByCurrency // cash is counted per currency; prices as typed
	}
	return o, nil
}

// filterValue checks one filter of the received documents or the balance
// ("" = the default) (pure, tested; invsys #53).
func filterValue(name, value, fallback string, allowed map[string][]string) (string, error) {
	value = strings.ToUpper(strings.TrimSpace(value))
	if value == "" {
		return fallback, nil
	}
	if _, ok := allowed[value]; !ok {
		names := make([]string, 0, len(allowed))
		for key := range allowed {
			names = append(names, key)
		}
		sort.Strings(names)
		return "", invalid("%s: one of %s", name, strings.Join(names, ", "))
	}
	return value, nil
}
