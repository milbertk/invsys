package blinvoicecashregister

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/milbertk/invsys/dataBasesLedger/invoicecashregister"
)

// invsys #26 (2026-12-05): branches, registers and shifts (pure rules).

func TestNormalizeBranch(t *testing.T) {
	b, err := NormalizeBranch(BranchInput{BranchCode: " 2", Name: "  Sucursal   Heredia ", Address: " "}, "")
	if err != nil || b.BranchCode != "002" || b.Name != "Sucursal Heredia" || b.Address != nil || b.Status != "ACTIVE" {
		t.Fatalf("normalized branch: %v %+v", err, b)
	}
	for _, input := range []BranchInput{
		{BranchCode: "000", Name: "X"},
		{BranchCode: "1000", Name: "X"},
		{BranchCode: "A1", Name: "X"},
		{BranchCode: "001", Name: " "},
		{BranchCode: "001", Name: strings.Repeat("a", 101)},
		{BranchCode: "001", Name: "X", Status: "CLOSED"},
	} {
		if _, err := NormalizeBranch(input, ""); err == nil || !strings.HasPrefix(err.Error(), "invalid branch") {
			t.Fatalf("must be refused: %+v (%v)", input, err)
		}
	}
	if b, err := NormalizeBranch(BranchInput{BranchCode: "000", Name: "Vieja"}, "000"); err != nil || b.BranchCode != "000" {
		t.Fatalf("a saved 000 can stay: %v", err)
	}
}

func TestNormalizeRegister(t *testing.T) {
	r, err := NormalizeRegister(RegisterInput{BranchID: 4, TerminalCode: "2", Name: " Caja  2 ", IsDefault: true}, "")
	if err != nil || r.TerminalCode != "00002" || r.Name != "Caja 2" || !r.IsDefault || r.Status != "ACTIVE" || r.BranchID != 4 {
		t.Fatalf("normalized register: %v %+v", err, r)
	}
	for _, input := range []RegisterInput{
		{TerminalCode: "00001", Name: "X"},
		{BranchID: 1, TerminalCode: "00000", Name: "X"},
		{BranchID: 1, TerminalCode: "123456", Name: "X"},
		{BranchID: 1, TerminalCode: "00001", Name: ""},
		{BranchID: 1, TerminalCode: "00001", Name: "X", Status: "INACTIVE", IsDefault: true},
	} {
		if _, err := NormalizeRegister(input, ""); err == nil || !strings.HasPrefix(err.Error(), "invalid cash register") {
			t.Fatalf("must be refused: %+v (%v)", input, err)
		}
	}
	if _, err := NormalizeRegister(RegisterInput{BranchID: 1, TerminalCode: "00000", Name: "Vieja"}, "00000"); err != nil {
		t.Fatalf("a saved 00000 can stay: %v", err)
	}
}

func TestNormalizeUserIDs(t *testing.T) {
	ids, err := NormalizeUserIDs([]string{" a ", "b", "a", ""})
	if err != nil || len(ids) != 2 || ids[0] != "a" || ids[1] != "b" {
		t.Fatalf("ids: %v %v", err, ids)
	}
	many := make([]string, 201)
	for i := range many {
		many[i] = fmt.Sprintf("u%d", i)
	}
	if _, err := NormalizeUserIDs(many); err == nil {
		t.Fatal("more than 200 users must be refused")
	}
	if _, err := NormalizeUserIDs([]string{"bad\nid"}); err == nil {
		t.Fatal("control characters must be refused")
	}
}

func reg(id int64, name string, isDefault bool, status, branchStatus string) invoicecashregister.CashRegisterS {
	return invoicecashregister.CashRegisterS{CashRegisterID: id, Name: name, IsDefault: isDefault, Status: status,
		BranchStatus: branchStatus, BranchCode: "001", TerminalCode: "0000" + string(rune('0'+id))}
}

func registers() []invoicecashregister.CashRegisterS {
	return []invoicecashregister.CashRegisterS{
		reg(1, "Caja 1", true, "ACTIVE", "ACTIVE"),
		reg(2, "Caja 2", false, "ACTIVE", "ACTIVE"),
		reg(3, "Caja 3", false, "INACTIVE", "ACTIVE"),
		reg(4, "Caja 4", false, "ACTIVE", "INACTIVE"),
	}
}

func ids(list []invoicecashregister.CashRegisterS) []int64 {
	result := []int64{}
	for _, r := range list {
		result = append(result, r.CashRegisterID)
	}
	return result
}

func TestAllowedRegisters(t *testing.T) {
	all := registers()
	if got := ids(allowedRegisters(all, nil, true, false)); len(got) != 2 || got[0] != 1 || got[1] != 2 {
		t.Fatalf("owner: every active register (%v)", got)
	}
	if got := ids(allowedRegisters(all, nil, false, false)); len(got) != 1 || got[0] != 1 {
		t.Fatalf("user without registers: the default (%v)", got)
	}
	if got := ids(allowedRegisters(all, []int64{2, 3}, false, false)); len(got) != 1 || got[0] != 2 {
		t.Fatalf("user with registers: his active ones (%v)", got)
	}
	if got := ids(allowedRegisters(all, []int64{3, 4}, false, false)); len(got) != 0 {
		t.Fatalf("user with only inactive registers: none (%v)", got)
	}
	// invsys #33: "only assigned users".
	if got := ids(allowedRegisters(all, nil, false, true)); len(got) != 0 {
		t.Fatalf("only assigned users: a user without registers has none (%v)", got)
	}
	if got := ids(allowedRegisters(all, []int64{2}, false, true)); len(got) != 1 || got[0] != 2 {
		t.Fatalf("only assigned users: his registers (%v)", got)
	}
	if got := ids(allowedRegisters(all, nil, true, true)); len(got) != 2 {
		t.Fatalf("only assigned users: owners and managers still use every register (%v)", got)
	}
}

func TestChooseRegister(t *testing.T) {
	all := registers()
	one := func(id int64) *int64 { return &id }

	// Owner, nothing asked: the default.
	c, err := chooseRegister(allowedRegisters(all, nil, true, false), nil, nil, all, nil)
	if err != nil || c.RegisterID != 1 || c.ShiftID != nil || c.BranchCode != "001" {
		t.Fatalf("owner default: %v %+v", err, c)
	}
	// Owner asks Caja 2.
	if c, err = chooseRegister(allowedRegisters(all, nil, true, false), nil, nil, all, one(2)); err != nil || c.RegisterID != 2 {
		t.Fatalf("owner Caja 2: %v %+v", err, c)
	}
	// Cashier assigned to Caja 2, nothing asked: Caja 2.
	assigned := []int64{2}
	allowed := allowedRegisters(all, assigned, false, false)
	if c, err = chooseRegister(allowed, assigned, nil, all, nil); err != nil || c.RegisterID != 2 {
		t.Fatalf("cashier: his register: %v %+v", err, c)
	}
	// He asks the default: not his.
	if _, err = chooseRegister(allowed, assigned, nil, all, one(1)); !errors.Is(err, ErrRegisterNotAllowed) {
		t.Fatalf("not his register: %v", err)
	}
	if _, err = chooseRegister(allowed, assigned, nil, all, one(3)); !errors.Is(err, ErrRegisterInactive) {
		t.Fatalf("inactive register: %v", err)
	}
	if _, err = chooseRegister(allowed, assigned, nil, all, one(99)); !errors.Is(err, ErrRegisterNotFound) {
		t.Fatalf("unknown register: %v", err)
	}
	// Open shift on Caja 2: the document goes there and is linked to it.
	open := []invoicecashregister.ShiftS{{ShiftID: 7, CashRegisterID: 2}}
	if c, err = chooseRegister(allowed, assigned, open, all, nil); err != nil || c.RegisterID != 2 || c.ShiftID == nil || *c.ShiftID != 7 {
		t.Fatalf("open shift: %v %+v", err, c)
	}
	if _, err = chooseRegister(allowed, assigned, open, all, one(1)); !errors.Is(err, ErrShiftOnOtherRegister) {
		t.Fatalf("another register with an open shift: %v", err)
	}
	// invsys #35: two open shifts (newest first): nothing asked = the newest;
	// asked = the shift of that register; a register without his shift = refused.
	owner := allowedRegisters(all, nil, true, false)
	two := []invoicecashregister.ShiftS{{ShiftID: 9, CashRegisterID: 1}, {ShiftID: 7, CashRegisterID: 2}}
	if c, err = chooseRegister(owner, nil, two, all, nil); err != nil || c.RegisterID != 1 || *c.ShiftID != 9 {
		t.Fatalf("two shifts, nothing asked: %v %+v", err, c)
	}
	if c, err = chooseRegister(owner, nil, two, all, one(2)); err != nil || c.RegisterID != 2 || *c.ShiftID != 7 {
		t.Fatalf("two shifts, Caja 2 asked: %v %+v", err, c)
	}
	if _, err = chooseRegister(owner, nil, two[:1], all, one(2)); !errors.Is(err, ErrShiftOnOtherRegister) {
		t.Fatalf("a register without his shift: %v", err)
	}
	// Only inactive registers: nothing to use.
	if _, err = chooseRegister(allowedRegisters(all, []int64{3}, false, false), []int64{3}, nil, all, nil); !errors.Is(err, ErrNoRegister) {
		t.Fatalf("no register: %v", err)
	}
	// suggestRegister: the newest open shift first.
	if id := suggestRegister(allowedRegisters(all, nil, true, false), nil, []invoicecashregister.ShiftS{{CashRegisterID: 2}, {CashRegisterID: 1}}); id != 2 {
		t.Fatalf("suggested = the register of the newest open shift (%d)", id)
	}
}

func TestCanOpenAnother(t *testing.T) {
	open := []invoicecashregister.ShiftS{{ShiftID: 7, CashRegisterID: 2}}
	if err := canOpenAnother(nil, false, 1); err != nil {
		t.Fatalf("no shift: %v", err)
	}
	if err := canOpenAnother(open, false, 1); !errors.Is(err, ErrUserHasOpenShift) {
		t.Fatalf("switch off: %v", err)
	}
	if err := canOpenAnother(open, true, 1); err != nil {
		t.Fatalf("switch on, another register: %v", err)
	}
	if err := canOpenAnother(open, true, 2); !errors.Is(err, ErrRegisterHasOpenShift) {
		t.Fatalf("switch on, the same register: %v", err)
	}
}

func total(docType, category, currency, condition, method string, rejected bool, count int, amount string) invoicecashregister.ShiftTotalS {
	return invoicecashregister.ShiftTotalS{DocumentType: docType, Category: category, Currency: currency, SaleCondition: condition,
		PaymentMethod: method, Rejected: rejected, Count: count, Total: amount}
}

func TestBuildShiftSummary(t *testing.T) {
	totals := []invoicecashregister.ShiftTotalS{
		total("04", "SALE", "CRC", "01", "01", false, 3, "15000.50000"),    // cash tickets
		total("01", "SALE", "CRC", "01", "02", false, 1, "20000.00000"),    // card
		total("01", "SALE", "CRC", "02", "01", false, 1, "9000.00000"),     // on credit: not cash
		total("03", "SALE", "CRC", "01", "01", false, 1, "2500.00000"),     // cash refund
		total("08", "PURCHASE", "CRC", "01", "01", false, 1, "1000.00000"), // cash purchase
		total("04", "SALE", "CRC", "01", "01", true, 2, "7000.00000"),      // rejected: not counted
		total("01", "SALE", "USD", "01", "01", false, 1, "50.00000"),       // dollars in cash
	}
	counted := int64(6150000000) // 61500.00000
	s, err := BuildShiftSummary(5000000000, totals, invoicecashregister.ShiftCountS{Documents: 10, Rejected: 2}, nil, &counted, nil)
	if err != nil {
		t.Fatal(err)
	}
	if s.DocumentCount != 10 || s.RejectedCount != 2 || len(s.Currencies) != 2 {
		t.Fatalf("counts: %+v", s)
	}
	crc := s.Currencies[0]
	// expected = 50000 + 15000.5 - 2500 - 1000 = 61500.5
	if crc.Currency != "CRC" || crc.Opening != "50000.00000" || crc.CashIn != "15000.50000" || crc.CashOut != "3500.00000" ||
		crc.Expected != "61500.50000" || *crc.Counted != "61500.00000" || *crc.Difference != "-0.50000" {
		t.Fatalf("CRC cash: %+v", crc)
	}
	// net of every method: 15000.5 + 20000 + 9000 - 2500 - 1000 = 40500.5
	if crc.NetTotal != "40500.50000" || len(crc.ByMethod) != 2 || crc.ByMethod[0].PaymentMethod != "01" || crc.ByMethod[0].Amount != "20500.50000" ||
		crc.ByMethod[1].Amount != "20000.00000" || crc.ByMethod[0].Count != 6 {
		t.Fatalf("CRC by method: %+v", crc)
	}
	usd := s.Currencies[1]
	if usd.Currency != "USD" || usd.Expected != "50.00000" || usd.Counted != nil || usd.Difference != nil {
		t.Fatalf("USD cash (not counted): %+v", usd)
	}
	// An empty shift still shows colones.
	empty, _ := BuildShiftSummary(0, nil, invoicecashregister.ShiftCountS{}, nil, nil, nil)
	if len(empty.Currencies) != 1 || empty.Currencies[0].Expected != "0.00000" || empty.Documents == nil {
		t.Fatalf("empty shift: %+v", empty)
	}
	// Dollars counted without dollar sales: shown with a difference.
	usdCounted := int64(1000000)
	s, _ = BuildShiftSummary(0, nil, invoicecashregister.ShiftCountS{}, nil, nil, &usdCounted)
	if len(s.Currencies) != 2 || *s.Currencies[1].Difference != "10.00000" {
		t.Fatalf("dollars counted: %+v", s.Currencies)
	}
}

func TestCashNumbers(t *testing.T) {
	for text, want := range map[string]int64{"": 0, "0": 0, "25000": 2500000000, "25,000.505": 2500050500, "0.000005": 1} {
		if got, err := Number(text).cash("openingCash"); err != nil || got != want {
			t.Fatalf("%q -> %d (%v), want %d", text, got, err, want)
		}
	}
	for _, text := range []string{"-1", "abc", "1000000000000"} {
		if _, err := Number(text).cash("openingCash"); err == nil || !strings.HasPrefix(err.Error(), "invalid openingCash") {
			t.Fatalf("%q must be refused (%v)", text, err)
		}
	}
	if direction("03", "SALE") != -1 || direction("01", "SALE") != 1 || direction("08", "PURCHASE") != -1 || direction("03", "PURCHASE") != 1 {
		t.Fatal("directions")
	}
}

// invsys #42: only active members work on a register.
func TestKeepActiveUsers(t *testing.T) {
	active := map[string]bool{"a": true, "b": true}
	kept, dropped, err := keepActiveUsers([]string{"a", "old", "b"}, []string{"old", "a"}, active)
	if err != nil || len(kept) != 2 || kept[0] != "a" || kept[1] != "b" || dropped != 1 {
		t.Errorf("stale inactive user dropped: %v %d %v", kept, dropped, err)
	}
	if _, _, err := keepActiveUsers([]string{"a", "new-inactive"}, []string{"a"}, active); err == nil || !strings.Contains(err.Error(), "inactive") {
		t.Errorf("a new inactive user is refused: %v", err)
	}
	if got := onlyActive([]string{"a", "x", "b"}, active); len(got) != 2 {
		t.Errorf("onlyActive: %v", got)
	}
	if got := onlyActive(nil, active); got == nil || len(got) != 0 {
		t.Errorf("onlyActive(nil): %v", got)
	}
}

// invsys #42: declared amounts of the other payment methods at the close.
func TestDeclaredAmounts(t *testing.T) {
	declared, err := declaredAmounts([]DeclaredInput{
		{PaymentMethod: "02", Amount: "15000"}, {PaymentMethod: "06", Currency: "crc", Amount: "5000"},
		{PaymentMethod: "02", Currency: "USD", Amount: "20"}, {PaymentMethod: "04", Amount: ""},
	})
	if err != nil || declared["CRC"]["02"] != toUnitsTest(15000) || declared["CRC"]["06"] != toUnitsTest(5000) || declared["USD"]["02"] != toUnitsTest(20) {
		t.Fatalf("declared: %v %v", declared, err)
	}
	if _, ok := declared["CRC"]["04"]; ok {
		t.Error("an empty amount is not declared")
	}
	for _, bad := range [][]DeclaredInput{
		{{PaymentMethod: "01", Amount: "1"}},
		{{PaymentMethod: "", Amount: "1"}},
		{{PaymentMethod: "02", Currency: "EUR", Amount: "1"}},
		{{PaymentMethod: "02", Amount: "-1"}},
		{{PaymentMethod: "02", Amount: "1"}, {PaymentMethod: "02", Amount: "2"}},
	} {
		if _, err := declaredAmounts(bad); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
	summary := &ShiftSummary{Currencies: []CurrencySummary{{Currency: "CRC", ByMethod: []MethodTotal{
		{PaymentMethod: "", Count: 1, Amount: "1000.00000"}, {PaymentMethod: "01", Count: 2, Amount: "3000.00000"}, {PaymentMethod: "02", Count: 1, Amount: "16000.00000"},
	}}}}
	if err := applyDeclared(summary, declared); err != nil {
		t.Fatal(err)
	}
	crc := summary.Currencies[0]
	if len(crc.ByMethod) != 4 || *crc.ByMethod[2].Declared != "15000.00000" || *crc.ByMethod[2].Difference != "-1000.00000" ||
		crc.ByMethod[3].PaymentMethod != "06" || *crc.ByMethod[3].Difference != "5000.00000" || crc.ByMethod[0].Declared != nil {
		t.Errorf("CRC: %+v", crc.ByMethod)
	}
	if len(summary.Currencies) != 2 || summary.Currencies[1].Currency != "USD" || *summary.Currencies[1].ByMethod[0].Declared != "20.00000" {
		t.Errorf("USD added: %+v", summary.Currencies)
	}
}

func toUnitsTest(v int64) int64 { return v * 100000 }

// invsys #51 (2026-12-13): shift control per register.
func TestRegisterShiftControl(t *testing.T) {
	r, err := NormalizeRegister(RegisterInput{BranchID: 1, TerminalCode: "1", Name: "Caja", ShiftControl: true}, "")
	if err != nil || !r.ShiftControl {
		t.Fatalf("shiftControl must be kept: %+v %v", r, err)
	}
	all := []invoicecashregister.CashRegisterS{
		{CashRegisterID: 1, Name: "Caja 1", Status: "ACTIVE", BranchStatus: "ACTIVE", IsDefault: true},
		{CashRegisterID: 2, Name: "Caja 2", Status: "ACTIVE", BranchStatus: "ACTIVE", ShiftControl: true},
	}
	two := int64(2)
	c, err := chooseRegister(allowedRegisters(all, nil, true, false), nil, nil, all, &two)
	if err != nil || !c.ShiftControl || c.ShiftID != nil {
		t.Fatalf("choice = %+v %v", c, err)
	}

	me := Requester{UID: "u1", Email: "me@x.com"}
	if err := registerFreeFor(nil, c, me); err != nil {
		t.Fatalf("a free register: %v", err)
	}
	if err := registerFreeFor(&invoicecashregister.ShiftS{UserID: "u1"}, c, me); err != nil {
		t.Fatalf("my own shift: %v", err)
	}
	label := "ana@x.com"
	err = registerFreeFor(&invoicecashregister.ShiftS{UserID: "u2", UserLabel: &label}, c, me)
	var busy *RegisterBusyError
	if !errors.Is(err, ErrRegisterBusy) || !errors.As(err, &busy) || busy.UserLabel != label || !strings.Contains(err.Error(), "Caja 2") {
		t.Fatalf("another user's shift: %v", err)
	}

	// Nothing to claim: a document of another system, or the shift is already there.
	shift := int64(5)
	for _, choice := range []*RegisterChoice{nil, {ShiftControl: false, System: true}, {ShiftControl: true, System: true}, {ShiftControl: true, ShiftID: &shift}} {
		if err := ClaimShiftForIssue(nil, "C1", me, choice); err != nil {
			t.Fatalf("%+v: %v", choice, err)
		}
	}
}

// invsys #52: a second open register by a sale (several allowed, shift control).
func TestSecondShiftChoice(t *testing.T) {
	allowed := []invoicecashregister.CashRegisterS{
		{CashRegisterID: 1, Name: "Caja 1", Status: "ACTIVE", BranchStatus: "ACTIVE"},
		{CashRegisterID: 2, Name: "Caja 2", Status: "ACTIVE", BranchStatus: "ACTIVE", ShiftControl: true},
		{CashRegisterID: 3, Name: "Caja 3", Status: "INACTIVE", BranchStatus: "ACTIVE", ShiftControl: true},
	}
	id := func(v int64) *int64 { return &v }
	if c := secondShiftChoice(allowed, id(2), true); c == nil || c.RegisterID != 2 || !c.ShiftControl || c.ShiftID != nil {
		t.Fatalf("controlled register with several allowed: %+v", c)
	}
	for _, tc := range []struct {
		requested *int64
		multi     bool
	}{{id(2), false}, {id(1), true}, {id(3), true}, {id(9), true}, {nil, true}} {
		if c := secondShiftChoice(allowed, tc.requested, tc.multi); c != nil {
			t.Fatalf("%v %v must not open a second register: %+v", tc.requested, tc.multi, c)
		}
	}
}
