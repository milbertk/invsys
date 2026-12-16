package blinvoicereport

import (
	"encoding/json"
	"time"

	"github.com/milbertk/invsys/bussunessLedger/blinvoicecashregister"
	"github.com/milbertk/invsys/dataBasesLedger/invoicecashregister"
)

// Cash shifts report: the shifts opened in the period with the cash of each
// currency (expected, counted, difference, pickups and cash added). A closed
// shift uses the summary saved with its close; an open one its totals so far.
// Always by currency: cash is counted per currency.

// ShiftCurrency is the cash of one currency in a shift.
type ShiftCurrency struct {
	Currency    string  `json:"currency"`
	Opening     string  `json:"opening"`
	CashIn      string  `json:"cashIn"`
	CashOut     string  `json:"cashOut"`
	Added       string  `json:"added"`
	Pickups     string  `json:"pickups"`
	AddedCount  int     `json:"addedCount"`
	PickupCount int     `json:"pickupCount"`
	Expected    string  `json:"expected"`
	Counted     *string `json:"counted"`    // nil: open shift
	Difference  *string `json:"difference"` // counted - expected
	NetTotal    string  `json:"netTotal"`   // every payment method, net
}

// ShiftRow is one shift of the report.
type ShiftRow struct {
	ShiftID      int64           `json:"shiftId"`
	RegisterID   int64           `json:"registerId"`
	RegisterName string          `json:"registerName"`
	BranchCode   string          `json:"branchCode"`
	BranchName   string          `json:"branchName"`
	TerminalCode string          `json:"terminalCode"`
	UserID       string          `json:"userId"`
	Cashier      string          `json:"cashier"`
	Status       string          `json:"status"` // OPEN | CLOSED
	OpenedAt     time.Time       `json:"openedAt"`
	ClosedAt     *time.Time      `json:"closedAt"`
	Documents    int             `json:"documents"`
	Rejected     int             `json:"rejected"`
	Currencies   []ShiftCurrency `json:"currencies"`
}

// ShiftTotal adds the shifts of one currency (counted and difference only
// of the closed shifts).
type ShiftTotal struct {
	Currency   string `json:"currency"`
	Shifts     int    `json:"shifts"`
	Closed     int    `json:"closed"`
	Expected   string `json:"expected"`
	Counted    string `json:"counted"`
	Difference string `json:"difference"`
	Pickups    string `json:"pickups"`
	Added      string `json:"added"`
}

// ShiftsReport is the cash shifts report.
type ShiftsReport struct {
	Header
	Count  int          `json:"count"`
	Limit  bool         `json:"limit"` // the newest MaxShifts shifts only
	Rows   []ShiftRow   `json:"rows"`
	Totals []ShiftTotal `json:"totals"`
}

// MaxShifts: shifts of one report.
const MaxShifts = 500

// shiftCurrencies reads the currencies of a shift summary (pure, tested).
// A summary of the first version (before #27) has no currencies: the
// colones columns of the shift are used.
func shiftCurrencies(shift invoicecashregister.ShiftS, summary *blinvoicecashregister.ShiftSummary) ([]ShiftCurrency, int, int) {
	list := []ShiftCurrency{}
	documents, rejected := shift.DocumentCount, 0
	if summary != nil {
		documents, rejected = summary.DocumentCount, summary.RejectedCount
		for _, c := range summary.Currencies {
			list = append(list, ShiftCurrency{
				Currency: c.Currency, Opening: zeroIfEmpty(c.Opening), CashIn: zeroIfEmpty(c.CashIn),
				CashOut: zeroIfEmpty(c.CashOut), Added: zeroIfEmpty(c.Added), Pickups: zeroIfEmpty(c.Pickups),
				AddedCount: c.AddedCount, PickupCount: c.PickupCount, Expected: zeroIfEmpty(c.Expected),
				Counted: c.Counted, Difference: c.Difference, NetTotal: zeroIfEmpty(c.NetTotal),
			})
		}
	}
	if len(list) == 0 {
		expected := shift.OpeningCash
		if shift.ExpectedCash != nil {
			expected = *shift.ExpectedCash
		}
		list = append(list, ShiftCurrency{
			Currency: "CRC", Opening: zeroIfEmpty(shift.OpeningCash), CashIn: money(0), CashOut: money(0),
			Added: money(0), Pickups: money(0), Expected: zeroIfEmpty(expected), Counted: shift.CountedCash,
			Difference: shift.CashDifference, NetTotal: money(0),
		})
	}
	return list, documents, rejected
}

func zeroIfEmpty(text string) string {
	if text == "" {
		return money(0)
	}
	return text
}

// buildShifts adds the totals per currency (pure, tested).
func buildShifts(header Header, rows []ShiftRow, limited bool) (*ShiftsReport, error) {
	report := &ShiftsReport{Header: header, Rows: rows, Limit: limited, Totals: []ShiftTotal{}}
	type acc struct {
		shifts, closed                             int
		expected, counted, difference, pick, added int64
	}
	totals := map[string]*acc{}
	for _, row := range rows {
		for _, c := range row.Currencies {
			t := totals[c.Currency]
			if t == nil {
				t = &acc{}
				totals[c.Currency] = t
			}
			values := [3]int64{}
			for i, text := range []string{c.Expected, c.Pickups, c.Added} {
				value, err := units(text)
				if err != nil {
					return nil, err
				}
				values[i] = value
			}
			t.shifts++
			t.expected += values[0]
			t.pick += values[1]
			t.added += values[2]
			if row.Status == invoicecashregister.ShiftClosed && c.Counted != nil {
				counted, err := units(*c.Counted)
				if err != nil {
					return nil, err
				}
				difference := int64(0)
				if c.Difference != nil {
					if difference, err = units(*c.Difference); err != nil {
						return nil, err
					}
				}
				t.closed++
				t.counted += counted
				t.difference += difference
			}
		}
	}
	for _, currency := range sortedCurrencies(totals) {
		t := totals[currency]
		report.Totals = append(report.Totals, ShiftTotal{Currency: currency, Shifts: t.shifts, Closed: t.closed,
			Expected: money(t.expected), Counted: money(t.counted), Difference: money(t.difference),
			Pickups: money(t.pick), Added: money(t.added)})
	}
	report.Count = len(rows)
	return report, nil
}

// shiftRow builds one row from the shift and its summary.
func shiftRow(shift invoicecashregister.ShiftS, summary *blinvoicecashregister.ShiftSummary) ShiftRow {
	currencies, documents, rejected := shiftCurrencies(shift, summary)
	return ShiftRow{
		ShiftID: shift.ShiftID, RegisterID: shift.CashRegisterID, RegisterName: shift.RegisterName,
		BranchCode: shift.BranchCode, BranchName: shift.BranchName, TerminalCode: shift.TerminalCode,
		UserID: shift.UserID, Cashier: labelOf(shift.UserLabel), Status: shift.Status, OpenedAt: shift.OpenedAt,
		ClosedAt: shift.ClosedAt, Documents: documents, Rejected: rejected, Currencies: currencies,
	}
}

// closedSummary reads the summary saved with the close (nil when empty).
func closedSummary(raw json.RawMessage) (*blinvoicecashregister.ShiftSummary, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var summary blinvoicecashregister.ShiftSummary
	if err := json.Unmarshal(raw, &summary); err != nil {
		return nil, err
	}
	return &summary, nil
}
