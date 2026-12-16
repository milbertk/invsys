package blinvoicecustomer

import (
	"strings"
	"testing"
	"time"

	"github.com/milbertk/invsys/dataBasesLedger/invoicecustomer"
)

func TestNormalizeExoneration(t *testing.T) {
	now := time.Date(2026, 12, 7, 18, 0, 0, 0, time.UTC)
	rate := func(v float64) *float64 { return &v }
	n := func(v int) *int { return &v }
	ok := ExonerationInput{DocumentType: "03", DocumentNumber: " AL-001-2026 ", Article: n(45), Clause: n(2), Institution: "01",
		IssuedAt: "2026-01-15", ExpiresOn: "2027-01-14", ExoneratedRate: rate(13)}
	e, err := NormalizeExoneration(ok, now)
	if err != nil || e.DocumentNumber != "AL-001-2026" || e.ExoneratedRate != "13.00" || e.Status != "ACTIVE" ||
		e.IssuedAt.Format("2006-01-02") != "2026-01-15" || e.ExpiresOn == nil {
		t.Fatalf("ok: %+v %v", e, err)
	}
	cases := map[string]func(*ExonerationInput){
		"type":          func(i *ExonerationInput) { i.DocumentType = "12" },
		"type 99":       func(i *ExonerationInput) { i.DocumentType = "99" },
		"number":        func(i *ExonerationInput) { i.DocumentNumber = "A1" },
		"article":       func(i *ExonerationInput) { i.Article = n(1000000) },
		"institution":   func(i *ExonerationInput) { i.Institution = "13" },
		"institution99": func(i *ExonerationInput) { i.Institution = "99"; i.InstitutionOther = "abc" },
		"no date":       func(i *ExonerationInput) { i.IssuedAt = "" },
		"future":        func(i *ExonerationInput) { i.IssuedAt = "2026-12-08" },
		"expiry":        func(i *ExonerationInput) { i.ExpiresOn = "2025-01-01" },
		"rate 0":        func(i *ExonerationInput) { i.ExoneratedRate = rate(0) },
		"rate 14":       func(i *ExonerationInput) { i.ExoneratedRate = rate(14) },
		"no rate":       func(i *ExonerationInput) { i.ExoneratedRate = nil },
		"status":        func(i *ExonerationInput) { i.Status = "OLD" },
	}
	for name, change := range cases {
		input := ok
		change(&input)
		if _, err := NormalizeExoneration(input, now); err == nil || !strings.HasPrefix(err.Error(), "invalid exoneration") {
			t.Errorf("%s: %v", name, err)
		}
	}
	other := ok
	other.DocumentType, other.DocumentTypeOther, other.Institution, other.InstitutionOther = "99", "Convenio especial", "99", "Municipalidad de San José"
	if e, err := NormalizeExoneration(other, now); err != nil || *e.DocumentTypeOther != "Convenio especial" || *e.InstitutionOther == "" {
		t.Errorf("99: %v", err)
	}
}

func TestExonerationUsable(t *testing.T) {
	cr := time.FixedZone("CST", -6*3600)
	day := func(y, m, d int) time.Time { return time.Date(y, time.Month(m), d, 0, 0, 0, 0, cr) }
	expires := day(2026, 12, 7)
	e := invoicecustomer.CustomerExonerationS{Status: "ACTIVE", IssuedAt: day(2026, 1, 1), ExpiresOn: &expires}
	if !ExonerationUsable(e, time.Date(2026, 12, 8, 5, 59, 0, 0, time.UTC)) { // still the 7th in Costa Rica
		t.Error("the last day is usable")
	}
	if ExonerationUsable(e, time.Date(2026, 12, 8, 6, 0, 0, 0, time.UTC)) {
		t.Error("expired the next day")
	}
	e.ExpiresOn = nil
	if !ExonerationUsable(e, time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Error("no expiry")
	}
	e.Status = "INACTIVE"
	if ExonerationUsable(e, time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)) {
		t.Error("inactive")
	}
}
