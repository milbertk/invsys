package blinvoicereceived

import (
	"testing"

	"github.com/milbertk/invsys/dataBasesLedger/invoicereceived"
)

func fp(v float64) *float64 { return &v }

func TestCreditOf(t *testing.T) {
	amount, tax := toUnits(1000), toUnits(130)
	cases := []struct {
		condition       string
		percent         *float64
		credit, expense float64
		wantErr         bool
	}{
		{"01", nil, 130, 1000, false},
		{"03", nil, 130, 1000, false},
		{"04", nil, 0, 1130, false},
		{"02", fp(50), 65, 1065, false},
		{"05", fp(80), 104, 1026, false},
		{"05", fp(0), 0, 1130, false},
		{"02", fp(100), 130, 1000, false},
		{"02", nil, 0, 0, true},
		{"05", nil, 0, 0, true},
		{"02", fp(101), 0, 0, true},
		{"05", fp(-1), 0, 0, true},
		{"06", nil, 0, 0, true},
		{"01", fp(50), 130, 1000, false}, // the percent is ignored for 01
	}
	for _, c := range cases {
		got, err := creditOf(c.condition, amount, tax, c.percent)
		if c.wantErr {
			if err == nil {
				t.Errorf("%s %v: want an error", c.condition, c.percent)
			}
			continue
		}
		if err != nil {
			t.Fatalf("%s: %v", c.condition, err)
		}
		if got.CreditUnits != toUnits(c.credit) || got.ExpenseUnits != toUnits(c.expense) {
			t.Errorf("%s %v: credit %s expense %s, want %.2f %.2f", c.condition, c.percent,
				money(got.CreditUnits), money(got.ExpenseUnits), c.credit, c.expense)
		}
		if conditionNeedsPercent(c.condition) != (got.PercentUnits != nil) {
			t.Errorf("%s: percent kept = %v", c.condition, got.PercentUnits != nil)
		}
	}
	// Rounding: 33.33333 % of 0.10 tax.
	got, _ := creditOf("02", toUnits(1), toUnits(0.1), fp(33.33333))
	if got.CreditUnits != 3333 || got.ExpenseUnits != toUnits(1.1)-3333 {
		t.Errorf("rounding: %d %d", got.CreditUnits, got.ExpenseUnits)
	}
}

func TestAcceptedUnits(t *testing.T) {
	total, tax := 1130.0, 130.0
	doc := &invoicereceived.ReceivedDocumentS{Total: &total, TotalTax: &tax}
	a, x, ok := acceptedUnits("05", doc, nil, nil)
	if !ok || a != toUnits(1000) || x != toUnits(130) {
		t.Errorf("05: %d %d %v", a, x, ok)
	}
	at, tt := "500.25000", "65.03250"
	a, x, ok = acceptedUnits("06", doc, &at, &tt)
	if !ok || a != 50025000 || x != 6503250 {
		t.Errorf("06: %d %d %v", a, x, ok)
	}
	if _, _, ok := acceptedUnits("07", doc, nil, nil); ok {
		t.Error("07 has no amounts")
	}
	if _, _, ok := acceptedUnits("05", &invoicereceived.ReceivedDocumentS{}, nil, nil); ok {
		t.Error("05 without total")
	}
	if parseUnits("-1.5") != -150000 || parseUnits("0") != 0 || parseUnits("12.3") != 1230000 {
		t.Error("parseUnits")
	}
}
