package blinvoicereport

import (
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/milbertk/invsys/dataBasesLedger/invoiceissued"
	"github.com/milbertk/invsys/dataBasesLedger/invoicereport"
)

// Header is the first part of every report.
type Header struct {
	Report        string    `json:"report"`
	DateFrom      string    `json:"dateFrom"`
	DateTo        string    `json:"dateTo"`
	View          string    `json:"view"`          // BY_CURRENCY | LOCAL
	LocalCurrency string    `json:"localCurrency"` // CRC | USD
	Country       string    `json:"country"`
	GeneratedAt   time.Time `json:"generatedAt"`
	// Notes for the screen: NOT_CONVERTED (some documents keep their
	// currency in the LOCAL view), ELECTRONIC_ONLY (VAT of a Hacienda
	// company), REJECTED_NOT_SUMMED (there are rejected documents).
	Notes []string `json:"notes"`
}

func (h *Header) note(code string) {
	for _, existing := range h.Notes {
		if existing == code {
			return
		}
	}
	h.Notes = append(h.Notes, code)
}

// DocumentView is one document of a report. The amounts are positive and in
// Currency (the document currency, or the local one in the LOCAL view);
// SignedTotal has the sign of the document (movements).
type DocumentView struct {
	IssuedID         int64     `json:"issuedId"`
	InternalNumber   int64     `json:"internalNumber"`
	DocumentType     string    `json:"documentType"`
	Electronic       bool      `json:"electronic"`
	Category         string    `json:"category"`
	Purpose          string    `json:"purpose"`
	Consecutive      string    `json:"consecutive"`
	IssuedAt         time.Time `json:"issuedAt"`
	Day              string    `json:"day"` // YYYY-MM-DD, Costa Rica time
	Customer         *string   `json:"customer"`
	ReceiverID       *string   `json:"receiverId"`
	UserID           string    `json:"userId"`
	User             string    `json:"user"` // name or e-mail ("" = unknown)
	BranchCode       string    `json:"branchCode"`
	BranchName       *string   `json:"branchName"`
	RegisterID       *int64    `json:"registerId"`
	RegisterName     *string   `json:"registerName"`
	SaleCondition    string    `json:"saleCondition"`
	PaymentMethod    *string   `json:"paymentMethod"`
	DocumentCurrency string    `json:"documentCurrency"`
	ExchangeRate     string    `json:"exchangeRate"`
	Currency         string    `json:"currency"`
	Discount         string    `json:"discount"`
	Net              string    `json:"net"`
	Tax              string    `json:"tax"`
	OtherCharges     string    `json:"otherCharges"`
	Total            string    `json:"total"`
	Sign             int       `json:"sign"`
	SignedTotal      string    `json:"signedTotal"`
	HaciendaStatus   string    `json:"haciendaStatus"`
	Counted          bool      `json:"counted"` // false: rejected by Hacienda (listed, not summed)
	Cancelled        bool      `json:"cancelled"`
	Replaced         bool      `json:"replaced"`
	Reference        *string   `json:"reference"` // consecutive of the document a note points to
}

// amounts of one document in the currency of the view.
type amounts struct {
	currency                                string
	discount, net, tax, otherCharges, total int64
	converted                               bool
}

// docAmounts converts the totals of a document (pure).
func docAmounts(d invoicereport.DocumentRowS, conv converter) (amounts, error) {
	rate, err := units(d.ExchangeRate)
	if err != nil {
		return amounts{}, err
	}
	var a amounts
	for _, field := range []struct {
		text   string
		target *int64
	}{
		{d.TotalDiscount, &a.discount}, {d.TotalNet, &a.net}, {d.TotalTax, &a.tax},
		{d.TotalOtherCharges, &a.otherCharges}, {d.Total, &a.total},
	} {
		value, err := units(field.text)
		if err != nil {
			return amounts{}, err
		}
		if *field.target, a.currency, err = conv.convert(value, d.Currency, rate); err != nil {
			return amounts{}, err
		}
	}
	a.converted = a.currency != d.Currency
	return a, nil
}

func counted(d invoicereport.DocumentRowS) bool {
	return d.HaciendaStatus != "REJECTED"
}

func dayOf(t time.Time) string {
	return t.In(costaRica).Format("2006-01-02")
}

func labelOf(text *string) string {
	if text == nil {
		return ""
	}
	return strings.TrimSpace(*text)
}

// documentView builds one row of a report (pure).
func documentView(d invoicereport.DocumentRowS, a amounts) DocumentView {
	return DocumentView{
		IssuedID: d.IssuedID, InternalNumber: d.InternalNumber, DocumentType: d.DocumentType, Electronic: d.Electronic,
		Category: d.Category, Purpose: d.Purpose, Consecutive: d.Consecutive, IssuedAt: d.IssuedAt, Day: dayOf(d.IssuedAt),
		Customer: d.ReceiverName, ReceiverID: d.ReceiverID, UserID: d.CreatedBy, User: labelOf(d.UserLabel),
		BranchCode: d.BranchCode, BranchName: d.BranchName, RegisterID: d.CashRegisterID, RegisterName: d.RegisterName,
		SaleCondition: d.SaleCondition, PaymentMethod: d.PaymentMethod, DocumentCurrency: d.Currency,
		ExchangeRate: d.ExchangeRate, Currency: a.currency, Discount: money(a.discount), Net: money(a.net),
		Tax: money(a.tax), OtherCharges: money(a.otherCharges), Total: money(a.total), Sign: d.Sign,
		SignedTotal: money(int64(d.Sign) * a.total), HaciendaStatus: d.HaciendaStatus, Counted: counted(d),
		Cancelled: d.Cancelled, Replaced: d.Replaced, Reference: d.Reference,
	}
}

// DocumentTotals are the totals of one currency of a list of documents
// (only the counted ones, positive amounts).
type DocumentTotals struct {
	Currency     string `json:"currency"`
	Count        int    `json:"count"`    // counted documents
	Rejected     int    `json:"rejected"` // listed, not summed
	Discount     string `json:"discount"`
	Net          string `json:"net"`
	Tax          string `json:"tax"`
	OtherCharges string `json:"otherCharges"`
	Total        string `json:"total"`
}

// DocumentsReport: invoices, credit notes, debit notes or annulments.
type DocumentsReport struct {
	Header
	Count     int              `json:"count"`
	Rejected  int              `json:"rejected"`
	Documents []DocumentView   `json:"documents"`
	Totals    []DocumentTotals `json:"totals"`
}

// buildDocuments lists the documents with the totals per currency (pure, tested).
func buildDocuments(header Header, rows []invoicereport.DocumentRowS, conv converter) (*DocumentsReport, error) {
	report := &DocumentsReport{Header: header, Documents: []DocumentView{}, Totals: []DocumentTotals{}}
	type acc struct {
		count, rejected                         int
		discount, net, tax, otherCharges, total int64
	}
	byCurrency := map[string]*acc{}
	for _, d := range rows {
		a, err := docAmounts(d, conv)
		if err != nil {
			return nil, err
		}
		if conv.view == ViewLocal && a.currency != conv.local {
			report.note("NOT_CONVERTED")
		}
		report.Documents = append(report.Documents, documentView(d, a))
		t := byCurrency[a.currency]
		if t == nil {
			t = &acc{}
			byCurrency[a.currency] = t
		}
		if !counted(d) {
			t.rejected++
			report.Rejected++
			report.note("REJECTED_NOT_SUMMED")
			continue
		}
		t.count++
		t.discount += a.discount
		t.net += a.net
		t.tax += a.tax
		t.otherCharges += a.otherCharges
		t.total += a.total
	}
	for _, currency := range sortedCurrencies(byCurrency) {
		t := byCurrency[currency]
		report.Totals = append(report.Totals, DocumentTotals{
			Currency: currency, Count: t.count, Rejected: t.rejected, Discount: money(t.discount), Net: money(t.net),
			Tax: money(t.tax), OtherCharges: money(t.otherCharges), Total: money(t.total),
		})
	}
	report.Count = len(report.Documents)
	return report, nil
}

func sortedCurrencies[T any](m map[string]T) []string {
	list := make([]string, 0, len(m))
	for currency := range m {
		list = append(list, currency)
	}
	sort.Slice(list, func(i, j int) bool {
		if currencyOrder(list[i]) != currencyOrder(list[j]) {
			return currencyOrder(list[i]) < currencyOrder(list[j])
		}
		return list[i] < list[j]
	})
	return list
}

// DayTotal is the movement of one day in one currency.
type DayTotal struct {
	Day      string `json:"day"`
	Currency string `json:"currency"`
	Count    int    `json:"count"`
	In       string `json:"in"`  // documents that add
	Out      string `json:"out"` // documents that subtract (positive)
	Net      string `json:"net"` // in - out
}

// MovementTotal is the movement of the whole period in one currency.
type MovementTotal struct {
	Currency string `json:"currency"`
	Count    int    `json:"count"`
	Rejected int    `json:"rejected"`
	In       string `json:"in"`
	Out      string `json:"out"`
	Net      string `json:"net"`
}

// MovementsReport: every document with its sign and the net of each day.
type MovementsReport struct {
	Header
	Count     int             `json:"count"`
	Rejected  int             `json:"rejected"`
	Documents []DocumentView  `json:"documents"`
	Days      []DayTotal      `json:"days"`
	Totals    []MovementTotal `json:"totals"`
}

// buildMovements adds the signed totals per day and currency (pure, tested).
func buildMovements(header Header, rows []invoicereport.DocumentRowS, conv converter) (*MovementsReport, error) {
	report := &MovementsReport{Header: header, Documents: []DocumentView{}, Days: []DayTotal{}, Totals: []MovementTotal{}}
	type acc struct {
		count, rejected int
		in, out         int64
	}
	days := map[string]map[string]*acc{} // currency -> day
	totals := map[string]*acc{}
	for _, d := range rows {
		a, err := docAmounts(d, conv)
		if err != nil {
			return nil, err
		}
		if conv.view == ViewLocal && a.currency != conv.local {
			report.note("NOT_CONVERTED")
		}
		view := documentView(d, a)
		report.Documents = append(report.Documents, view)
		t := totals[a.currency]
		if t == nil {
			t = &acc{}
			totals[a.currency] = t
			days[a.currency] = map[string]*acc{}
		}
		if !counted(d) {
			t.rejected++
			report.Rejected++
			report.note("REJECTED_NOT_SUMMED")
			continue
		}
		day := days[a.currency][view.Day]
		if day == nil {
			day = &acc{}
			days[a.currency][view.Day] = day
		}
		for _, x := range []*acc{t, day} {
			x.count++
			if d.Sign < 0 {
				x.out += a.total
			} else {
				x.in += a.total
			}
		}
	}
	for _, currency := range sortedCurrencies(totals) {
		t := totals[currency]
		report.Totals = append(report.Totals, MovementTotal{Currency: currency, Count: t.count, Rejected: t.rejected,
			In: money(t.in), Out: money(t.out), Net: money(t.in - t.out)})
		keys := make([]string, 0, len(days[currency]))
		for day := range days[currency] {
			keys = append(keys, day)
		}
		sort.Strings(keys)
		for _, key := range keys {
			x := days[currency][key]
			report.Days = append(report.Days, DayTotal{Day: key, Currency: currency, Count: x.count,
				In: money(x.in), Out: money(x.out), Net: money(x.in - x.out)})
		}
	}
	report.Count = len(report.Documents)
	return report, nil
}

// SummaryGroup is one bar of the summary (signed amounts; Net and Tax are
// empty when grouped by payment method: a payment has only its amount).
type SummaryGroup struct {
	Key   string  `json:"key"`
	Label string  `json:"label"`
	Count int     `json:"count"`
	Net   *string `json:"net"`
	Tax   *string `json:"tax"`
	Total string  `json:"total"`
}

// SummaryBlock is the summary of one currency.
type SummaryBlock struct {
	Currency string         `json:"currency"`
	Groups   []SummaryGroup `json:"groups"`
	Total    SummaryGroup   `json:"total"`
}

// SummaryReport: the documents grouped (chart + table).
type SummaryReport struct {
	Header
	GroupBy  string         `json:"groupBy"`
	Rejected int            `json:"rejected"`
	Blocks   []SummaryBlock `json:"blocks"`
}

// groupKey returns the key and label of a document in the summary.
func groupKey(groupBy string, d invoicereport.DocumentRowS) (string, string) {
	switch groupBy {
	case GroupUser:
		return d.CreatedBy, labelOf(d.UserLabel)
	case GroupRegister:
		if d.CashRegisterID == nil {
			return "", ""
		}
		return d.BranchCode + "-" + d.TerminalCode, labelOf(d.RegisterName)
	case GroupBranch:
		return d.BranchCode, labelOf(d.BranchName)
	case GroupDay:
		day := dayOf(d.IssuedAt)
		return day, day
	case GroupMonth:
		month := dayOf(d.IssuedAt)[:7]
		return month, month
	case GroupDocumentType:
		if d.Purpose == "ANNULMENT" {
			return d.DocumentType + "-ANNULMENT", ""
		}
		return d.DocumentType, ""
	case GroupOrigin: // #43: the screen of Aleph Invoicing, or the other system by name
		if d.Channel == invoiceissued.ChannelExternal {
			return "EXTERNAL:" + d.SourceSystem, d.SourceSystem
		}
		return d.Channel, ""
	case GroupBrand: // #44: the brand, or the company itself
		if d.BrandID == nil {
			return "COMPANY", ""
		}
		return strconv.FormatInt(*d.BrandID, 10), d.BrandName
	}
	return "", ""
}

// buildSummary groups the counted documents (pure, tested). payments are
// used for the PAYMENT_METHOD group: a document paid with cash and card is
// in both groups; a document without payments (on credit) uses its own
// payment method ("" = none).
func buildSummary(header Header, groupBy string, rows []invoicereport.DocumentRowS, payments []invoicereport.PaymentRowS, conv converter) (*SummaryReport, error) {
	report := &SummaryReport{Header: header, GroupBy: groupBy, Blocks: []SummaryBlock{}}
	paid := map[int64][]invoicereport.PaymentRowS{}
	for _, p := range payments {
		paid[p.IssuedID] = append(paid[p.IssuedID], p)
	}
	type acc struct {
		label           string
		count           int
		net, tax, total int64
		seen            map[int64]bool
	}
	blocks := map[string]map[string]*acc{}
	add := func(currency, key, label string, issuedID int64, net, tax, total int64) {
		if blocks[currency] == nil {
			blocks[currency] = map[string]*acc{}
		}
		g := blocks[currency][key]
		if g == nil {
			g = &acc{seen: map[int64]bool{}}
			blocks[currency][key] = g
		}
		if g.label == "" {
			g.label = label
		}
		if !g.seen[issuedID] {
			g.seen[issuedID] = true
			g.count++
		}
		g.net += net
		g.tax += tax
		g.total += total
	}
	for _, d := range rows {
		if !counted(d) {
			report.Rejected++
			report.note("REJECTED_NOT_SUMMED")
			continue
		}
		a, err := docAmounts(d, conv)
		if err != nil {
			return nil, err
		}
		if conv.view == ViewLocal && a.currency != conv.local {
			report.note("NOT_CONVERTED")
		}
		sign := int64(d.Sign)
		if groupBy != GroupPaymentMethod {
			key, label := groupKey(groupBy, d)
			add(a.currency, key, label, d.IssuedID, sign*a.net, sign*a.tax, sign*a.total)
			continue
		}
		list := paid[d.IssuedID]
		if len(list) == 0 {
			method := labelOf(d.PaymentMethod)
			add(a.currency, method, "", d.IssuedID, 0, 0, sign*a.total)
			continue
		}
		rate, err := units(d.ExchangeRate)
		if err != nil {
			return nil, err
		}
		for _, p := range list {
			value, err := units(p.Amount)
			if err != nil {
				return nil, err
			}
			converted, currency, err := conv.convert(value, d.Currency, rate)
			if err != nil {
				return nil, err
			}
			add(currency, p.PaymentMethod, "", d.IssuedID, 0, 0, sign*converted)
		}
	}
	chronological := groupBy == GroupDay || groupBy == GroupMonth
	for _, currency := range sortedCurrencies(blocks) {
		block := SummaryBlock{Currency: currency, Groups: []SummaryGroup{}}
		var net, tax, total int64
		for key, g := range blocks[currency] {
			group := SummaryGroup{Key: key, Label: g.label, Count: g.count, Total: money(g.total)}
			if groupBy != GroupPaymentMethod {
				n, t := money(g.net), money(g.tax)
				group.Net, group.Tax = &n, &t
			}
			block.Groups = append(block.Groups, group)
			net += g.net
			tax += g.tax
			total += g.total
		}
		// A document is counted once in the total even when it is in two groups.
		seen := map[int64]bool{}
		for _, g := range blocks[currency] {
			for id := range g.seen {
				seen[id] = true
			}
		}
		totals := map[string]int64{}
		for key, g := range blocks[currency] {
			totals[key] = g.total
		}
		sort.Slice(block.Groups, func(i, j int) bool {
			a, b := block.Groups[i], block.Groups[j]
			if !chronological && totals[a.Key] != totals[b.Key] {
				return totals[a.Key] > totals[b.Key]
			}
			return a.Key < b.Key
		})
		block.Total = SummaryGroup{Key: "TOTAL", Count: len(seen), Total: money(total)}
		if groupBy != GroupPaymentMethod {
			n, t := money(net), money(tax)
			block.Total.Net, block.Total.Tax = &n, &t
		}
		report.Blocks = append(report.Blocks, block)
	}
	return report, nil
}

// CustomerRow is one customer of the top.
type CustomerRow struct {
	Rank       int     `json:"rank"`
	Key        string  `json:"key"`
	Name       *string `json:"name"`
	ReceiverID *string `json:"receiverId"`
	Count      int     `json:"count"`
	Net        string  `json:"net"`
	Total      string  `json:"total"`
}

// CustomerBlock is the top of one currency. WithoutCustomer: the documents
// without a customer (tickets), not ranked.
type CustomerBlock struct {
	Currency        string        `json:"currency"`
	Customers       int           `json:"customers"` // customers with documents
	Rows            []CustomerRow `json:"rows"`
	WithoutCustomer CustomerRow   `json:"withoutCustomer"`
	Total           string        `json:"total"` // every counted document (also without customer)
}

// CustomersReport: the top customers by amount (net of their credit notes).
type CustomersReport struct {
	Header
	Top      int             `json:"top"`
	Rejected int             `json:"rejected"`
	Blocks   []CustomerBlock `json:"blocks"`
}

// buildTopCustomers ranks the customers by their signed total (pure, tested).
func buildTopCustomers(header Header, top int, rows []invoicereport.DocumentRowS, conv converter) (*CustomersReport, error) {
	report := &CustomersReport{Header: header, Top: top, Blocks: []CustomerBlock{}}
	type acc struct {
		row        CustomerRow
		net, total int64
	}
	blocks := map[string]map[string]*acc{}
	for _, d := range rows {
		if !counted(d) {
			report.Rejected++
			report.note("REJECTED_NOT_SUMMED")
			continue
		}
		a, err := docAmounts(d, conv)
		if err != nil {
			return nil, err
		}
		if conv.view == ViewLocal && a.currency != conv.local {
			report.note("NOT_CONVERTED")
		}
		key := ""
		switch {
		case d.CustomerID != nil:
			key = "C" + itoa(*d.CustomerID)
		case labelOf(d.ReceiverID) != "":
			key = "R" + labelOf(d.ReceiverID)
		}
		if blocks[a.currency] == nil {
			blocks[a.currency] = map[string]*acc{}
		}
		c := blocks[a.currency][key]
		if c == nil {
			c = &acc{row: CustomerRow{Key: key}}
			blocks[a.currency][key] = c
		}
		// The newest name and identification win.
		if d.ReceiverName != nil {
			c.row.Name = d.ReceiverName
		}
		if d.ReceiverID != nil {
			c.row.ReceiverID = d.ReceiverID
		}
		c.row.Count++
		c.net += int64(d.Sign) * a.net
		c.total += int64(d.Sign) * a.total
	}
	for _, currency := range sortedCurrencies(blocks) {
		block := CustomerBlock{Currency: currency, Rows: []CustomerRow{}}
		var total int64
		list := []*acc{}
		for key, c := range blocks[currency] {
			total += c.total
			c.row.Net, c.row.Total = money(c.net), money(c.total)
			if key == "" {
				block.WithoutCustomer = c.row
				continue
			}
			list = append(list, c)
		}
		block.WithoutCustomer.Net, block.WithoutCustomer.Total = orZero(block.WithoutCustomer.Net), orZero(block.WithoutCustomer.Total)
		sort.Slice(list, func(i, j int) bool {
			if list[i].total != list[j].total {
				return list[i].total > list[j].total
			}
			return list[i].row.Key < list[j].row.Key
		})
		block.Customers = len(list)
		for i, c := range list {
			if i >= top {
				break
			}
			c.row.Rank = i + 1
			block.Rows = append(block.Rows, c.row)
		}
		block.Total = money(total)
		report.Blocks = append(report.Blocks, block)
	}
	return report, nil
}

func orZero(text string) string {
	if text == "" {
		return money(0)
	}
	return text
}

func itoa(value int64) string {
	return strconv.FormatInt(value, 10)
}
