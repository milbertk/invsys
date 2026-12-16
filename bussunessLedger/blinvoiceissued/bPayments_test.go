package blinvoiceissued

import (
	"strings"
	"testing"

	"github.com/milbertk/invsys/bussunessLedger/blinvoicecashregister"
	"github.com/milbertk/invsys/dataBasesLedger/invoiceissued"
)

// invsys #27 (2026-12-05): up to 4 payment methods per document.

func TestReadPayments(t *testing.T) {
	// Nothing typed: cash, except on credit.
	p, err := readPayments(nil, "", "", "01")
	if err != nil || len(p) != 1 || p[0].Method != "01" || p[0].AmountTyped {
		t.Fatalf("default cash: %v %+v", err, p)
	}
	if p, err := readPayments(nil, "", "", "02"); err != nil || p != nil {
		t.Fatalf("credit without payment: %v %+v", err, p)
	}
	// The old single field still works.
	if p, err := readPayments(nil, "06", "", "01"); err != nil || p[0].Method != "06" {
		t.Fatalf("single method: %v %+v", err, p)
	}
	p, err = readPayments([]PaymentInput{
		{Method: "01", Amount: "5000", CashReceived: "10000"},
		{Method: "99", MethodOther: "  Vale   de regalo ", Amount: "2500.5"},
	}, "04", "", "01")
	if err != nil || len(p) != 2 || p[0].CashReceived != 1000000000 || p[1].Other != "Vale de regalo" || p[1].Amount != 250050000 {
		t.Fatalf("two payments: %v %+v", err, p)
	}
	for _, bad := range [][]PaymentInput{
		{{Method: "08"}},
		{{Method: "99", MethodOther: "ab"}},
		{{Method: "02", CashReceived: "100"}},
		{{Method: "01", Amount: "-1"}},
		{{Method: "01"}, {Method: "02"}, {Method: "03"}, {Method: "04"}, {Method: "06"}},
	} {
		if _, err := readPayments(bad, "", "", "01"); err == nil || !strings.HasPrefix(err.Error(), "invalid") {
			t.Fatalf("must be refused: %+v (%v)", bad, err)
		}
	}
}

func TestResolvePayments(t *testing.T) {
	total := int64(1250000000) // 12 500
	one, err := resolvePayments([]paymentData{{Method: "02"}}, total)
	if err != nil || one[0].Amount != total {
		t.Fatalf("one payment = the total: %v %+v", err, one)
	}
	if _, err := resolvePayments([]paymentData{{Method: "02", Amount: 100, AmountTyped: true}}, total); err == nil || !strings.Contains(err.Error(), "must be the total") {
		t.Fatalf("one payment with another amount must be refused: %v", err)
	}
	two, err := resolvePayments([]paymentData{
		{Method: "01", Amount: 500000000, AmountTyped: true, CashReceived: 1000000000},
		{Method: "02", Amount: 750000000, AmountTyped: true},
	}, total)
	if err != nil || two[0].Change != 500000000 || two[1].Change != 0 {
		t.Fatalf("cash 5 000 (received 10 000, change 5 000) + card 7 500: %v %+v", err, two)
	}
	// One empty payment = the rest.
	rest, err := resolvePayments([]paymentData{{Method: "01", Amount: 500000000, AmountTyped: true}, {Method: "02"}}, total)
	if err != nil || rest[1].Amount != 750000000 {
		t.Fatalf("the empty payment is the rest: %v %+v", err, rest)
	}
	if _, err := resolvePayments([]paymentData{{Method: "01"}, {Method: "02"}}, total); err == nil || !strings.Contains(err.Error(), "one can be empty") {
		t.Fatalf("two empty payments: %v", err)
	}
	if _, err := resolvePayments([]paymentData{{Method: "01", Amount: total, AmountTyped: true}, {Method: "02"}}, total); err == nil || !strings.Contains(err.Error(), "already cover") {
		t.Fatalf("nothing left for the empty one: %v", err)
	}
	if _, err := resolvePayments([]paymentData{{Method: "01", Amount: 500000000, AmountTyped: true}, {Method: "02", Amount: 700000000, AmountTyped: true}}, total); err == nil ||
		!strings.Contains(err.Error(), "add up to 12000.00000") {
		t.Fatalf("the sum must be the total: %v", err)
	}
	// Up to 0.01 of difference (screen rounding): the last payment takes it.
	round, err := resolvePayments([]paymentData{{Method: "01", Amount: 500000000, AmountTyped: true}, {Method: "02", Amount: 750000500, AmountTyped: true}}, total)
	if err != nil || round[1].Amount != 750000000 {
		t.Fatalf("rounding of 0.005 goes to the last payment: %v %+v", err, round)
	}
	if one, err := resolvePayments([]paymentData{{Method: "02", Amount: total + 999, AmountTyped: true}}, total); err != nil || one[0].Amount != total {
		t.Fatalf("one payment with 0.00999 of rounding: %v %+v", err, one)
	}
	if _, err := resolvePayments([]paymentData{{Method: "01", Amount: 0, AmountTyped: true}, {Method: "02"}}, total); err == nil || !strings.Contains(err.Error(), "more than 0") {
		t.Fatalf("a typed 0 with several payments: %v", err)
	}
	if _, err := resolvePayments([]paymentData{{Method: "01", CashReceived: 100}}, total); err == nil || !strings.Contains(err.Error(), "less than") {
		t.Fatalf("received less than the amount: %v", err)
	}
	if p, err := resolvePayments(nil, total); err != nil || p != nil {
		t.Fatalf("no payments: %v %+v", err, p)
	}
}

func TestScalePayments(t *testing.T) {
	other := "Vale"
	original := []invoiceissued.IssuedPaymentS{
		{PaymentNumber: 1, PaymentMethod: "01", Amount: "3000.00000"},
		{PaymentNumber: 2, PaymentMethod: "02", Amount: "6000.00000"},
		{PaymentNumber: 3, PaymentMethod: "99", PaymentMethodOther: &other, Amount: "1000.00000"},
	}
	// The whole document: the same payments.
	p, err := scalePayments(original, 1000000000, 1000000000)
	if err != nil || len(p) != 3 || p[0].Amount != 300000000 || p[1].Amount != 600000000 || p[2].Amount != 100000000 || p[2].Other != "Vale" {
		t.Fatalf("whole: %v %+v", err, p)
	}
	// A third of it: in proportion, the last one takes the rounding.
	p, err = scalePayments(original, 1000000000, 333333333)
	sum := int64(0)
	for _, x := range p {
		sum += x.Amount
	}
	if err != nil || sum != 333333333 || p[0].Amount != 100000000 {
		t.Fatalf("a third: %v %+v (sum %d)", err, p, sum)
	}
	if _, err := resolvePayments(p, 333333333); err != nil {
		t.Fatalf("scaled payments add up: %v", err)
	}
	// One payment: all of the note.
	if p, _ := scalePayments(original[:1], 300000000, 12345); len(p) != 1 || p[0].Amount != 12345 {
		t.Fatalf("one payment: %+v", p)
	}
	if p, _ := scalePayments(nil, 1, 1); p != nil {
		t.Fatalf("no payments: %+v", p)
	}
	rows := dbPayments([]paymentData{{Method: "01", Amount: 500000000, CashReceived: 1000000000, Change: 500000000}, {Method: "99", Other: "Vale", Amount: 1}})
	if rows[0].PaymentNumber != 1 || string(*rows[0].ChangeGiven) != "5000.00000" || rows[1].PaymentMethodOther == nil || rows[1].CashReceived != nil {
		t.Fatalf("rows: %+v", rows)
	}
}

// invsys #28: the point of sale channel.
func TestPosChannel(t *testing.T) {
	if !IsPosSale(IssueInput{Channel: "pos", DocumentType: "04"}) || IsPosSale(IssueInput{Channel: "POS", DocumentType: "03"}) ||
		IsPosSale(IssueInput{DocumentType: "04"}) {
		t.Fatal("IsPosSale: tickets / invoices of the POS channel only")
	}
	p := &prepared{Type: "04"}
	if err := p.setChannel(IssueInput{Channel: "POS"}); err != ErrPosShiftRequired {
		t.Fatalf("without the open shift: %v", err)
	}
	shift := int64(3)
	p.Register = &blinvoicecashregister.RegisterChoice{RegisterID: 1, ShiftID: &shift}
	if err := p.setChannel(IssueInput{Channel: "POS", ReceiptEmail: " Ana@Correo.cr "}); err != nil || p.ReceiptEmail != "ana@correo.cr" {
		t.Fatalf("with the shift: %v %q", err, p.ReceiptEmail)
	}
	if err := p.setChannel(IssueInput{Channel: "POS", ReceiptEmail: "nope"}); err == nil {
		t.Fatal("a bad e-mail must be refused")
	}
	if err := (&prepared{Type: "03", Register: p.Register}).setChannel(IssueInput{Channel: "POS"}); err == nil || !strings.Contains(err.Error(), "tickets and invoices") {
		t.Fatalf("a credit note at the POS: %v", err)
	}
	if err := p.setChannel(IssueInput{Channel: "WEB"}); err == nil {
		t.Fatal("unknown channel must be refused")
	}
}
