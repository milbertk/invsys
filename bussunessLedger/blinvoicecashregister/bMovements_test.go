package blinvoicecashregister

import (
	"strings"
	"testing"

	"github.com/milbertk/invsys/dataBasesLedger/invoicecashregister"
)

func movement(movementType, currency, amount, status string) invoicecashregister.CashMovementS {
	return invoicecashregister.CashMovementS{MovementType: movementType, Currency: currency, Amount: amount, Status: status}
}

// TestShiftSummaryMovements: pickups lower and cash added raises the
// expected cash; cancelled movements do not count (invsys #33).
func TestShiftSummaryMovements(t *testing.T) {
	totals := []invoicecashregister.ShiftTotalS{
		total("04", "SALE", "CRC", "01", "01", false, 4, "200000.00000"), // cash sales
	}
	movements := []invoicecashregister.CashMovementS{
		movement("PICKUP", "CRC", "150000.00000", "ACTIVE"),
		movement("PICKUP", "CRC", "20000.00000", "CANCELLED"), // typed twice: cancelled
		movement("ADD", "CRC", "5000.00000", "ACTIVE"),         // coins for change
		movement("PICKUP", "USD", "20.00000", "ACTIVE"),
	}
	counted := int64(7500000000) // 75000
	s, err := BuildShiftSummary(2000000000, totals, invoicecashregister.ShiftCountS{Documents: 4}, movements, &counted, nil)
	if err != nil {
		t.Fatal(err)
	}
	crc := s.Currencies[0]
	// 20000 + 200000 + 5000 - 150000 = 75000
	if s.Version != 4 || crc.Pickups != "150000.00000" || crc.PickupCount != 1 || crc.Added != "5000.00000" || crc.AddedCount != 1 ||
		crc.Expected != "75000.00000" || *crc.Difference != "0.00000" {
		t.Fatalf("CRC with movements: %+v", crc)
	}
	if len(s.Currencies) != 2 || s.Currencies[1].Currency != "USD" || s.Currencies[1].Expected != "-20.00000" {
		t.Fatalf("a USD pickup shows the dollars: %+v", s.Currencies)
	}
}

func TestCheckMovement(t *testing.T) {
	ok, err := checkMovement(MovementInput{MovementType: " pickup ", Amount: "150,000", HandedTo: "  Ana  "})
	if err != nil || ok.movementType != "PICKUP" || ok.currency != "CRC" || ok.amount != 15000000000 || *ok.handedTo != "Ana" || ok.notes != nil {
		t.Fatalf("pickup: %+v %v", ok, err)
	}
	add, err := checkMovement(MovementInput{MovementType: "ADD", Currency: "usd", Amount: "10.5"})
	if err != nil || add.currency != "USD" || add.handedTo != nil {
		t.Fatalf("cash added without a name is fine: %+v %v", add, err)
	}
	for name, input := range map[string]MovementInput{
		"type":     {MovementType: "OUT", Amount: "1", HandedTo: "Ana"},
		"currency": {MovementType: "ADD", Currency: "EUR", Amount: "1"},
		"empty":    {MovementType: "ADD"},
		"zero":     {MovementType: "ADD", Amount: "0"},
		"negative": {MovementType: "ADD", Amount: "-5"},
		"text":     {MovementType: "ADD", Amount: "abc"},
		"no name":  {MovementType: "PICKUP", Amount: "100"},
		"long":     {MovementType: "PICKUP", Amount: "100", HandedTo: strings.Repeat("a", 151)},
		"notes":    {MovementType: "ADD", Amount: "100", Notes: strings.Repeat("n", 501)},
	} {
		if _, err := checkMovement(input); err == nil || !strings.HasPrefix(err.Error(), "invalid") {
			t.Fatalf("%s: must be refused (%v)", name, err)
		}
	}
}

func TestMovementTotals(t *testing.T) {
	totals, err := movementTotals([]invoicecashregister.CashMovementS{
		movement("ADD", "CRC", "1000.00000", "ACTIVE"),
		movement("PICKUP", "USD", "20.00000", "ACTIVE"),
		movement("PICKUP", "CRC", "50000.00000", "ACTIVE"),
		movement("PICKUP", "CRC", "25000.00000", "ACTIVE"),
		movement("PICKUP", "CRC", "99999.00000", "CANCELLED"),
	})
	if err != nil || len(totals) != 3 {
		t.Fatalf("totals: %+v %v", totals, err)
	}
	if totals[0].MovementType != "PICKUP" || totals[0].Currency != "CRC" || totals[0].Count != 2 || totals[0].Amount != "75000.00000" ||
		totals[1].Currency != "USD" || totals[2].MovementType != "ADD" {
		t.Fatalf("order and sums: %+v", totals)
	}
	if plainMoney(15000000000) != "150000.00" {
		t.Fatalf("plainMoney: %s", plainMoney(15000000000))
	}
}
