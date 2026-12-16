package blinvoiceissued

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/milbertk/invsys/bussunessLedger/blinvoicebrand"
	"github.com/milbertk/invsys/bussunessLedger/blinvoiceplan"
)

// invsys #44: the Brand filter of the documents.
func TestParseBrand(t *testing.T) {
	if id, none, err := ParseBrand(""); id != nil || none || err != nil {
		t.Fatalf("empty: %v %v %v", id, none, err)
	}
	if id, none, err := ParseBrand("company"); id != nil || !none || err != nil {
		t.Fatalf("COMPANY: %v %v %v", id, none, err)
	}
	if id, none, err := ParseBrand(" 7 "); id == nil || *id != 7 || none || err != nil {
		t.Fatalf("7: %v %v %v", id, none, err)
	}
	for _, bad := range []string{"0", "-2", "abc", "1.5"} {
		if _, _, err := ParseBrand(bad); err == nil {
			t.Errorf("%q must be refused", bad)
		}
	}
}

// withBrand puts a brand snapshot in the parties of a document.
func withBrand(t *testing.T, raw json.RawMessage, brand *blinvoicebrand.Snapshot) json.RawMessage {
	t.Helper()
	var view partiesView
	if err := json.Unmarshal(raw, &view); err != nil {
		t.Fatal(err)
	}
	view.Brand = brand
	view.Company.CommercialName = brand.Name
	out, _ := json.Marshal(view)
	return out
}

// The e-mail goes from the brand and its answers go to the brand e-mail; the
// PDF shows the brand name, phone and e-mail; the list shows its name.
func TestBrandOnEmailPDFAndList(t *testing.T) {
	doc := docWithParties(t, &party{Name: "Cliente", Emails: []string{"cliente@example.com"}})
	if brandNameOf(doc.Parties) != "" {
		t.Fatalf("no brand: the company itself")
	}
	doc.Parties = withBrand(t, doc.Parties, &blinvoicebrand.Snapshot{BrandID: 2, Name: "Kuantum K", Email: "hola@kuantum.cr", Phone: "22334455"})
	if brandNameOf(doc.Parties) != "Kuantum K" {
		t.Fatalf("brand name = %q", brandNameOf(doc.Parties))
	}
	view := &DocumentView{IssuedDocumentS: *doc, DocumentName: "Factura electrónica"}
	e := buildDocumentEmail(view, []string{"cliente@example.com"}, []blinvoiceplan.Attachment{{FileName: "clave.pdf"}})
	if e.FromName != "Kuantum K" || e.ReplyTo != "hola@kuantum.cr" || !strings.Contains(e.Subject, "Kuantum K") ||
		!strings.Contains(e.Body, "emitida por Kuantum K") {
		t.Fatalf("email = %+v", e)
	}
	data, err := buildPDF(view, nil)
	if err != nil {
		t.Fatal(err)
	}
	text := pdfText(t, data)
	// #54: the brand first and the legal name at the end ("Una marca de ...").
	for _, part := range []string{"(Kuantum K)", "Tel. 22334455", "hola@kuantum.cr", "(Una marca de Empresa Legal SA)"} {
		if !strings.Contains(text, part) {
			t.Errorf("the PDF must show %q", part)
		}
	}
	if strings.Contains(text, "ventas@aleph.cr") {
		t.Errorf("the PDF shows the brand e-mail, not the company's")
	}
}

// invsys #47: the activity of the brand replaces the company default; an
// electronic document needs its 6 characters (no brand name in the error).
func TestUseBrandActivity(t *testing.T) {
	newPrepared := func(electronic bool, code string) *prepared {
		return &prepared{
			Electronic: electronic,
			Company:    &companyData{Party: party{Activity: "6209.0"}},
			Brand:      &blinvoicebrand.Snapshot{Name: "Kuantum K", ActivityCode: code},
		}
	}
	p := newPrepared(true, "4791.0")
	if err := p.useBrandActivity(); err != nil || p.Company.Party.Activity != "4791.0" {
		t.Fatalf("own activity: %v %q", err, p.Company.Party.Activity)
	}
	p = newPrepared(true, "")
	if err := p.useBrandActivity(); err != nil || p.Company.Party.Activity != "6209.0" {
		t.Fatalf("company default: %v %q", err, p.Company.Party.Activity)
	}
	p = newPrepared(true, "4791")
	err := p.useBrandActivity()
	if err == nil || !errors.Is(err, ErrSetupIncomplete) || !strings.Contains(err.Error(), "6 characters") || strings.Contains(err.Error(), "Kuantum") {
		t.Fatalf("4 characters, electronic: %v", err)
	}
	if p.Company.Party.Activity != "6209.0" {
		t.Fatalf("the default must stay when refused: %q", p.Company.Party.Activity)
	}
	p = newPrepared(false, "4791")
	if err := p.useBrandActivity(); err != nil || p.Company.Party.Activity != "4791" {
		t.Fatalf("not electronic: %v %q", err, p.Company.Party.Activity)
	}
	p = &prepared{Electronic: true, Company: &companyData{Party: party{Activity: "6209.0"}}}
	if err := p.useBrandActivity(); err != nil || p.Company.Party.Activity != "6209.0" {
		t.Fatalf("no brand: %v", err)
	}
}
