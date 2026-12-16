package blinvoicereport

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/milbertk/invsys/bussunessLedger/blinvoicecashregister"
	"github.com/milbertk/invsys/dataBasesLedger/invoicecashregister"
	"github.com/milbertk/invsys/dataBasesLedger/invoicereport"
)

func str(text string) *string { return &text }
func id(value int64) *int64   { return &value }

func fixNow(t *testing.T, value time.Time) {
	t.Helper()
	old := now
	now = func() time.Time { return value }
	t.Cleanup(func() { now = old })
}

func TestCheckInputDefaultsAndLimits(t *testing.T) {
	fixNow(t, time.Date(2026, 12, 7, 3, 0, 0, 0, time.UTC)) // 6 Dec 21:00 in Costa Rica
	o, err := checkInput(ReportInvoices, ReportInput{})
	if err != nil {
		t.Fatal(err)
	}
	if o.DateFrom != "2026-12-01" || o.DateTo != "2026-12-06" || o.View != ViewByCurrency {
		t.Fatalf("defaults: %+v", o)
	}
	if got := o.Filter.To.Sub(o.Filter.From); got != 6*24*time.Hour {
		t.Fatalf("the whole last day must be included: %v", got)
	}
	if len(o.Filter.Kinds) != 1 || o.Filter.Kinds[0] != "SALES" {
		t.Fatalf("kinds: %v", o.Filter.Kinds)
	}
	bad := []struct {
		report string
		in     ReportInput
		want   string
	}{
		{ReportInvoices, ReportInput{DateFrom: "2026-13-01"}, "dateFrom"},
		{ReportInvoices, ReportInput{DateFrom: "2026-12-05", DateTo: "2026-12-01"}, "on or after"},
		{ReportInvoices, ReportInput{DateFrom: "2025-01-01", DateTo: "2026-12-01"}, "at most 366 days"},
		{ReportInvoices, ReportInput{BranchCode: "1"}, "3 digits"},
		{ReportInvoices, ReportInput{RegisterID: "x"}, "registerId"},
		{ReportInvoices, ReportInput{DocumentType: "05"}, "documentType"},
		{ReportInvoices, ReportInput{Hacienda: "LOST"}, "hacienda"},
		{ReportInvoices, ReportInput{Currency: "EUR"}, "currency"},
		{ReportInvoices, ReportInput{View: "ALL"}, "view"},
		{ReportSummary, ReportInput{GroupBy: "CUSTOMER"}, "groupBy"},
		{ReportTopProducts, ReportInput{Top: "15"}, "top"},
		{ReportTopProducts, ReportInput{RankBy: "PRICE"}, "rankBy"},
		{ReportCatalog, ReportInput{Status: "OLD"}, "status"},
	}
	for _, c := range bad {
		if _, err := checkInput(c.report, c.in); err == nil || !strings.Contains(err.Error(), c.want) || !strings.HasPrefix(err.Error(), "invalid") {
			t.Errorf("%s %+v: want %q, got %v", c.report, c.in, c.want, err)
		}
	}
	if _, err := checkInput("PAYROLL", ReportInput{}); err != ErrUnknownReport {
		t.Fatalf("unknown report: %v", err)
	}
}

func TestCheckInputPerReport(t *testing.T) {
	fixNow(t, time.Date(2026, 12, 7, 18, 0, 0, 0, time.UTC))
	o, _ := checkInput(ReportSummary, ReportInput{})
	if o.GroupBy != GroupDay {
		t.Fatalf("summary default group: %q", o.GroupBy)
	}
	o, _ = checkInput(ReportTopProducts, ReportInput{Top: "50", RankBy: "quantity"})
	if o.Top != 50 || o.RankBy != RankQuantity || len(o.Filter.Categories) != 2 {
		t.Fatalf("top products: %+v", o)
	}
	o, _ = checkInput(ReportTopCustomers, ReportInput{})
	if o.Top != DefaultTop {
		t.Fatalf("top default: %d", o.Top)
	}
	o, _ = checkInput(ReportVat, ReportInput{View: "BY_CURRENCY"})
	if o.View != ViewLocal {
		t.Fatalf("VAT is always in the local currency: %q", o.View)
	}
	o, _ = checkInput(ReportShifts, ReportInput{View: "LOCAL"})
	if o.View != ViewByCurrency {
		t.Fatalf("shifts are always by currency: %q", o.View)
	}
	o, _ = checkInput(ReportAnnulments, ReportInput{BranchCode: "002", RegisterID: "7", UserID: " u1 "})
	if o.Filter.Kinds[0] != "ANNULMENT" || o.Filter.BranchCode != "002" || o.Filter.RegisterID != 7 || o.Filter.UserID != "u1" {
		t.Fatalf("annulments: %+v", o.Filter)
	}
	o, _ = checkInput(ReportCatalog, ReportInput{Status: "all"})
	if o.Status != "" {
		t.Fatalf("catalog ALL: %q", o.Status)
	}
}

func TestConverter(t *testing.T) {
	cr := converter{view: ViewLocal, local: "CRC"}
	// $10.50 at 505.12345 = ₡5 303.796225 -> 5303.79623 (half up)
	value, currency, err := cr.convert(1050000, "USD", 50512345)
	if err != nil || currency != "CRC" || money(value) != "5303.79623" {
		t.Fatalf("USD -> CRC: %s %s %v", money(value), currency, err)
	}
	if value, currency, _ = cr.convert(-1050000, "USD", 50512345); money(value) != "-5303.79623" || currency != "CRC" {
		t.Fatalf("negative: %s", money(value))
	}
	if _, _, err = cr.convert(100, "USD", 0); err == nil {
		t.Fatal("a missing rate must fail")
	}
	byCurrency := converter{view: ViewByCurrency, local: "CRC"}
	if value, currency, _ = byCurrency.convert(1050000, "USD", 50512345); value != 1050000 || currency != "USD" {
		t.Fatalf("by currency keeps it: %d %s", value, currency)
	}
	us := converter{view: ViewLocal, local: "USD"}
	if value, currency, _ = us.convert(500000, "CRC", 100000); value != 500000 || currency != "CRC" {
		t.Fatalf("colones of a US company are not converted: %d %s", value, currency)
	}
	if localCurrency("us") != "USD" || localCurrency("CR") != "CRC" {
		t.Fatal("local currency")
	}
}

// doc builds a document row (amounts as texts).
func doc(issuedID int64, docType, category, purpose, currency, rate, net, tax, total, status string, sign int, at time.Time) invoicereport.DocumentRowS {
	return invoicereport.DocumentRowS{
		IssuedID: issuedID, InternalNumber: issuedID, DocumentType: docType, Category: category, Purpose: purpose,
		Currency: currency, ExchangeRate: rate, TotalNet: net, TotalTax: tax, TotalDiscount: "0", TotalOtherCharges: "0",
		Total: total, HaciendaStatus: status, Sign: sign, IssuedAt: at, BranchCode: "001", TerminalCode: "00001",
		CreatedBy: "u1", UserLabel: str("Ana"), SaleCondition: "01",
	}
}

var day1 = time.Date(2026, 12, 1, 15, 0, 0, 0, time.UTC)
var day2 = time.Date(2026, 12, 3, 2, 0, 0, 0, time.UTC) // 2 Dec 20:00 in Costa Rica

func sampleDocs() []invoicereport.DocumentRowS {
	return []invoicereport.DocumentRowS{
		doc(1, "01", "SALE", "NORMAL", "CRC", "1", "10000", "1300", "11300", "ACCEPTED", 1, day1),
		doc(2, "04", "SALE", "NORMAL", "USD", "500", "100", "13", "113", "ACCEPTED", 1, day1),
		doc(3, "03", "SALE", "NORMAL", "CRC", "1", "1000", "130", "1130", "ACCEPTED", -1, day2),
		doc(4, "01", "SALE", "NORMAL", "CRC", "1", "5000", "650", "5650", "REJECTED", 1, day2),
		doc(5, "08", "PURCHASE", "NORMAL", "CRC", "1", "2000", "0", "2000", "NA", -1, day2),
	}
}

func TestBuildDocumentsByCurrencyAndLocal(t *testing.T) {
	report, err := buildDocuments(Header{Notes: []string{}}, sampleDocs(), converter{view: ViewByCurrency, local: "CRC"})
	if err != nil {
		t.Fatal(err)
	}
	if report.Count != 5 || report.Rejected != 1 || len(report.Totals) != 2 {
		t.Fatalf("report: count=%d rejected=%d totals=%+v", report.Count, report.Rejected, report.Totals)
	}
	crc, usd := report.Totals[0], report.Totals[1]
	// The list adds the amounts as they are (no sign); the rejected one is not summed.
	if crc.Currency != "CRC" || crc.Count != 3 || crc.Rejected != 1 || crc.Total != "14430.00000" {
		t.Fatalf("CRC totals: %+v", crc)
	}
	if usd.Currency != "USD" || usd.Total != "113.00000" {
		t.Fatalf("USD totals: %+v", usd)
	}
	if report.Documents[3].Counted || !report.Documents[0].Counted || report.Documents[2].SignedTotal != "-1130.00000" {
		t.Fatalf("rows: %+v", report.Documents)
	}
	if report.Documents[2].Day != "2026-12-02" {
		t.Fatalf("Costa Rica day: %s", report.Documents[2].Day)
	}
	if len(report.Notes) != 1 || report.Notes[0] != "REJECTED_NOT_SUMMED" {
		t.Fatalf("notes: %v", report.Notes)
	}

	local, err := buildDocuments(Header{Notes: []string{}}, sampleDocs(), converter{view: ViewLocal, local: "CRC"})
	if err != nil {
		t.Fatal(err)
	}
	if len(local.Totals) != 1 || local.Totals[0].Total != "70930.00000" { // 14430 + 113 x 500
		t.Fatalf("local totals: %+v", local.Totals)
	}
	if row := local.Documents[1]; row.Currency != "CRC" || row.DocumentCurrency != "USD" || row.Total != "56500.00000" {
		t.Fatalf("converted row: %+v", row)
	}
}

func TestBuildMovements(t *testing.T) {
	report, err := buildMovements(Header{Notes: []string{}}, sampleDocs(), converter{view: ViewLocal, local: "CRC"})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Totals) != 1 {
		t.Fatalf("totals: %+v", report.Totals)
	}
	total := report.Totals[0]
	// in: 11300 + 56500 ; out: 1130 + 2000 (the rejected invoice is not summed)
	if total.In != "67800.00000" || total.Out != "3130.00000" || total.Net != "64670.00000" || total.Count != 4 || total.Rejected != 1 {
		t.Fatalf("total: %+v", total)
	}
	if len(report.Days) != 2 || report.Days[0].Day != "2026-12-01" || report.Days[1].Day != "2026-12-02" ||
		report.Days[1].Net != "-3130.00000" {
		t.Fatalf("days: %+v", report.Days)
	}
}

func TestBuildSummary(t *testing.T) {
	docs := sampleDocs()
	docs[1].CreatedBy, docs[1].UserLabel = "u2", str("Beto")
	report, err := buildSummary(Header{Notes: []string{}}, GroupUser, docs, nil, converter{view: ViewLocal, local: "CRC"})
	if err != nil {
		t.Fatal(err)
	}
	block := report.Blocks[0]
	if len(block.Groups) != 2 || block.Groups[0].Key != "u2" || block.Groups[0].Total != "56500.00000" ||
		block.Groups[1].Label != "Ana" || block.Groups[1].Total != "8170.00000" || *block.Groups[1].Net != "7000.00000" {
		t.Fatalf("groups: %+v", block.Groups)
	}
	if block.Total.Count != 4 || block.Total.Total != "64670.00000" || report.Rejected != 1 {
		t.Fatalf("total: %+v rejected=%d", block.Total, report.Rejected)
	}

	// By payment method: document 1 paid with cash and card is in both groups, once in the count.
	payments := []invoicereport.PaymentRowS{
		{IssuedID: 1, PaymentMethod: "01", Amount: "5000"}, {IssuedID: 1, PaymentMethod: "02", Amount: "6300"},
		{IssuedID: 2, PaymentMethod: "02", Amount: "113"},
	}
	docs[2].PaymentMethod = str("01")
	report, err = buildSummary(Header{Notes: []string{}}, GroupPaymentMethod, docs, payments, converter{view: ViewLocal, local: "CRC"})
	if err != nil {
		t.Fatal(err)
	}
	block = report.Blocks[0]
	got := map[string]SummaryGroup{}
	for _, g := range block.Groups {
		got[g.Key] = g
	}
	if got["02"].Total != "62800.00000" || got["02"].Count != 2 || got["01"].Total != "3870.00000" ||
		got[""].Total != "-2000.00000" || got["01"].Net != nil {
		t.Fatalf("payment groups: %+v", block.Groups)
	}
	if block.Total.Count != 4 || block.Total.Total != "64670.00000" {
		t.Fatalf("payment total: %+v", block.Total)
	}

	// By day: chronological.
	report, _ = buildSummary(Header{Notes: []string{}}, GroupDay, docs, nil, converter{view: ViewByCurrency, local: "CRC"})
	if report.Blocks[0].Groups[0].Key != "2026-12-01" || report.Blocks[1].Currency != "USD" {
		t.Fatalf("by day: %+v", report.Blocks)
	}
}

func TestBuildTopCustomers(t *testing.T) {
	docs := sampleDocs()[:4]
	docs[0].CustomerID, docs[0].ReceiverName = id(7), str("Acme")
	docs[2].CustomerID, docs[2].ReceiverName = id(7), str("Acme S.A.") // credit note of the same customer
	docs[1].ReceiverID, docs[1].ReceiverName = str("3101123456"), str("Beta")
	extra := doc(6, "04", "SALE", "NORMAL", "CRC", "1", "100", "13", "113", "ACCEPTED", 1, day2) // no customer
	docs = append(docs, extra)
	report, err := buildTopCustomers(Header{Notes: []string{}}, 1, docs, converter{view: ViewLocal, local: "CRC"})
	if err != nil {
		t.Fatal(err)
	}
	block := report.Blocks[0]
	if block.Customers != 2 || len(block.Rows) != 1 || block.Rows[0].Key != "R3101123456" || block.Rows[0].Rank != 1 {
		t.Fatalf("top 1: %+v", block)
	}
	report, _ = buildTopCustomers(Header{Notes: []string{}}, 10, docs, converter{view: ViewLocal, local: "CRC"})
	block = report.Blocks[0]
	if len(block.Rows) != 2 || block.Rows[1].Key != "C7" || block.Rows[1].Total != "10170.00000" ||
		*block.Rows[1].Name != "Acme S.A." || block.Rows[1].Count != 2 {
		t.Fatalf("customers: %+v", block.Rows)
	}
	if block.WithoutCustomer.Total != "113.00000" || block.Total != "66783.00000" {
		t.Fatalf("without customer / total: %+v %s", block.WithoutCustomer, block.Total)
	}
}

func TestBuildProducts(t *testing.T) {
	sales := []invoicereport.ProductSaleS{
		{ProductKey: "P1", ProductID: id(1), Code: str("A"), Description: "Coffee", Currency: "CRC", ExchangeRate: "1", Sign: 1,
			Quantity: "10.000", Net: "10000", Tax: "1300", Total: "11300", Documents: 3},
		{ProductKey: "P1", ProductID: id(1), Code: str("A"), Description: "Coffee", Currency: "USD", ExchangeRate: "500", Sign: 1,
			Quantity: "1.000", Net: "2", Tax: "0.26", Total: "2.26", Documents: 1},
		{ProductKey: "P1", ProductID: id(1), Code: str("A"), Description: "Coffee", Currency: "CRC", ExchangeRate: "1", Sign: -1,
			Quantity: "2.000", Net: "2000", Tax: "260", Total: "2260", Documents: 1},
		{ProductKey: "P2", ProductID: id(2), Code: str("B"), Description: "Cake", Currency: "CRC", ExchangeRate: "1", Sign: 1,
			Quantity: "3.500", Net: "15000", Tax: "1950", Total: "16950", Documents: 2},
	}
	report, err := buildProducts(Header{Notes: []string{}}, RankAmount, 0, sales, converter{view: ViewLocal, local: "CRC"})
	if err != nil {
		t.Fatal(err)
	}
	block := report.Blocks[0]
	if len(report.Blocks) != 1 || block.Products != 2 || block.Rows[0].Key != "P2" || block.Rows[1].Net != "9000.00000" ||
		block.Rows[1].Quantity != "9.000" || block.Rows[1].Documents != 5 || block.Net != "24000.00000" {
		t.Fatalf("by amount: %+v", block)
	}
	report, _ = buildProducts(Header{Notes: []string{}}, RankQuantity, 1, sales, converter{view: ViewLocal, local: "CRC"})
	if rows := report.Blocks[0].Rows; len(rows) != 1 || rows[0].Key != "P1" || rows[0].Rank != 1 {
		t.Fatalf("top 1 by quantity: %+v", rows)
	}
	report, _ = buildProducts(Header{Notes: []string{}}, RankAmount, 0, sales, converter{view: ViewByCurrency, local: "CRC"})
	if len(report.Blocks) != 2 || report.Blocks[1].Currency != "USD" || report.Blocks[1].Rows[0].Net != "2.00000" {
		t.Fatalf("by currency: %+v", report.Blocks)
	}
}

func TestBuildVat(t *testing.T) {
	lines := []invoicereport.TaxLineS{
		{TaxCode: "01", RateCode: "08", Rate: "13.00", Currency: "CRC", ExchangeRate: "1", Sign: 1, Net: "10000", Tax: "1300", NetTax: "1300", Lines: 2},
		{TaxCode: "01", RateCode: "08", Rate: "13.00", IsService: true, Currency: "USD", ExchangeRate: "500", Sign: 1, Net: "10", Tax: "1.30", NetTax: "1.30", Lines: 1},
		{TaxCode: "01", RateCode: "08", Rate: "13.00", Currency: "CRC", ExchangeRate: "1", Sign: -1, Net: "1000", Tax: "130", NetTax: "130", Lines: 1},
		{TaxCode: "01", RateCode: "04", Rate: "4.00", Currency: "CRC", ExchangeRate: "1", Sign: 1, Net: "5000", Tax: "200", NetTax: "0", Lines: 1},
	}
	report, err := buildVat(Header{Notes: []string{}}, true, lines, converter{view: ViewLocal, local: "CRC"})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Rows) != 2 || report.Rows[0].RateCode != "08" || report.Rows[1].RateCode != "04" {
		t.Fatalf("rows: %+v", report.Rows)
	}
	r13 := report.Rows[0]
	if r13.SalesBase != "15000.00000" || r13.CreditBase != "1000.00000" || r13.NetBase != "14000.00000" ||
		r13.SalesTax != "1950.00000" || r13.NetTax != "1820.00000" || r13.GoodsBase != "9000.00000" || r13.ServicesBase != "5000.00000" {
		t.Fatalf("13%%: %+v", r13)
	}
	r4 := report.Rows[1]
	if r4.NetTax != "0.00000" || r4.ExoneratedTax != "200.00000" {
		t.Fatalf("4%% exonerated: %+v", r4)
	}
	if report.Total.NetBase != "19000.00000" || report.Total.NetTax != "1820.00000" || report.Currency != "CRC" ||
		len(report.Notes) != 1 || report.Notes[0] != "ELECTRONIC_ONLY" {
		t.Fatalf("total: %+v notes=%v", report.Total, report.Notes)
	}
	us, _ := buildVat(Header{Notes: []string{}}, false, lines[:1], converter{view: ViewLocal, local: "USD"})
	if len(us.Rows) != 0 || len(us.Notes) != 1 || us.Notes[0] != "NOT_CONVERTED" {
		t.Fatalf("US company with colones: %+v", us)
	}
}

func TestShiftsReport(t *testing.T) {
	counted, difference := "9500.00000", "-500.00000"
	summary := &blinvoicecashregister.ShiftSummary{Version: 3, DocumentCount: 4, RejectedCount: 1,
		Currencies: []blinvoicecashregister.CurrencySummary{
			{Currency: "CRC", Opening: "1000.00000", CashIn: "12000.00000", CashOut: "0.00000", Added: "0.00000",
				Pickups: "3000.00000", PickupCount: 1, Expected: "10000.00000", Counted: &counted, Difference: &difference, NetTotal: "15000.00000"},
			{Currency: "USD", Opening: "0.00000", CashIn: "20.00000", CashOut: "0.00000", Added: "0.00000",
				Pickups: "0.00000", Expected: "20.00000", NetTotal: "20.00000"},
		}}
	raw, _ := json.Marshal(summary)
	parsed, err := closedSummary(raw)
	if err != nil || parsed.Currencies[0].Pickups != "3000.00000" {
		t.Fatalf("closed summary: %v %+v", err, parsed)
	}
	closed := invoicecashregister.ShiftS{ShiftID: 1, Status: invoicecashregister.ShiftClosed, UserLabel: str("ana@x.com")}
	expected, countedOld, differenceOld := "2000.00000", "2100.00000", "100.00000"
	old := invoicecashregister.ShiftS{ShiftID: 2, Status: invoicecashregister.ShiftClosed, OpeningCash: "500.00000",
		ExpectedCash: &expected, CountedCash: &countedOld, CashDifference: &differenceOld, DocumentCount: 2}
	open := invoicecashregister.ShiftS{ShiftID: 3, Status: invoicecashregister.ShiftOpen, OpeningCash: "800.00000"}
	rows := []ShiftRow{shiftRow(closed, parsed), shiftRow(old, nil), shiftRow(open, &blinvoicecashregister.ShiftSummary{
		Currencies: []blinvoicecashregister.CurrencySummary{{Currency: "CRC", Opening: "800.00000", Expected: "800.00000"}}})}
	if rows[0].Cashier != "ana@x.com" || rows[0].Documents != 4 || rows[0].Rejected != 1 || len(rows[0].Currencies) != 2 {
		t.Fatalf("row: %+v", rows[0])
	}
	if c := rows[1].Currencies; len(c) != 1 || c[0].Expected != "2000.00000" || *c[0].Counted != "2100.00000" || rows[1].Documents != 2 {
		t.Fatalf("first version row: %+v", rows[1])
	}
	report, err := buildShifts(Header{Notes: []string{}}, rows, false)
	if err != nil {
		t.Fatal(err)
	}
	crc := report.Totals[0]
	if crc.Shifts != 3 || crc.Closed != 2 || crc.Expected != "12800.00000" || crc.Counted != "11600.00000" ||
		crc.Difference != "-400.00000" || crc.Pickups != "3000.00000" {
		t.Fatalf("CRC totals: %+v", crc)
	}
	if usd := report.Totals[1]; usd.Shifts != 1 || usd.Closed != 0 || usd.Expected != "20.00000" {
		t.Fatalf("USD totals: %+v", usd)
	}
}

func TestSortUsersAndCatalog(t *testing.T) {
	users := []UserOption{{UserID: "z", Label: "", Active: false}, {UserID: "b", Label: "beto", Active: true},
		{UserID: "c", Label: "Carla", Active: false}, {UserID: "a", Label: "Ana", Active: true}}
	sortUsers(users)
	if users[0].UserID != "a" || users[1].UserID != "b" || users[2].UserID != "c" || users[3].UserID != "z" {
		t.Fatalf("order: %+v", users)
	}
	report := buildCatalog(Header{Notes: []string{}}, "", []invoicereport.CatalogRowS{
		{ProductID: 1, Code: "A", Status: "ACTIVE"}, {ProductID: 2, Code: "B", Status: "INACTIVE"}})
	if report.Count != 2 || report.Active != 1 || report.Inactive != 1 {
		t.Fatalf("catalog: %+v", report)
	}
	if quantityText(1234500) != "12.345" {
		t.Fatalf("quantity: %s", quantityText(1234500))
	}
}

// invsys #43: the Origin filter and the summary grouped by origin.
func TestOriginFilterAndGroup(t *testing.T) {
	o, err := checkInput(ReportSummary, ReportInput{Origin: "pos", GroupBy: "origin"})
	if err != nil || o.Filter.Channel != "POS" || o.Filter.Source != "" || o.GroupBy != GroupOrigin {
		t.Fatalf("POS: %+v %v", o.Filter, err)
	}
	o, err = checkInput(ReportInvoices, ReportInput{Origin: "SERVICE_HUB"})
	if err != nil || o.Filter.Channel != "EXTERNAL" || o.Filter.Source != "SERVICE_HUB" {
		t.Fatalf("system: %+v %v", o.Filter, err)
	}
	for _, bad := range []string{"INVSYS", "x", "service hub", "1ABC"} {
		if _, err := checkInput(ReportInvoices, ReportInput{Origin: bad}); err == nil || !strings.HasPrefix(err.Error(), "invalid origin") {
			t.Fatalf("%q: %v", bad, err)
		}
	}
	docs := sampleDocs()
	for i := range docs {
		docs[i].Channel, docs[i].SourceSystem = "FORM", "INVSYS"
	}
	docs[0].Channel, docs[1].Channel, docs[1].SourceSystem = "POS", "EXTERNAL", "SERVICE_HUB"
	report, err := buildSummary(Header{Notes: []string{}}, GroupOrigin, docs, nil, converter{view: ViewLocal, local: "CRC"})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]SummaryGroup{}
	for _, g := range report.Blocks[0].Groups {
		got[g.Key] = g
	}
	if got["EXTERNAL:SERVICE_HUB"].Label != "SERVICE_HUB" || got["POS"].Count != 1 || len(got) != 3 {
		t.Fatalf("origin groups: %+v", report.Blocks[0].Groups)
	}
}

// invsys #44: the Brand filter and the "Brand" group of the summary.
func TestBrandFilterAndGroup(t *testing.T) {
	o, err := checkInput(ReportSummary, ReportInput{Brand: "4", GroupBy: "brand"})
	if err != nil || o.Filter.BrandID == nil || *o.Filter.BrandID != 4 || o.Filter.NoBrand || o.GroupBy != GroupBrand {
		t.Fatalf("brand 4: %+v %v", o.Filter, err)
	}
	o, err = checkInput(ReportInvoices, ReportInput{Brand: "company"})
	if err != nil || o.Filter.BrandID != nil || !o.Filter.NoBrand {
		t.Fatalf("company: %+v %v", o.Filter, err)
	}
	for _, bad := range []string{"0", "x", "-1"} {
		if _, err := checkInput(ReportInvoices, ReportInput{Brand: bad}); err == nil || !strings.HasPrefix(err.Error(), "invalid brand") {
			t.Fatalf("%q: %v", bad, err)
		}
	}
	docs := sampleDocs()
	four := int64(4)
	docs[0].BrandID, docs[0].BrandName = &four, "Kuantum K"
	report, err := buildSummary(Header{Notes: []string{}}, GroupBrand, docs, nil, converter{view: ViewLocal, local: "CRC"})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]SummaryGroup{}
	for _, g := range report.Blocks[0].Groups {
		got[g.Key] = g
	}
	all, err := buildSummary(Header{Notes: []string{}}, GroupMonth, docs, nil, converter{view: ViewLocal, local: "CRC"})
	if err != nil {
		t.Fatal(err)
	}
	counted := 0
	for _, g := range all.Blocks[0].Groups {
		counted += g.Count
	}
	if got["4"].Label != "Kuantum K" || got["4"].Count != 1 || got["COMPANY"].Count != counted-1 || len(got) != 2 {
		t.Fatalf("brand groups: %+v", report.Blocks[0].Groups)
	}
}
