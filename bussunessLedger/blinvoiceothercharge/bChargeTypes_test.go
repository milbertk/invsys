package blinvoiceothercharge

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/milbertk/invsys/dataBasesLedger/invoiceothercharge"
)

// invsys #12 (2026-11-28): types of other charges from tbl_inv_other_charge_type.

func rate(v float64) *float64 { return &v }

// seedTypes: the same 11 rows that sql/08 inserts.
func seedTypes() []invoiceothercharge.OtherChargeTypeS {
	row := func(code, es, en string, order int) invoiceothercharge.OtherChargeTypeS {
		return invoiceothercharge.OtherChargeTypeS{TypeCode: code, NameEs: es, NameEn: en, SortOrder: order, Status: "ACTIVE"}
	}
	service := row("06", "Impuesto de servicio 10%", "Service charge 10%", 10)
	service.FixedRate = rate(10)
	third := row("04", "Cobro de un tercero", "Charge collected for a third party", 50)
	third.NeedsThirdParty = true
	other := row("99", "Otros cargos", "Other charges", 990)
	other.NeedsTypeName = true
	return []invoiceothercharge.OtherChargeTypeS{
		service,
		row("01", "Contribución parafiscal", "Parafiscal contribution", 20),
		row("02", "Timbre de la Cruz Roja", "Red Cross stamp", 30),
		row("03", "Timbre de Benemérito Cuerpo de Bomberos de Costa Rica", "Costa Rica Fire Department stamp", 40),
		third,
		row("05", "Costos de exportación", "Export costs", 60),
		row("07", "Timbre de Colegios Profesionales", "Professional associations stamp", 70),
		row("08", "Depósitos de garantía", "Guarantee deposits", 80),
		row("09", "Multas o penalizaciones", "Fines or penalties", 90),
		row("10", "Intereses moratorios", "Late payment interest", 100),
		other,
	}
}

// useTypes makes the business layer read these rows instead of the database.
func useTypes(rows []invoiceothercharge.OtherChargeTypeS) {
	loadChargeTypes = func() ([]invoiceothercharge.OtherChargeTypeS, error) { return rows, nil }
	resetChargeTypesCache()
}

func TestMain(m *testing.M) {
	useTypes(seedTypes())
	os.Exit(m.Run())
}

func TestChargeTypesListAndCache(t *testing.T) {
	defer useTypes(seedTypes())
	rows := seedTypes()
	rows[7].Status = "INACTIVE" // 08
	calls := 0
	loadChargeTypes = func() ([]invoiceothercharge.OtherChargeTypeS, error) { calls++; return rows, nil }
	resetChargeTypesCache()

	active, err := BGetChargeTypes("")
	if err != nil || active.Count != 10 || active.Types[0].TypeCode != "06" || active.Cached {
		t.Fatalf("active list: %v %+v", err, active)
	}
	all, err := BGetChargeTypes("all")
	if err != nil || all.Count != 11 || !all.Cached || calls != 1 {
		t.Fatalf("ALL must come from memory: %v count=%d cached=%v calls=%d", err, all.Count, all.Cached, calls)
	}
	if _, err := BGetChargeTypes("INACTIVE"); err == nil || !strings.Contains(err.Error(), "invalid status filter") {
		t.Fatalf("bad filter: %v", err)
	}
}

func TestChargeTypesLoadError(t *testing.T) {
	defer useTypes(seedTypes())
	loadChargeTypes = func() ([]invoiceothercharge.OtherChargeTypeS, error) { return nil, errors.New("db down") }
	resetChargeTypesCache()
	if _, err := BGetChargeTypes(""); err == nil {
		t.Fatal("a database error must be returned")
	}
	if _, err := NormalizeCharge(ChargeInput{ChargeType: "02", Name: "X", Percentage: num(1)}, modeHacienda); err == nil {
		t.Fatal("without types no charge can be checked")
	}
}

func TestRulesComeFromTheTable(t *testing.T) {
	defer useTypes(seedTypes())
	rows := seedTypes()
	rows[0].FixedRate = rate(12)                             // 06 now 12%
	rows[2].Status = "INACTIVE"                              // 02 hidden
	rows = append(rows, invoiceothercharge.OtherChargeTypeS{ // a new code added by SQL
		TypeCode: "11", NameEs: "Nuevo cargo", NameEn: "New charge", SortOrder: 110, Status: "ACTIVE", NeedsThirdParty: true,
	})
	useTypes(rows)

	c, err := NormalizeCharge(ChargeInput{ChargeType: "06", Name: "Servicio", Percentage: num(10)}, modeHacienda)
	if err != nil || c.Percentage != 12 {
		t.Fatalf("fixed rate from the table: %v %+v", err, c)
	}
	// Inactive: refused for a new charge, accepted for a charge that already has it.
	if _, err := NormalizeCharge(ChargeInput{ChargeType: "02", Name: "Cruz Roja", Percentage: num(1)}, modeHacienda); err == nil ||
		!strings.Contains(err.Error(), "active types") || strings.Contains(err.Error(), "02") {
		t.Fatalf("inactive type must be refused (and not listed): %v", err)
	}
	if _, err := normalizeCharge(ChargeInput{ChargeType: "02", Name: "Cruz Roja", Percentage: num(1)}, modeHacienda, "02"); err != nil {
		t.Fatalf("a saved charge keeps its inactive type: %v", err)
	}
	saved := invoiceothercharge.OtherChargeS{ChargeType: "02", Name: "Cruz Roja", Calculation: "PERCENTAGE", Percentage: 1, Currency: "CRC", Status: "ACTIVE"}
	if viewOf(saved, modeHacienda).NeedsHaciendaData {
		t.Fatal("an inactive type alone must not flag the charge")
	}
	// The new code works and its flag (third party) applies.
	if _, err := NormalizeCharge(ChargeInput{ChargeType: "11", Name: "Nuevo", Calculation: "AMOUNT", Amount: num(5)}, modeHacienda); err == nil ||
		!strings.Contains(err.Error(), "third party") {
		t.Fatalf("new code with needs_third_party: %v", err)
	}
	// Without Hacienda: a known code is kept, an unknown one becomes 99.
	if c, _ := NormalizeCharge(ChargeInput{ChargeType: "11", Name: "Nuevo", Percentage: num(1)}, modeSimple); c.ChargeType != "11" {
		t.Fatalf("known code kept: %+v", c)
	}
	// A saved 06 at 10% now needs data (the table says 12%).
	service := invoiceothercharge.OtherChargeS{ChargeType: "06", Name: "Servicio", Calculation: "PERCENTAGE", Percentage: 10, Currency: "CRC", Status: "ACTIVE"}
	if !viewOf(service, modeHacienda).NeedsHaciendaData {
		t.Fatal("06 at 10% must be flagged when the table says 12%")
	}
}
