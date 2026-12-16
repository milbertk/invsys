package blinvoiceissued

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/milbertk/invsys/bussunessLedger/blinvoiceplan"
	"github.com/milbertk/invsys/dataBasesLedger/invoiceissued"
)

func TestSendingWaits(t *testing.T) {
	checks := map[time.Duration]time.Duration{
		0: 10 * time.Second, 59 * time.Second: 10 * time.Second, 2 * time.Minute: 30 * time.Second,
		10 * time.Minute: 2 * time.Minute, time.Hour: 10 * time.Minute, 5 * time.Hour: time.Hour,
	}
	for since, want := range checks {
		if got := checkWait(since); got != want {
			t.Errorf("checkWait(%s) = %s, want %s", since, got, want)
		}
	}
	sends := []time.Duration{time.Minute, time.Minute, 2 * time.Minute, 5 * time.Minute, 10 * time.Minute, 30 * time.Minute, time.Hour, time.Hour}
	for attempts, want := range sends {
		if got := sendRetryWait(attempts); got != want {
			t.Errorf("sendRetryWait(%d) = %s, want %s", attempts, got, want)
		}
	}
}

func TestCleanEmails(t *testing.T) {
	got, err := cleanEmails([]string{" ana@example.com, pagos@example.co.cr; ANA@example.com "})
	if err != nil || strings.Join(got, "|") != "ana@example.com|pagos@example.co.cr" {
		t.Fatalf("got %v %v", got, err)
	}
	for _, bad := range []string{"ana", "ana@", "Ana <ana@example.com>", "ana@localhost", "a@b.c\r\nBcc: x@y.z"} {
		if _, err := cleanEmails([]string{bad}); err == nil {
			t.Errorf("%q must be refused", bad)
		}
	}
	if _, err := cleanEmails([]string{"a@x.com,b@x.com,c@x.com,d@x.com,e@x.com,f@x.com"}); err == nil {
		t.Error("more than 5 addresses must be refused")
	}
	if got, err := cleanEmails([]string{""}); err != nil || len(got) != 0 {
		t.Fatalf("empty: %v %v", got, err)
	}
}

func docWithParties(t *testing.T, counterpart *party) *invoiceissued.IssuedDocumentS {
	t.Helper()
	raw, _ := json.Marshal(partiesView{
		Company:     party{Name: "Empresa Legal SA", CommercialName: "Cafe Aleph", Emails: []string{"ventas@aleph.cr"}},
		Counterpart: counterpart,
	})
	key := "50603122600310112345600100001010000000001100000001"
	return &invoiceissued.IssuedDocumentS{
		Electronic: true, DocumentKey: &key, DocumentType: TypeInvoice, Consecutive: "00100001010000000001",
		Parties: raw, Currency: "CRC", Total: "113000.00000", HaciendaStatus: invoiceissued.HaciendaAccepted,
		IssuedAt: time.Date(2026, 12, 3, 16, 0, 0, 0, time.UTC),
	}
}

func TestDocumentEmailsAndActions(t *testing.T) {
	doc := docWithParties(t, &party{Name: "Cliente", Emails: []string{"cliente@example.com", "malo", "CLIENTE@example.com"}})
	other := "factura@example.com"
	doc.ReceiverEmail = &other
	if got := documentEmails(doc); strings.Join(got, "|") != "cliente@example.com|factura@example.com" {
		t.Fatalf("documentEmails = %v", got)
	}
	a := sendingActions(doc)
	if a == nil || a.CanSend || a.CanCheck || !a.CanEmail || a.Waiting {
		t.Fatalf("accepted: %+v", a)
	}
	doc.HaciendaStatus = invoiceissued.HaciendaNotSent
	if a := sendingActions(doc); !a.CanSend || a.CanCheck || a.CanEmail {
		t.Fatalf("not sent: %+v", a)
	}
	doc.HaciendaStatus = invoiceissued.HaciendaError
	if a := sendingActions(doc); !a.CanSend || a.CanCheck {
		t.Fatalf("error before sending: %+v", a)
	}
	now := time.Now()
	doc.SentAt = &now
	if a := sendingActions(doc); !a.CanSend || !a.CanCheck {
		t.Fatalf("error after sending: %+v", a)
	}
	doc.HaciendaStatus = invoiceissued.HaciendaProcessing
	doc.NextAttemptAt = &now
	if a := sendingActions(doc); a.CanSend || !a.CanCheck || !a.Waiting || !a.Automatic {
		t.Fatalf("processing: %+v", a)
	}
	doc.Electronic = false
	if sendingActions(doc) != nil {
		t.Fatal("internal documents have no sending")
	}
}

func TestBuildDocumentEmail(t *testing.T) {
	doc := docWithParties(t, &party{Name: "Cliente", Emails: []string{"cliente@example.com"}})
	name := "Ana Pérez"
	doc.ReceiverName = &name
	view := &DocumentView{IssuedDocumentS: *doc, DocumentName: "Factura electrónica"}
	files := []blinvoiceplan.Attachment{{FileName: "clave.pdf"}, {FileName: "clave.xml"}, {FileName: "clave_respuesta.xml"}}
	e := buildDocumentEmail(view, []string{"cliente@example.com"}, files)
	if e.FromName != "Cafe Aleph" || e.ReplyTo != "ventas@aleph.cr" || len(e.Attachments) != 3 ||
		e.Subject != "Factura electrónica 00100001010000000001 - Cafe Aleph" {
		t.Fatalf("email = %+v", e)
	}
	for _, part := range []string{"Estimado(a) Ana Pérez:", "emitida por Cafe Aleph el 03/12/2026", "Total: CRC 113", "  - clave_respuesta.xml", "Estado en Hacienda: Aceptado", "\n--\nPowered by Aleph Invoicing"} {
		if !strings.Contains(e.Body, part) {
			t.Errorf("body must contain %q:\n%s", part, e.Body)
		}
	}
}

func TestLockDocument(t *testing.T) {
	unlock, ok := lockDocument(42)
	if !ok {
		t.Fatal("first lock must work")
	}
	if _, ok := lockDocument(42); ok {
		t.Fatal("a busy document can not be locked twice")
	}
	if other, ok := lockDocument(43); !ok {
		t.Fatal("another document is free")
	} else {
		other()
	}
	unlock()
	again, ok := lockDocument(42)
	if !ok {
		t.Fatal("free again after unlock")
	}
	again()
	if len(busy) != 0 {
		t.Fatalf("the busy set must be empty, has %d", len(busy))
	}
}
