package blinvoiceplan

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/milbertk/invsys/dataBasesLedger/invoiceplan"
)

func intPtr(v int) *int           { return &v }
func floatPtr(v float64) *float64 { return &v }

func TestInvoiceTypeFor(t *testing.T) {
	cases := []struct {
		country  string
		hacienda bool
		want     string
	}{
		{"CR", true, invoiceplan.InvoiceTypeElectronic},
		{" cr ", true, invoiceplan.InvoiceTypeElectronic},
		{"CR", false, invoiceplan.InvoiceTypeSimple},
		{"US", false, invoiceplan.InvoiceTypeSimple},
		{"US", true, invoiceplan.InvoiceTypeSimple},
	}
	for _, c := range cases {
		if got := InvoiceTypeFor(c.country, c.hacienda); got != c.want {
			t.Fatalf("InvoiceTypeFor(%q, %v) = %s, want %s", c.country, c.hacienda, got, c.want)
		}
	}
}

func validContact() ContactInput {
	return ContactInput{
		PlanCode:     " ele_basic ",
		ContactName:  "  Ana   Mora ",
		ContactEmail: " Ana@Example.COM ",
		ContactPhone: "+506 8888-8888",
		Language:     "en-US",
	}
}

func TestNormalizeContactOK(t *testing.T) {
	got, err := NormalizeContact(validContact(), true)
	if err != nil {
		t.Fatal(err)
	}
	if got.PlanCode != "ELE_BASIC" || got.ContactName != "Ana Mora" || got.ContactEmail != "ana@example.com" ||
		got.PreferredContact != "email" || got.Language != "en" {
		t.Fatalf("unexpected %+v", got)
	}
	// API request: no plan code needed, it is dropped
	api, err := NormalizeContact(ContactInput{PlanCode: "X", ContactName: "Ana", ContactEmail: "a@b.co"}, false)
	if err != nil || api.PlanCode != "" || api.Language != "es" {
		t.Fatalf("api = %+v %v", api, err)
	}
}

func TestNormalizeContactErrors(t *testing.T) {
	cases := map[string]func(*ContactInput){
		"planCode is required":     func(c *ContactInput) { c.PlanCode = "" },
		"invalid planCode":         func(c *ContactInput) { c.PlanCode = "bad code!" },
		"contactName is required":  func(c *ContactInput) { c.ContactName = "  " },
		"contactEmail is required": func(c *ContactInput) { c.ContactEmail = "" },
		"invalid contactEmail":     func(c *ContactInput) { c.ContactEmail = "ana@example" },
		"invalid contactEmail ":    func(c *ContactInput) { c.ContactEmail = "a@b.com\r\nBcc: x@y.com" },
		"invalid contactPhone":     func(c *ContactInput) { c.ContactPhone = "123" },
		"invalid preferredContact": func(c *ContactInput) { c.PreferredContact = "fax" },
		"contactPhone is required": func(c *ContactInput) { c.ContactPhone = ""; c.PreferredContact = "whatsapp" },
		"invalid message":          func(c *ContactInput) { c.Message = strings.Repeat("a", 1001) },
		"invalid contactName":      func(c *ContactInput) { c.ContactName = strings.Repeat("n", 151) },
	}
	for want, change := range cases {
		in := validContact()
		change(&in)
		_, err := NormalizeContact(in, true)
		if err == nil || !strings.Contains(err.Error(), strings.TrimSpace(want)) {
			t.Fatalf("%q: got %v", want, err)
		}
	}
}

func TestCheckPlanChoice(t *testing.T) {
	today := time.Date(2026, 11, 24, 0, 0, 0, 0, time.UTC)
	basic := &invoiceplan.PlanS{PlanCode: "ELE_BASIC", InvoiceType: "ELECTRONIC", Active: true}
	trial := &invoiceplan.PlanS{PlanCode: "ELE_TRIAL", InvoiceType: "ELECTRONIC", Active: true, IsTrial: true, TrialDays: intPtr(30)}
	hidden := &invoiceplan.PlanS{PlanCode: "ELE_OLD", InvoiceType: "ELECTRONIC", Active: false}
	past := today.AddDate(0, 0, -1)

	if err := CheckPlanChoice(basic, "ELECTRONIC", nil, nil, false, today); err != nil {
		t.Fatalf("ok case: %v", err)
	}
	checks := []struct {
		name    string
		plan    *invoiceplan.PlanS
		typ     string
		current *invoiceplan.CompanyPlanS
		pending *invoiceplan.CompanyPlanS
		trial   bool
		want    error
	}{
		{"nil", nil, "ELECTRONIC", nil, nil, false, ErrPlanNotFound},
		{"hidden", hidden, "ELECTRONIC", nil, nil, false, ErrPlanNotFound},
		{"type", basic, "SIMPLE", nil, nil, false, ErrPlanWrongType},
		{"pending", basic, "ELECTRONIC", nil, &invoiceplan.CompanyPlanS{PlanCode: "ELE_TRIAL"}, false, ErrPlanPending},
		{"same", basic, "ELECTRONIC", &invoiceplan.CompanyPlanS{PlanCode: "ELE_BASIC"}, nil, false, ErrPlanAlreadyActive},
		{"trial", trial, "ELECTRONIC", nil, nil, true, ErrTrialUsed},
	}
	for _, c := range checks {
		if err := CheckPlanChoice(c.plan, c.typ, c.current, c.pending, c.trial, today); !errors.Is(err, c.want) {
			t.Fatalf("%s: got %v, want %v", c.name, err, c.want)
		}
	}
	// The same plan again is allowed once it ended.
	ended := &invoiceplan.CompanyPlanS{PlanCode: "ELE_BASIC", EndsAt: &past}
	if err := CheckPlanChoice(basic, "ELECTRONIC", ended, nil, false, today); err != nil {
		t.Fatalf("ended plan: %v", err)
	}
}

func TestPlanTexts(t *testing.T) {
	trial := &invoiceplan.PlanS{Price: 0, Currency: "USD", DocumentsLimit: intPtr(5), LimitPeriod: "TOTAL", TrialDays: intPtr(30), BillingType: "PREPAID"}
	basic := &invoiceplan.PlanS{Price: 10, Currency: "USD", DocumentsLimit: intPtr(25), LimitPeriod: "MONTH", BillingType: "PREPAID"}
	post := &invoiceplan.PlanS{Price: 0, UnitPrice: floatPtr(0.3), Currency: "USD", LimitPeriod: "MONTH", BillingType: "POSTPAID"}

	want := map[string]string{
		PlanPriceText(trial, "en"): "Free",
		PlanPriceText(basic, "es"): "USD 10.00 por mes",
		PlanPriceText(post, "en"):  "USD 0.30 per document (postpaid, contract required)",
		PlanLimitText(trial, "es"): "5 documentos en total, 30 días",
		PlanLimitText(basic, "en"): "25 documents per month",
		PlanLimitText(post, "en"):  "No document limit",
	}
	for got, expected := range want {
		if got != expected {
			t.Fatalf("got %q, want %q", got, expected)
		}
	}
}

func TestEmailConfigProblem(t *testing.T) {
	c := EmailConfig{Port: "587"}
	if p := c.Problem(); !strings.Contains(p, "SMTP_HOST") || !strings.Contains(p, "SALES_EMAIL_TO") || strings.Contains(p, "secret") {
		t.Fatalf("problem = %q", p)
	}
	c = EmailConfig{Host: "mail.x.com", Port: "587", User: "u@x.com", Password: "secret", From: "u@x.com", SalesTo: []string{"sales@x.com"}}
	if p := c.Problem(); p != "" {
		t.Fatalf("problem = %q", p)
	}
	if s := c.Summary(); strings.Contains(s, "secret") || !strings.Contains(s, "sales@x.com") {
		t.Fatalf("summary leaks or misses data: %q", s)
	}
}

func TestEmailsAndMessage(t *testing.T) {
	c := EmailConfig{Host: "mail.x.com", Port: "587", User: "u@x.com", Password: "p", From: "no-reply@x.com", FromName: "AlephK Invoicing", SalesTo: []string{"sales@x.com"}}
	plan := &invoiceplan.PlanS{PlanCode: "ELE_BASIC", InvoiceType: "ELECTRONIC", NameEn: "Basic", NameEs: "Básico", Price: 10, Currency: "USD", DocumentsLimit: intPtr(25), LimitPeriod: "MONTH", BillingType: "PREPAID"}
	code := "ELE_BASIC"
	phone := "+506 8888-8888"
	r := invoiceplan.PlanRequestS{RequestCode: "PLN-20261124-AB12", CompanyID: "c1", RequestType: "PLAN", PlanCode: &code,
		ContactName: "Ana", ContactEmail: "ana@example.com", ContactPhone: &phone, PreferredContact: "whatsapp", Language: "es"}
	user := Requester{Email: "owner@example.com", CompanyName: "Café\r\nBcc: evil@x.com"}

	sales := BuildSalesEmail(c, r, plan, invoiceplan.StatusPending, user)
	if sales.To[0] != "sales@x.com" || sales.ReplyTo != "ana@example.com" || !strings.Contains(sales.Body, "+506 8888-8888") ||
		!strings.Contains(sales.Body, "sql/05_activate_plan.sql") {
		t.Fatalf("sales email: %+v", sales)
	}
	customer := BuildCustomerEmail(c, r, plan, invoiceplan.StatusPending, user)
	if customer.To[0] != "ana@example.com" || customer.ReplyTo != "sales@x.com" || !strings.Contains(customer.Body, "PENDIENTE DE ACTIVACIÓN") {
		t.Fatalf("customer email: %+v", customer)
	}

	raw := string(c.Message(sales, time.Date(2026, 11, 24, 10, 0, 0, 0, time.UTC)))
	head := raw[:strings.Index(raw, "\r\n\r\n")]
	if strings.Contains(head, "\nBcc:") || strings.Contains(head, "evil@x.com\r\n") {
		t.Fatalf("header injection:\n%s", head)
	}
	if !strings.Contains(head, "From: \"AlephK Invoicing\" <no-reply@x.com>") || !strings.Contains(head, "Reply-To: ana@example.com") {
		t.Fatalf("headers:\n%s", head)
	}

	api := r
	api.RequestType = "API"
	api.PlanCode = nil
	api.Language = "en"
	if e := BuildCustomerEmail(c, api, nil, "", user); !strings.Contains(e.Subject, "API access") {
		t.Fatalf("api email: %+v", e)
	}
	if e := BuildSalesEmail(c, api, nil, "", user); !strings.Contains(e.Subject, "API request") {
		t.Fatalf("api sales: %+v", e)
	}
}

func TestPlanEnded(t *testing.T) {
	today := time.Date(2026, 11, 24, 15, 0, 0, 0, time.UTC)
	same := time.Date(2026, 11, 24, 0, 0, 0, 0, time.UTC)
	before := same.AddDate(0, 0, -1)
	if planEnded(nil, today) || planEnded(&same, today) || !planEnded(&before, today) {
		t.Fatal("planEnded")
	}
}

func TestRequestCode(t *testing.T) {
	code := newRequestCode("PLN", time.Date(2026, 11, 24, 0, 0, 0, 0, time.UTC))
	if !strings.HasPrefix(code, "PLN-20261124-") || len(code) != len("PLN-20261124-AB12") {
		t.Fatalf("code = %s", code)
	}
}
