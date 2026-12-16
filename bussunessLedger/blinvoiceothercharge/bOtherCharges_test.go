package blinvoiceothercharge

import (
	"strings"
	"testing"

	"github.com/milbertk/invsys/bussunessLedger/blinvoicecompany"
)

// The tests use the 11 types of sql/08 (see bChargeTypes_test.go).

// invsys #11 (2026-11-27): other charges rules.

const (
	modeHacienda = blinvoicecompany.BillingModeHacienda
	modeSimple   = blinvoicecompany.BillingModeNoElectronic
)

func num(v float64) *float64 { return &v }

func TestNormalizeChargeHacienda(t *testing.T) {
	// 06 is always 10% (whatever is sent).
	c, err := NormalizeCharge(ChargeInput{ChargeType: "6", Name: "  Impuesto de  servicio ", Calculation: "AMOUNT", Amount: num(500)}, modeHacienda)
	if err != nil || c.ChargeType != "06" || c.Calculation != "PERCENTAGE" || c.Percentage != 10 || c.Amount != 0 || c.Name != "Impuesto de servicio" {
		t.Fatalf("service charge: %v %+v", err, c)
	}

	// 99 needs the type name; 02 drops it.
	c, err = NormalizeCharge(ChargeInput{ChargeType: "99", OtherTypeName: "Envío a domicilio", Name: "Envío", Calculation: "amount", Amount: num(1500.123456)}, modeHacienda)
	if err != nil || *c.OtherTypeName != "Envío a domicilio" || c.Amount != 1500.12346 || c.Currency != "CRC" {
		t.Fatalf("type 99: %v %+v", err, c)
	}
	c, err = NormalizeCharge(ChargeInput{ChargeType: "02", OtherTypeName: "ignored", Name: "Timbre Cruz Roja", Percentage: num(1)}, modeHacienda)
	if err != nil || c.OtherTypeName != nil {
		t.Fatalf("type 02 must drop the type name: %v %+v", err, c)
	}

	// 04 needs the third party; other types drop it.
	third := ChargeInput{ChargeType: "04", Name: "Cobro de un tercero", Calculation: "AMOUNT", Amount: num(0),
		ThirdPartyIDType: "2", ThirdPartyIDNumber: "3-101-123456", ThirdPartyName: "Transportes Unidos S.A."}
	c, err = NormalizeCharge(third, modeHacienda)
	if err != nil || *c.ThirdPartyIDType != "02" || *c.ThirdPartyIDNumber != "3101123456" || *c.ThirdPartyName != "Transportes Unidos S.A." {
		t.Fatalf("type 04: %v %+v", err, c)
	}
	third.ChargeType = "05"
	if c, err := NormalizeCharge(third, modeHacienda); err != nil || c.ThirdPartyIDNumber != nil {
		t.Fatalf("type 05 must drop the third party: %v %+v", err, c)
	}

	cases := map[string]ChargeInput{
		"chargeType must be one of":   {ChargeType: "11", Name: "X", Percentage: num(1)},
		"name is required":            {ChargeType: "02", Name: "  ", Percentage: num(1)},
		"up to 160":                   {ChargeType: "02", Name: strings.Repeat("a", 161), Percentage: num(1)},
		"type name (5 to 100":         {ChargeType: "99", Name: "Envío", Percentage: num(1)},
		"type name must have 5 to":    {ChargeType: "99", OtherTypeName: "Env", Name: "Envío", Percentage: num(1)},
		"more than 0 and up to 100":   {ChargeType: "02", Name: "X", Percentage: num(0)},
		"percentage must be":          {ChargeType: "02", Name: "X", Percentage: num(101)},
		"the amount must be":          {ChargeType: "02", Name: "X", Calculation: "AMOUNT", Amount: num(-1)},
		"calculation must be":         {ChargeType: "02", Name: "X", Calculation: "FIXED", Amount: num(1)},
		"currency must be":            {ChargeType: "02", Name: "X", Calculation: "AMOUNT", Amount: num(1), Currency: "EUR"},
		"needs the ID and the name":   {ChargeType: "04", Name: "Tercero", Calculation: "AMOUNT", Amount: num(1)},
		"write the name of the third": {ChargeType: "04", Name: "Tercero", Calculation: "AMOUNT", Amount: num(1), ThirdPartyIDType: "01", ThirdPartyIDNumber: "112340567"},
		"thirdPartyIdNumber: type 01": {ChargeType: "04", Name: "Tercero", Calculation: "AMOUNT", Amount: num(1), ThirdPartyIDType: "01", ThirdPartyIDNumber: "1123", ThirdPartyName: "Ana Mora Solís"},
		"third party must have 5 to":  {ChargeType: "04", Name: "Tercero", Calculation: "AMOUNT", Amount: num(1), ThirdPartyIDType: "01", ThirdPartyIDNumber: "112340567", ThirdPartyName: "Ana"},
		"status must be":              {ChargeType: "02", Name: "X", Percentage: num(1), Status: "OLD"},
	}
	for want, input := range cases {
		if _, err := NormalizeCharge(input, modeHacienda); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: got %v", want, err)
		}
	}
}

func TestNormalizeChargeSimple(t *testing.T) {
	// No type: saved as 99, no type name needed; a 12% "service" is allowed.
	c, err := NormalizeCharge(ChargeInput{Name: "Servicio", Percentage: num(12)}, modeSimple)
	if err != nil || c.ChargeType != "99" || c.Percentage != 12 || c.OtherTypeName != nil {
		t.Fatalf("simple charge: %v %+v", err, c)
	}
	// A type kept from the Hacienda time is not lost; an unknown one becomes 99.
	if c, _ := NormalizeCharge(ChargeInput{ChargeType: "06", Name: "Servicio", Percentage: num(10)}, modeSimple); c.ChargeType != "06" {
		t.Fatalf("type 06 must be kept: %+v", c)
	}
	if c, _ := NormalizeCharge(ChargeInput{ChargeType: "77", Name: "Servicio", Percentage: num(10)}, modeSimple); c.ChargeType != "99" {
		t.Fatalf("unknown type must become 99: %+v", c)
	}
	// Fixed amount in dollars.
	if c, err := NormalizeCharge(ChargeInput{Name: "Delivery", Calculation: "AMOUNT", Amount: num(5), Currency: "usd"}, modeSimple); err != nil || c.Currency != "USD" || c.Percentage != 0 {
		t.Fatalf("amount in USD: %v %+v", err, c)
	}
}

func TestViewNeedsHaciendaData(t *testing.T) {
	// Saved without Hacienda: 99 without type name; 06 at 12%.
	other, _ := NormalizeCharge(ChargeInput{Name: "Envío", Calculation: "AMOUNT", Amount: num(1000)}, modeSimple)
	service, _ := NormalizeCharge(ChargeInput{ChargeType: "06", Name: "Servicio", Percentage: num(12)}, modeSimple)
	ok, _ := NormalizeCharge(ChargeInput{ChargeType: "02", Name: "Timbre Cruz Roja", Percentage: num(1)}, modeHacienda)
	if !viewOf(*other, modeHacienda).NeedsHaciendaData || !viewOf(*service, modeHacienda).NeedsHaciendaData {
		t.Fatal("charges missing Hacienda data must be flagged in HACIENDA mode")
	}
	if viewOf(*ok, modeHacienda).NeedsHaciendaData || viewOf(*other, modeSimple).NeedsHaciendaData {
		t.Fatal("complete charges (or NO_ELECTRONIC mode) must not be flagged")
	}
}
