package blinvoicecashregister

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
	"github.com/milbertk/invsys/dataBasesLedger/invoicecashregister"
)

// OpenShiftInput is the body of POST .../cash-registers/{registerId}/shifts.
type OpenShiftInput struct {
	OpeningCash Number `json:"openingCash"` // colones in the drawer (0 or more)
	Notes       string `json:"notes"`
	// ConfirmSecondShift (invsys #52): the user confirmed opening a second
	// register while he has one open (the screen asks him to type a number).
	ConfirmSecondShift bool `json:"confirmSecondShift"`
}

// CloseShiftInput is the body of POST .../shifts/{shiftId}/close.
type CloseShiftInput struct {
	CountedCash    Number `json:"countedCash"`    // colones counted (required)
	CountedCashUSD Number `json:"countedCashUsd"` // dollars counted (optional)
	Notes          string `json:"notes"`
	// Declared (invsys #42, optional): the totals of the other payment
	// methods as the cashier sees them (card terminal closing, SINPE,
	// transfers), to compare with what invsys expects. No authorization
	// numbers: only amounts.
	Declared []DeclaredInput `json:"declared"`
}

// DeclaredInput is the amount the cashier declares for one payment method.
type DeclaredInput struct {
	PaymentMethod string `json:"paymentMethod"` // 02 card, 03 cheque, 04 transfer, 06 SINPE Móvil, 07 digital platforms, 99 other
	Currency      string `json:"currency"`      // CRC (default) | USD
	Amount        Number `json:"amount"`
}

// declaredMethods: the methods that can be declared (cash is counted apart).
var declaredMethods = map[string]bool{"02": true, "03": true, "04": true, "05": true, "06": true, "07": true, "99": true}

const maxDeclared = 20

// ShiftView is one shift; an open shift also has its totals so far. Since
// invsys #33 it also has its cash movements (pickups and cash added, the
// cancelled ones too).
type ShiftView struct {
	invoicecashregister.ShiftS
	LiveSummary *ShiftSummary                       `json:"liveSummary,omitempty"`
	Movements   []invoicecashregister.CashMovementS `json:"movements"`
}

// ShiftListView is the answer of GET .../invoicing/shifts.
type ShiftListView struct {
	Count    int                          `json:"count"`
	Shifts   []invoicecashregister.ShiftS `json:"shifts"`
	OnlyMine bool                         `json:"onlyMine"` // a cashier sees only his shifts
}

// ShiftFilterInput are the filters of the list (query string).
type ShiftFilterInput struct {
	RegisterID string
	Status     string // OPEN | CLOSED | "" / ALL
	DateFrom   string // YYYY-MM-DD (opened on or after, Costa Rica time)
	DateTo     string // YYYY-MM-DD (opened on or before)
}

// MethodTotal is the net amount of one payment method in a currency
// (refunds and purchases subtract).
type MethodTotal struct {
	PaymentMethod string `json:"paymentMethod"` // "" = none (on credit: collected later)
	Count         int    `json:"count"`
	Amount        string `json:"amount"`
	// invsys #42: what the cashier declared at the close and the difference
	// (declared - expected); nil = not declared.
	Declared   *string `json:"declared,omitempty"`
	Difference *string `json:"difference,omitempty"`
}

// CurrencySummary is the cash of one currency in the shift.
type CurrencySummary struct {
	Currency    string        `json:"currency"`
	Opening     string        `json:"opening"` // only colones have an opening amount
	CashIn      string        `json:"cashIn"`  // cash sales (and refunds from suppliers)
	CashOut     string        `json:"cashOut"` // cash refunds and cash purchases
	Added       string        `json:"added"`   // cash added to the drawer (invsys #33)
	Pickups     string        `json:"pickups"` // cash taken to the safe (invsys #33)
	AddedCount  int           `json:"addedCount"`
	PickupCount int           `json:"pickupCount"`
	Expected    string        `json:"expected"` // opening + in - out + added - pickups
	Counted     *string       `json:"counted"`
	Difference  *string       `json:"difference"` // counted - expected
	NetTotal    string        `json:"netTotal"`   // every method, net
	ByMethod    []MethodTotal `json:"byMethod"`
}

// ShiftSummary is saved with the close (closing_summary) and shown live for
// an open shift. Rejected documents are listed but not counted. Version 2
// (invsys #27): the groups are payments (a document with cash and card is in
// two groups). Version 3 (invsys #33): the active cash movements (pickups
// and cash added) change the expected cash. Version 4 (invsys #42): the list
// of every document of the shift and the declared amounts of the other
// payment methods.
type ShiftSummary struct {
	Version       int                               `json:"version"`
	DocumentCount int                               `json:"documentCount"`
	RejectedCount int                               `json:"rejectedCount"`
	Currencies    []CurrencySummary                 `json:"currencies"`
	Documents     []invoicecashregister.ShiftTotalS `json:"documents"`
	// invsys #42: one line per document (time, type and number, customer,
	// payment, total); DocumentListCut = more than maxShiftDocuments.
	DocumentList    []invoicecashregister.ShiftDocumentS `json:"documentList"`
	DocumentListCut bool                                 `json:"documentListCut,omitempty"`
}

const maxShiftDocuments = 1000

// declaredAmounts checks the declared amounts (pure, tested): currency ->
// method -> units. A method declared twice in a currency is refused.
func declaredAmounts(list []DeclaredInput) (map[string]map[string]int64, error) {
	if len(list) > maxDeclared {
		return nil, invalid("shift", "up to %d declared amounts", maxDeclared)
	}
	result := map[string]map[string]int64{}
	for _, d := range list {
		method := strings.TrimSpace(d.PaymentMethod)
		if !declaredMethods[method] {
			return nil, invalid("shift", "declare only card, cheque, transfer, collected by third parties, SINPE Móvil, digital platforms or other (cash is counted)")
		}
		currency := strings.ToUpper(strings.TrimSpace(d.Currency))
		if currency == "" {
			currency = currencyCRC
		}
		if currency != currencyCRC && currency != currencyUSD {
			return nil, invalid("shift", "the declared currency must be CRC or USD")
		}
		if d.Amount.isEmpty() {
			continue
		}
		amount, err := d.Amount.cash("declared " + method)
		if err != nil {
			return nil, err
		}
		if result[currency] == nil {
			result[currency] = map[string]int64{}
		}
		if _, repeated := result[currency][method]; repeated {
			return nil, invalid("shift", "payment method %s is declared twice", method)
		}
		result[currency][method] = amount
	}
	return result, nil
}

// applyDeclared puts the declared amounts and their differences in the
// summary (pure, tested). A declared method without documents is added.
func applyDeclared(summary *ShiftSummary, declared map[string]map[string]int64) error {
	for currency, methods := range declared {
		index := -1
		for i := range summary.Currencies {
			if summary.Currencies[i].Currency == currency {
				index = i
			}
		}
		if index < 0 {
			summary.Currencies = append(summary.Currencies, CurrencySummary{Currency: currency, Opening: money(0), CashIn: money(0),
				CashOut: money(0), Added: money(0), Pickups: money(0), Expected: money(0), NetTotal: money(0), ByMethod: []MethodTotal{}})
			index = len(summary.Currencies) - 1
		}
		c := &summary.Currencies[index]
		for method, amount := range methods {
			found := false
			for i := range c.ByMethod {
				if c.ByMethod[i].PaymentMethod != method {
					continue
				}
				expected, err := units(c.ByMethod[i].Amount)
				if err != nil {
					return err
				}
				c.ByMethod[i].Declared = moneyPtr(amount)
				c.ByMethod[i].Difference = moneyPtr(amount - expected)
				found = true
			}
			if !found {
				c.ByMethod = append(c.ByMethod, MethodTotal{PaymentMethod: method, Amount: money(0), Declared: moneyPtr(amount), Difference: moneyPtr(amount)})
			}
		}
		order := make([]string, 0, len(c.ByMethod))
		byCode := map[string]MethodTotal{}
		for _, m := range c.ByMethod {
			order = append(order, m.PaymentMethod)
			byCode[m.PaymentMethod] = m
		}
		sortStrings(order)
		c.ByMethod = c.ByMethod[:0]
		for _, code := range order {
			c.ByMethod = append(c.ByMethod, byCode[code])
		}
	}
	return nil
}

const (
	currencyCRC      = "CRC"
	currencyUSD      = "USD"
	methodCash       = "01"
	typeCreditNote   = "03"
	categoryPurchase = "PURCHASE"
)

// creditConditions: sale conditions where no money is received now
// (02 crédito, 08 servicios al Estado a crédito, 10 venta a crédito IVA 90 días).
var creditConditions = map[string]bool{"02": true, "08": true, "10": true}

// direction: +1 when the money comes into the drawer, -1 when it goes out.
// Sales come in and their credit notes go out; purchases go out and their
// credit notes come in.
func direction(documentType, category string) int64 {
	credit := documentType == typeCreditNote
	if category == categoryPurchase {
		if credit {
			return 1
		}
		return -1
	}
	if credit {
		return -1
	}
	return 1
}

// BuildShiftSummary adds up the payments of the documents of a shift and its
// active cash movements (pure, tested). countedCRC / countedUSD nil = not
// counted (an open shift).
func BuildShiftSummary(openingCRC int64, totals []invoicecashregister.ShiftTotalS, counts invoicecashregister.ShiftCountS, movements []invoicecashregister.CashMovementS, countedCRC, countedUSD *int64) (*ShiftSummary, error) {
	type acc struct {
		in, out, net            int64
		added, pickups          int64
		addedCount, pickupCount int
		methods                 map[string]*MethodTotal
		methodUnits             map[string]int64
		order                   []string
	}
	byCurrency := map[string]*acc{}
	currencyOf := func(code string) *acc {
		if a, ok := byCurrency[code]; ok {
			return a
		}
		a := &acc{methods: map[string]*MethodTotal{}, methodUnits: map[string]int64{}}
		byCurrency[code] = a
		return a
	}
	currencyOf(currencyCRC) // always shown
	summary := &ShiftSummary{Version: 4, Documents: totals, DocumentCount: counts.Documents, RejectedCount: counts.Rejected,
		DocumentList: []invoicecashregister.ShiftDocumentS{}}
	if summary.Documents == nil {
		summary.Documents = []invoicecashregister.ShiftTotalS{}
	}
	for _, t := range totals {
		if t.Rejected {
			continue
		}
		amount, err := units(t.Total)
		if err != nil {
			return nil, fmt.Errorf("failed to read the shift totals: %w", err)
		}
		signed := amount * direction(t.DocumentType, t.Category)
		a := currencyOf(strings.ToUpper(strings.TrimSpace(t.Currency)))
		a.net += signed
		method := strings.TrimSpace(t.PaymentMethod)
		if _, ok := a.methods[method]; !ok {
			a.methods[method] = &MethodTotal{PaymentMethod: method}
			a.order = append(a.order, method)
		}
		a.methods[method].Count += t.Count
		a.methodUnits[method] += signed
		if method == methodCash && !creditConditions[strings.TrimSpace(t.SaleCondition)] {
			if signed >= 0 {
				a.in += signed
			} else {
				a.out -= signed
			}
		}
	}
	for _, m := range movements {
		if m.Status != invoicecashregister.MovementActive {
			continue
		}
		amount, err := units(m.Amount)
		if err != nil {
			return nil, fmt.Errorf("failed to read the cash movements: %w", err)
		}
		a := currencyOf(strings.ToUpper(strings.TrimSpace(m.Currency)))
		switch m.MovementType {
		case invoicecashregister.MovementPickup:
			a.pickups += amount
			a.pickupCount++
		case invoicecashregister.MovementAdd:
			a.added += amount
			a.addedCount++
		}
	}
	codes := []string{currencyCRC}
	if _, ok := byCurrency[currencyUSD]; ok || countedUSD != nil {
		currencyOf(currencyUSD)
		codes = append(codes, currencyUSD)
	}
	others := len(codes)
	for code := range byCurrency {
		if code != currencyCRC && code != currencyUSD {
			codes = append(codes, code)
		}
	}
	sortStrings(codes[others:])
	for _, code := range codes {
		a := byCurrency[code]
		opening := int64(0)
		var counted *int64
		switch code {
		case currencyCRC:
			opening, counted = openingCRC, countedCRC
		case currencyUSD:
			counted = countedUSD
		}
		expected := opening + a.in - a.out + a.added - a.pickups
		c := CurrencySummary{
			Currency: code, Opening: money(opening), CashIn: money(a.in), CashOut: money(a.out),
			Added: money(a.added), Pickups: money(a.pickups), AddedCount: a.addedCount, PickupCount: a.pickupCount,
			Expected: money(expected), NetTotal: money(a.net), ByMethod: []MethodTotal{},
		}
		if counted != nil {
			c.Counted = moneyPtr(*counted)
			c.Difference = moneyPtr(*counted - expected)
		}
		sortStrings(a.order)
		for _, method := range a.order {
			m := *a.methods[method]
			m.Amount = money(a.methodUnits[method])
			c.ByMethod = append(c.ByMethod, m)
		}
		summary.Currencies = append(summary.Currencies, c)
	}
	return summary, nil
}

func sortStrings(values []string) {
	for i := 1; i < len(values); i++ {
		for j := i; j > 0 && values[j] < values[j-1]; j-- {
			values[j], values[j-1] = values[j-1], values[j]
		}
	}
}

func optionalNotes(subject, value string) (*string, error) {
	notes := optionalText(value)
	if notes != nil && (runeCount(*notes) > maxNotesLength || hasControlChars(*notes)) {
		return nil, invalid(subject, "the notes can have up to %d characters", maxNotesLength)
	}
	return notes, nil
}

// canOpenAnother: with the switch off a cashier has one open shift; with it
// on, one per register (pure, tested; invsys #35).
func canOpenAnother(open []invoicecashregister.ShiftS, multiShift bool, registerID int64) error {
	if len(open) == 0 {
		return nil
	}
	if !multiShift {
		return ErrUserHasOpenShift
	}
	for _, shift := range open {
		if shift.CashRegisterID == registerID {
			return ErrRegisterHasOpenShift
		}
	}
	return nil
}

// BOpenShift opens a shift of the user on a register he can use (a second
// one only when the company allows several open shifts per cashier, #35).
func BOpenShift(companyID string, user Requester, registerID int64, input OpenShiftInput) (*ShiftView, error) {
	companyID = strings.TrimSpace(companyID)
	opening, err := input.OpeningCash.cash("openingCash")
	if err != nil {
		return nil, err
	}
	notes, err := optionalNotes("shift", input.Notes)
	if err != nil {
		return nil, err
	}
	if _, err := EnsureDefaultRegister(companyID); err != nil {
		return nil, err
	}
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, fmt.Errorf("database connection error: %w", err)
	}
	all, err := invoicecashregister.SelectRegisters(db, companyID)
	if err != nil {
		return nil, err
	}
	allowed, _, _, err := userRegisters(db, companyID, user)
	if err != nil {
		return nil, err
	}
	if _, err := chooseRegister(allowed, nil, nil, all, &registerID); err != nil {
		return nil, err
	}
	shift := &invoicecashregister.ShiftS{
		CompanyID:      companyID,
		CashRegisterID: registerID,
		UserID:         strings.TrimSpace(user.UID),
		UserLabel:      userLabel(user),
		OpeningCash:    money(opening),
		OpeningNotes:   notes,
	}
	err = dbmanager.WithTx(func(tx *sql.Tx) error {
		if err := ConfirmChoice(tx, companyID, &RegisterChoice{RegisterID: registerID}); err != nil {
			return err
		}
		// invsys #35: one open shift per cashier unless the company allows
		// several (one per register); checked under a lock of the cashier.
		if err := invoicecashregister.LockCashier(tx, companyID, shift.UserID); err != nil {
			return err
		}
		open, err := invoicecashregister.SelectOpenShiftsOfUser(tx, companyID, shift.UserID)
		if err != nil {
			return err
		}
		multiShift, err := invoicecashregister.SelectMultiShift(tx, companyID)
		if err != nil {
			return err
		}
		if err := canOpenAnother(open, multiShift, registerID); err != nil {
			return err
		}
		if len(open) > 0 && !input.ConfirmSecondShift { // #52
			return ErrSecondShiftNotConfirmed
		}
		return shift.Open(tx)
	})
	switch {
	case errors.Is(err, invoicecashregister.ErrRegisterHasOpenShift):
		return nil, ErrRegisterHasOpenShift
	case errors.Is(err, invoicecashregister.ErrUserHasOpenShift):
		return nil, ErrUserHasOpenShift
	case err != nil:
		return nil, err
	}
	return BGetShift(companyID, user, shift.ShiftID)
}

// shiftSummary reads the documents of the shift and builds its summary with
// the given movements.
func shiftSummary(exec dbmanager.Executor, shift *invoicecashregister.ShiftS, movements []invoicecashregister.CashMovementS, countedCRC, countedUSD *int64) (*ShiftSummary, error) {
	totals, err := invoicecashregister.SelectShiftTotals(exec, shift.ShiftID)
	if err != nil {
		return nil, err
	}
	counts, err := invoicecashregister.SelectShiftCounts(exec, shift.ShiftID)
	if err != nil {
		return nil, err
	}
	opening, err := units(shift.OpeningCash)
	if err != nil {
		return nil, err
	}
	summary, err := BuildShiftSummary(opening, totals, counts, movements, countedCRC, countedUSD)
	if err != nil {
		return nil, err
	}
	// invsys #42: every document of the shift.
	list, err := invoicecashregister.SelectShiftDocuments(exec, shift.ShiftID, maxShiftDocuments+1)
	if err != nil {
		return nil, err
	}
	if len(list) > maxShiftDocuments {
		list, summary.DocumentListCut = list[:maxShiftDocuments], true
	}
	summary.DocumentList = list
	return summary, nil
}

// canSee: the cashier of the shift, an owner or a manager.
func canSee(user Requester, shift *invoicecashregister.ShiftS) bool {
	return user.fullAccess() || shift.UserID == strings.TrimSpace(user.UID)
}

// BGetShift returns one shift (an open one with its totals so far).
func BGetShift(companyID string, user Requester, shiftID int64) (*ShiftView, error) {
	companyID = strings.TrimSpace(companyID)
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, fmt.Errorf("database connection error: %w", err)
	}
	shift, err := invoicecashregister.SelectShift(db, companyID, shiftID, false)
	if err != nil {
		return nil, err
	}
	if shift == nil {
		return nil, ErrShiftNotFound
	}
	if !canSee(user, shift) {
		return nil, ErrNotYourShift
	}
	view := &ShiftView{ShiftS: *shift}
	if view.Movements, err = invoicecashregister.SelectMovements(db, companyID, invoicecashregister.MovementFilter{ShiftID: shiftID, Limit: 1000}); err != nil {
		return nil, err
	}
	if shift.Status == invoicecashregister.ShiftOpen {
		if view.LiveSummary, err = shiftSummary(db, shift, view.Movements, nil, nil); err != nil {
			return nil, err
		}
	}
	return view, nil
}

// BCloseShift closes an open shift with the cash count: the cashier, an
// owner or a manager.
func BCloseShift(companyID string, user Requester, shiftID int64, input CloseShiftInput) (*ShiftView, error) {
	companyID = strings.TrimSpace(companyID)
	if input.CountedCash.isEmpty() {
		return nil, invalid("shift", "write the colones counted in the drawer (countedCash)")
	}
	counted, err := input.CountedCash.cash("countedCash")
	if err != nil {
		return nil, err
	}
	var countedUSD *int64
	if !input.CountedCashUSD.isEmpty() {
		value, err := input.CountedCashUSD.cash("countedCashUsd")
		if err != nil {
			return nil, err
		}
		countedUSD = &value
	}
	notes, err := optionalNotes("shift", input.Notes)
	if err != nil {
		return nil, err
	}
	declared, err := declaredAmounts(input.Declared) // invsys #42
	if err != nil {
		return nil, err
	}
	err = dbmanager.WithTx(func(tx *sql.Tx) error {
		// FOR UPDATE: waits for the documents being saved on the shift.
		shift, err := invoicecashregister.SelectShift(tx, companyID, shiftID, true)
		if err != nil {
			return err
		}
		if shift == nil {
			return ErrShiftNotFound
		}
		if !canSee(user, shift) {
			return ErrNotYourShift
		}
		if shift.Status != invoicecashregister.ShiftOpen {
			return ErrShiftClosed
		}
		movements, err := invoicecashregister.SelectMovements(tx, companyID, invoicecashregister.MovementFilter{ShiftID: shiftID, Limit: 1000})
		if err != nil {
			return err
		}
		summary, err := shiftSummary(tx, shift, movements, &counted, countedUSD)
		if err != nil {
			return err
		}
		if err := applyDeclared(summary, declared); err != nil {
			return err
		}
		raw, err := json.Marshal(summary)
		if err != nil {
			return fmt.Errorf("failed to save the shift summary: %w", err)
		}
		crc := summary.Currencies[0] // always CRC first
		shift.ClosedBy = userLabel(user)
		shift.ExpectedCash = &crc.Expected
		shift.CountedCash = crc.Counted
		shift.CashDifference = crc.Difference
		shift.ClosingNotes = notes
		shift.ClosingSummary = raw
		closed, err := shift.Close(tx)
		if err != nil {
			return err
		}
		if !closed {
			return ErrShiftClosed
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return BGetShift(companyID, user, shiftID)
}

// parseDay reads YYYY-MM-DD in Costa Rica time.
func parseDay(value, name string) (*time.Time, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, nil
	}
	day, err := time.ParseInLocation("2006-01-02", value, costaRica)
	if err != nil {
		return nil, invalid("filter", "%s must be a date YYYY-MM-DD", name)
	}
	return &day, nil
}

var costaRica = time.FixedZone("CST", -6*3600)

// BGetShifts lists the shifts: owners and managers all of them, a cashier
// only his own.
func BGetShifts(companyID string, user Requester, input ShiftFilterInput) (*ShiftListView, error) {
	companyID = strings.TrimSpace(companyID)
	filter := invoicecashregister.ShiftFilter{Limit: 200}
	if text := strings.TrimSpace(input.RegisterID); text != "" {
		var id int64
		if _, err := fmt.Sscan(text, &id); err != nil || id <= 0 || fmt.Sprint(id) != text {
			return nil, invalid("filter", "registerId must be a positive number")
		}
		filter.RegisterID = id
	}
	switch status := strings.ToUpper(strings.TrimSpace(input.Status)); status {
	case "", "ALL":
	case invoicecashregister.ShiftOpen, invoicecashregister.ShiftClosed:
		filter.Status = status
	default:
		return nil, invalid("filter", "status must be OPEN, CLOSED or ALL")
	}
	var err error
	if filter.From, err = parseDay(input.DateFrom, "dateFrom"); err != nil {
		return nil, err
	}
	if filter.To, err = parseDay(input.DateTo, "dateTo"); err != nil {
		return nil, err
	}
	if filter.To != nil {
		next := filter.To.AddDate(0, 0, 1)
		filter.To = &next
	}
	if filter.From != nil && filter.To != nil && !filter.From.Before(*filter.To) {
		return nil, invalid("filter", "dateFrom must be before dateTo")
	}
	view := &ShiftListView{OnlyMine: !user.fullAccess()}
	if view.OnlyMine {
		filter.UserID = strings.TrimSpace(user.UID)
	}
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, fmt.Errorf("database connection error: %w", err)
	}
	if view.Shifts, err = invoicecashregister.SelectShifts(db, companyID, filter); err != nil {
		return nil, err
	}
	view.Count = len(view.Shifts)
	return view, nil
}
