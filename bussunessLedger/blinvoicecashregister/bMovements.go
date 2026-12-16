package blinvoicecashregister

import (
	"database/sql"
	"fmt"
	"strings"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
	"github.com/milbertk/invsys/dataBasesLedger/invoicecashregister"
)

// Cash movements of a shift (invsys #33): a cash pickup takes money from
// the drawer to the safe or the main cash ("retiro parcial", "adelanto"),
// cash added puts money in it (coins for change). Both change the expected
// cash of the shift; neither is a document for Hacienda.

const maxHandedToLength = 150

// MovementInput is the body of POST .../shifts/{shiftId}/movements.
type MovementInput struct {
	MovementType string `json:"movementType"` // PICKUP | ADD
	Currency     string `json:"currency"`     // CRC (default) | USD
	Amount       Number `json:"amount"`       // more than 0
	HandedTo     string `json:"handedTo"`     // PICKUP: who takes the money (required); ADD: who brings it
	Notes        string `json:"notes"`
}

// CancelMovementInput is the body of POST .../cash-movements/{movementId}/cancel.
type CancelMovementInput struct {
	Reason string `json:"reason"`
}

// MovementResult is the answer of a new or cancelled movement: the movement
// and its shift with the totals updated.
type MovementResult struct {
	Movement invoicecashregister.CashMovementS `json:"movement"`
	Shift    *ShiftView                        `json:"shift"`
}

// MovementFilterInput are the filters of the list (query string).
type MovementFilterInput struct {
	RegisterID   string
	ShiftID      string
	MovementType string // PICKUP | ADD | "" / ALL
	Status       string // ACTIVE | CANCELLED | "" / ALL
	DateFrom     string // YYYY-MM-DD (Costa Rica time)
	DateTo       string // YYYY-MM-DD
}

// MovementTotal is the sum of the active movements of one type and currency.
type MovementTotal struct {
	MovementType string `json:"movementType"`
	Currency     string `json:"currency"`
	Count        int    `json:"count"`
	Amount       string `json:"amount"`
}

// MovementListView is the answer of GET .../cash-movements.
type MovementListView struct {
	Count     int                                 `json:"count"`
	Movements []invoicecashregister.CashMovementS `json:"movements"`
	Totals    []MovementTotal                     `json:"totals"`   // active ones only
	OnlyMine  bool                                `json:"onlyMine"` // a cashier sees only his shifts
}

// checkedMovement is a valid movement input.
type checkedMovement struct {
	movementType string
	currency     string
	amount       int64
	handedTo     *string
	notes        *string
}

// checkMovement validates a movement input (pure, tested).
func checkMovement(input MovementInput) (*checkedMovement, error) {
	c := &checkedMovement{
		movementType: strings.ToUpper(strings.TrimSpace(input.MovementType)),
		currency:     strings.ToUpper(strings.TrimSpace(input.Currency)),
	}
	if c.movementType != invoicecashregister.MovementPickup && c.movementType != invoicecashregister.MovementAdd {
		return nil, invalid("cash movement", "movementType must be PICKUP or ADD")
	}
	if c.currency == "" {
		c.currency = currencyCRC
	}
	if c.currency != currencyCRC && c.currency != currencyUSD {
		return nil, invalid("cash movement", "currency must be CRC or USD")
	}
	if input.Amount.isEmpty() {
		return nil, invalid("cash movement", "write the amount")
	}
	amount, err := input.Amount.cash("amount")
	if err != nil {
		return nil, err
	}
	if amount <= 0 {
		return nil, invalid("cash movement", "the amount must be more than 0")
	}
	c.amount = amount
	c.handedTo = optionalText(input.HandedTo)
	if c.handedTo != nil && (runeCount(*c.handedTo) > maxHandedToLength || hasControlChars(*c.handedTo)) {
		return nil, invalid("cash movement", "the name of who takes or brings the money can have up to %d characters", maxHandedToLength)
	}
	if c.movementType == invoicecashregister.MovementPickup && c.handedTo == nil {
		return nil, invalid("cash movement", "write who receives the money of the pickup")
	}
	if c.notes, err = optionalNotes("cash movement", input.Notes); err != nil {
		return nil, err
	}
	return c, nil
}

// expectedOf returns the expected cash of a currency in a summary (0 when
// the currency is not there).
func expectedOf(summary *ShiftSummary, currency string) (int64, error) {
	for _, c := range summary.Currencies {
		if c.Currency == currency {
			return units(c.Expected)
		}
	}
	return 0, nil
}

// BAddMovement saves a pickup or cash added on an open shift: its cashier,
// an owner or a manager. A pickup can not be more than the expected cash of
// its currency.
func BAddMovement(companyID string, user Requester, shiftID int64, input MovementInput) (*MovementResult, error) {
	companyID = strings.TrimSpace(companyID)
	checked, err := checkMovement(input)
	if err != nil {
		return nil, err
	}
	movement := &invoicecashregister.CashMovementS{
		CompanyID:    companyID,
		ShiftID:      shiftID,
		MovementType: checked.movementType,
		Currency:     checked.currency,
		Amount:       money(checked.amount),
		HandedTo:     checked.handedTo,
		Notes:        checked.notes,
		CreatedBy:    userLabel(user),
		CreatedByID:  strings.TrimSpace(user.UID),
	}
	err = dbmanager.WithTx(func(tx *sql.Tx) error {
		// FOR UPDATE: one change of the drawer at a time (documents, movements, close).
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
		if checked.movementType == invoicecashregister.MovementPickup {
			current, err := invoicecashregister.SelectMovements(tx, companyID, invoicecashregister.MovementFilter{ShiftID: shiftID, Limit: 1000})
			if err != nil {
				return err
			}
			summary, err := shiftSummary(tx, shift, current, nil, nil)
			if err != nil {
				return err
			}
			expected, err := expectedOf(summary, checked.currency)
			if err != nil {
				return err
			}
			if checked.amount > expected {
				return fmt.Errorf("%w (%s %s)", ErrPickupTooBig, checked.currency, plainMoney(expected))
			}
		}
		movement.CashRegisterID = shift.CashRegisterID
		return movement.Insert(tx)
	})
	if err != nil {
		return nil, err
	}
	return movementResult(companyID, user, movement.MovementID)
}

// BCancelMovement cancels an active movement of an open shift with a reason
// (owners and managers only). The movement stays in the list as cancelled.
func BCancelMovement(companyID string, user Requester, movementID int64, input CancelMovementInput) (*MovementResult, error) {
	companyID = strings.TrimSpace(companyID)
	if !user.fullAccess() {
		return nil, ErrOnlyFullAccess
	}
	reason := optionalText(input.Reason)
	if reason == nil {
		return nil, invalid("cash movement", "write the reason of the cancellation")
	}
	if runeCount(*reason) > maxNotesLength || hasControlChars(*reason) {
		return nil, invalid("cash movement", "the reason can have up to %d characters", maxNotesLength)
	}
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, fmt.Errorf("database connection error: %w", err)
	}
	found, err := invoicecashregister.SelectMovement(db, companyID, movementID, false)
	if err != nil {
		return nil, err
	}
	if found == nil {
		return nil, ErrMovementNotFound
	}
	err = dbmanager.WithTx(func(tx *sql.Tx) error {
		// The shift first (same order as new movements and the close).
		shift, err := invoicecashregister.SelectShift(tx, companyID, found.ShiftID, true)
		if err != nil {
			return err
		}
		if shift == nil {
			return ErrShiftNotFound
		}
		if shift.Status != invoicecashregister.ShiftOpen {
			return ErrShiftClosed
		}
		cancelled, err := invoicecashregister.CancelMovement(tx, companyID, movementID, userLabel(user), *reason)
		if err != nil {
			return err
		}
		if !cancelled {
			return ErrMovementCancelled
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return movementResult(companyID, user, movementID)
}

// movementResult loads a movement and its shift.
func movementResult(companyID string, user Requester, movementID int64) (*MovementResult, error) {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, fmt.Errorf("database connection error: %w", err)
	}
	movement, err := invoicecashregister.SelectMovement(db, companyID, movementID, false)
	if err != nil {
		return nil, err
	}
	if movement == nil {
		return nil, ErrMovementNotFound
	}
	shift, err := BGetShift(companyID, user, movement.ShiftID)
	if err != nil {
		return nil, err
	}
	return &MovementResult{Movement: *movement, Shift: shift}, nil
}

// BGetMovements lists the movements: owners and managers all of them, a
// cashier only those of his shifts.
func BGetMovements(companyID string, user Requester, input MovementFilterInput) (*MovementListView, error) {
	companyID = strings.TrimSpace(companyID)
	filter := invoicecashregister.MovementFilter{Limit: 1000}
	positive := func(text, name string) (int64, error) {
		text = strings.TrimSpace(text)
		if text == "" {
			return 0, nil
		}
		var id int64
		if _, err := fmt.Sscan(text, &id); err != nil || id <= 0 || fmt.Sprint(id) != text {
			return 0, invalid("filter", "%s must be a positive number", name)
		}
		return id, nil
	}
	var err error
	if filter.RegisterID, err = positive(input.RegisterID, "registerId"); err != nil {
		return nil, err
	}
	if filter.ShiftID, err = positive(input.ShiftID, "shiftId"); err != nil {
		return nil, err
	}
	switch value := strings.ToUpper(strings.TrimSpace(input.MovementType)); value {
	case "", "ALL":
	case invoicecashregister.MovementPickup, invoicecashregister.MovementAdd:
		filter.MovementType = value
	default:
		return nil, invalid("filter", "movementType must be PICKUP, ADD or ALL")
	}
	switch value := strings.ToUpper(strings.TrimSpace(input.Status)); value {
	case "", "ALL":
	case invoicecashregister.MovementActive, invoicecashregister.MovementCancelled:
		filter.Status = value
	default:
		return nil, invalid("filter", "status must be ACTIVE, CANCELLED or ALL")
	}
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
	view := &MovementListView{OnlyMine: !user.fullAccess()}
	if view.OnlyMine {
		filter.ShiftUserID = strings.TrimSpace(user.UID)
	}
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, fmt.Errorf("database connection error: %w", err)
	}
	if view.Movements, err = invoicecashregister.SelectMovements(db, companyID, filter); err != nil {
		return nil, err
	}
	view.Count = len(view.Movements)
	if view.Totals, err = movementTotals(view.Movements); err != nil {
		return nil, err
	}
	return view, nil
}

// movementTotals adds up the active movements by type and currency (pure,
// tested): pickups first, then cash added; colones before dollars.
func movementTotals(movements []invoicecashregister.CashMovementS) ([]MovementTotal, error) {
	type key struct{ movementType, currency string }
	sums := map[key]int64{}
	counts := map[key]int{}
	for _, m := range movements {
		if m.Status != invoicecashregister.MovementActive {
			continue
		}
		amount, err := units(m.Amount)
		if err != nil {
			return nil, fmt.Errorf("failed to read the cash movements: %w", err)
		}
		k := key{m.MovementType, m.Currency}
		sums[k] += amount
		counts[k]++
	}
	totals := []MovementTotal{}
	for _, movementType := range []string{invoicecashregister.MovementPickup, invoicecashregister.MovementAdd} {
		for _, currency := range []string{currencyCRC, currencyUSD} {
			k := key{movementType, currency}
			if counts[k] > 0 {
				totals = append(totals, MovementTotal{MovementType: movementType, Currency: currency, Count: counts[k], Amount: money(sums[k])})
			}
		}
	}
	return totals, nil
}

// plainMoney writes units with 2 decimals for messages ("150000.00").
func plainMoney(value int64) string {
	text := money(value)
	return text[:len(text)-3]
}
