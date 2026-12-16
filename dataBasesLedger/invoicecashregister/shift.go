package invoicecashregister

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
)

// Cashier shifts (public.tbl_inv_cash_shift). A shift opens with the cash
// in the drawer and closes with a cash count; the documents issued on the
// register while it is open are linked to it (tbl_inv_issued_document.shift_id).

// Status of a shift.
const (
	ShiftOpen   = "OPEN"
	ShiftClosed = "CLOSED"
)

// ErrRegisterHasOpenShift: the register already has an open shift.
var ErrRegisterHasOpenShift = errors.New("the cash register already has an open shift")

// ErrUserHasOpenShift: the user already has an open shift in the company.
var ErrUserHasOpenShift = errors.New("the user already has an open shift")

// ShiftS represents one row of public.tbl_inv_cash_shift, with the register
// and branch (read only). Amounts are exact texts (NUMERIC::text).
type ShiftS struct {
	ShiftID        int64           `json:"shiftId"`
	CompanyID      string          `json:"-"`
	CashRegisterID int64           `json:"cashRegisterId"`
	RegisterName   string          `json:"registerName"` // from the register
	BranchCode     string          `json:"branchCode"`   // from the branch
	BranchName     string          `json:"branchName"`   // from the branch (invsys #33)
	TerminalCode   string          `json:"terminalCode"` // from the register
	UserID         string          `json:"userId"`
	UserLabel      *string         `json:"userLabel"`
	Status         string          `json:"status"`
	OpenedAt       time.Time       `json:"openedAt"`
	OpeningCash    string          `json:"openingCash"`
	OpeningNotes   *string         `json:"openingNotes"`
	ClosedAt       *time.Time      `json:"closedAt"`
	ClosedBy       *string         `json:"closedBy"`
	ExpectedCash   *string         `json:"expectedCash"`
	CountedCash    *string         `json:"countedCash"`
	CashDifference *string         `json:"cashDifference"`
	ClosingNotes   *string         `json:"closingNotes"`
	ClosingSummary json.RawMessage `json:"closingSummary"`
	DocumentCount  int             `json:"documentCount"` // documents linked to the shift
	AutoOpened     bool            `json:"autoOpened"`    // invsys #51: opened by a document
}

const shiftColumns = `
	s.shift_id, s.company_id, s.cash_register_id, r.name, b.branch_code, b.name, r.terminal_code,
	s.user_id, s.user_label, s.status, s.opened_at, s.opening_cash::text, s.opening_notes,
	s.closed_at, s.closed_by, s.expected_cash::text, s.counted_cash::text, s.cash_difference::text,
	s.closing_notes, s.closing_summary,
	(SELECT count(*) FROM public.tbl_inv_issued_document d WHERE d.shift_id = s.shift_id), s.auto_opened`

const shiftFrom = `
	FROM public.tbl_inv_cash_shift s
	JOIN public.tbl_inv_cash_register r ON r.cash_register_id = s.cash_register_id
	JOIN public.tbl_inv_branch b ON b.branch_id = r.branch_id`

func scanShift(row scanner, s *ShiftS) error {
	var summary []byte
	if err := row.Scan(&s.ShiftID, &s.CompanyID, &s.CashRegisterID, &s.RegisterName, &s.BranchCode, &s.BranchName, &s.TerminalCode,
		&s.UserID, &s.UserLabel, &s.Status, &s.OpenedAt, &s.OpeningCash, &s.OpeningNotes,
		&s.ClosedAt, &s.ClosedBy, &s.ExpectedCash, &s.CountedCash, &s.CashDifference,
		&s.ClosingNotes, &summary, &s.DocumentCount, &s.AutoOpened); err != nil {
		return err
	}
	if len(summary) > 0 {
		s.ClosingSummary = json.RawMessage(summary)
	}
	return nil
}

func selectOneShift(exec dbmanager.Executor, where, lock string, args ...any) (*ShiftS, error) {
	var s ShiftS
	err := scanShift(exec.QueryRow(`SELECT `+shiftColumns+shiftFrom+` WHERE `+where+lock, args...), &s)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to select shift: %w", err)
	}
	return &s, nil
}

// SelectShift loads one shift of the company, or (nil, nil). forUpdate locks
// the shift row until the end of the transaction.
func SelectShift(exec dbmanager.Executor, companyID string, shiftID int64, forUpdate bool) (*ShiftS, error) {
	lock := ""
	if forUpdate {
		lock = " FOR UPDATE OF s"
	}
	return selectOneShift(exec, `s.shift_id = $1 AND s.company_id = $2`, lock, shiftID, strings.TrimSpace(companyID))
}

// SelectOpenShiftsOfUser returns the open shifts of the user in the company,
// newest first (more than one only when the company allows several, #35).
func SelectOpenShiftsOfUser(exec dbmanager.Executor, companyID, userID string) ([]ShiftS, error) {
	rows, err := exec.Query(`SELECT `+shiftColumns+shiftFrom+`
		WHERE s.company_id = $1 AND s.user_id = $2 AND s.status = 'OPEN'
		ORDER BY s.opened_at DESC, s.shift_id DESC`,
		strings.TrimSpace(companyID), strings.TrimSpace(userID))
	if err != nil {
		return nil, fmt.Errorf("failed to select the open shifts: %w", err)
	}
	defer rows.Close()
	shifts := []ShiftS{}
	for rows.Next() {
		var s ShiftS
		if err := scanShift(rows, &s); err != nil {
			return nil, fmt.Errorf("failed to read an open shift: %w", err)
		}
		shifts = append(shifts, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read the open shifts: %w", err)
	}
	return shifts, nil
}

// LockCashier serialises the opening of shifts of one cashier until the end
// of the transaction (invsys #35: the rule "one open shift per cashier" is
// checked by invsys, not by a unique index, so two clicks at the same moment
// wait for each other).
func LockCashier(exec dbmanager.Executor, companyID, userID string) error {
	if _, err := exec.Exec(`SELECT pg_advisory_xact_lock(hashtext($1), hashtext($2))`,
		"cashier:"+strings.TrimSpace(companyID), strings.TrimSpace(userID)); err != nil {
		return fmt.Errorf("failed to lock the cashier: %w", err)
	}
	return nil
}

// SelectOpenShiftOfRegister returns the open shift of the register, or (nil, nil).
func SelectOpenShiftOfRegister(exec dbmanager.Executor, registerID int64) (*ShiftS, error) {
	return selectOneShift(exec, `s.cash_register_id = $1 AND s.status = 'OPEN'`, "", registerID)
}

// ShiftFilter selects shifts in the list (empty fields = any).
type ShiftFilter struct {
	RegisterID int64
	UserID     string // only the shifts of this cashier
	Status     string
	From       *time.Time // opened at or after
	To         *time.Time // opened before
	Limit      int
}

// SelectShifts returns the shifts of the company, newest first.
func SelectShifts(exec dbmanager.Executor, companyID string, f ShiftFilter) ([]ShiftS, error) {
	where := []string{"s.company_id = $1"}
	args := []any{strings.TrimSpace(companyID)}
	add := func(condition string, value any) {
		args = append(args, value)
		where = append(where, fmt.Sprintf(condition, len(args)))
	}
	if f.RegisterID > 0 {
		add("s.cash_register_id = $%d", f.RegisterID)
	}
	if strings.TrimSpace(f.UserID) != "" {
		add("s.user_id = $%d", strings.TrimSpace(f.UserID))
	}
	if f.Status != "" {
		add("s.status = $%d", f.Status)
	}
	if f.From != nil {
		add("s.opened_at >= $%d", *f.From)
	}
	if f.To != nil {
		add("s.opened_at < $%d", *f.To)
	}
	limit := f.Limit
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	rows, err := exec.Query(`SELECT `+shiftColumns+shiftFrom+`
		WHERE `+strings.Join(where, " AND ")+`
		ORDER BY s.opened_at DESC, s.shift_id DESC
		LIMIT `+fmt.Sprint(limit), args...)
	if err != nil {
		return nil, fmt.Errorf("failed to select shifts: %w", err)
	}
	defer rows.Close()
	shifts := []ShiftS{}
	for rows.Next() {
		var s ShiftS
		if err := scanShift(rows, &s); err != nil {
			return nil, fmt.Errorf("failed to read shift: %w", err)
		}
		shifts = append(shifts, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read shifts: %w", err)
	}
	return shifts, nil
}

// Open inserts the shift (CompanyID, CashRegisterID, UserID, UserLabel,
// OpeningCash, OpeningNotes) and fills ShiftID and OpenedAt.
// ErrRegisterHasOpenShift / ErrUserHasOpenShift when one is already open.
func (s *ShiftS) Open(exec dbmanager.Executor) error {
	err := exec.QueryRow(`
		INSERT INTO public.tbl_inv_cash_shift (company_id, cash_register_id, user_id, user_label, status, opening_cash, opening_notes, auto_opened)
		VALUES ($1, $2, $3, $4, 'OPEN', $5::numeric, $6, $7)
		RETURNING shift_id, opened_at`,
		strings.TrimSpace(s.CompanyID), s.CashRegisterID, s.UserID, s.UserLabel, s.OpeningCash, s.OpeningNotes, s.AutoOpened,
	).Scan(&s.ShiftID, &s.OpenedAt)
	switch {
	case isConstraint(err, "ux_inv_cash_shift_open_register"):
		return ErrRegisterHasOpenShift
	case isConstraint(err, "ux_inv_cash_shift_open_user"):
		return ErrUserHasOpenShift
	case err != nil:
		return fmt.Errorf("failed to open shift: %w", err)
	}
	s.Status = ShiftOpen
	return nil
}

// Close saves the cash count of an OPEN shift (ShiftID + CompanyID,
// ClosedBy, ExpectedCash, CountedCash, CashDifference, ClosingNotes,
// ClosingSummary). false when the shift is not open any more.
func (s *ShiftS) Close(exec dbmanager.Executor) (bool, error) {
	summary := []byte(s.ClosingSummary)
	if len(summary) == 0 {
		summary = nil
	}
	result, err := exec.Exec(`
		UPDATE public.tbl_inv_cash_shift SET
			status = 'CLOSED', closed_at = now(), closed_by = $3,
			expected_cash = $4::numeric, counted_cash = $5::numeric, cash_difference = $6::numeric,
			closing_notes = $7, closing_summary = $8::jsonb
		WHERE shift_id = $1 AND company_id = $2 AND status = 'OPEN'`,
		s.ShiftID, strings.TrimSpace(s.CompanyID), s.ClosedBy,
		s.ExpectedCash, s.CountedCash, s.CashDifference, s.ClosingNotes, summary,
	)
	if err != nil {
		return false, fmt.Errorf("failed to close shift: %w", err)
	}
	n, _ := result.RowsAffected()
	return n > 0, nil
}

// ShiftTotalS is one group of the payments of the documents of a shift
// (since invsys #27 one document with two payment methods is in two groups).
type ShiftTotalS struct {
	DocumentType  string `json:"documentType"`
	Category      string `json:"category"`
	Currency      string `json:"currency"`
	SaleCondition string `json:"saleCondition"`
	PaymentMethod string `json:"paymentMethod"` // "" when the document has no payment
	Rejected      bool   `json:"rejected"`      // rejected by Hacienda
	Count         int    `json:"count"`         // documents in the group
	Total         string `json:"total"`         // exact text: the payments (or the totals without payment)
}

// SelectShiftTotals groups the payments of the documents of the shift by
// document type, category, currency, sale condition, payment method and
// rejected / not rejected. Documents without payments (on credit) are one
// group with their totals and payment method "".
func SelectShiftTotals(exec dbmanager.Executor, shiftID int64) ([]ShiftTotalS, error) {
	rows, err := exec.Query(`
		SELECT d.document_type, d.category, d.currency, d.sale_condition, p.payment_method,
		       d.hacienda_status = 'REJECTED', count(DISTINCT d.issued_id), sum(p.amount)::text
		FROM public.tbl_inv_issued_document d
		JOIN public.tbl_inv_issued_payment p ON p.issued_id = d.issued_id
		WHERE d.shift_id = $1
		GROUP BY 1, 2, 3, 4, 5, 6
		UNION ALL
		SELECT d.document_type, d.category, d.currency, d.sale_condition, '',
		       d.hacienda_status = 'REJECTED', count(*), sum(d.total)::text
		FROM public.tbl_inv_issued_document d
		WHERE d.shift_id = $1
		  AND NOT EXISTS (SELECT 1 FROM public.tbl_inv_issued_payment p WHERE p.issued_id = d.issued_id)
		GROUP BY 1, 2, 3, 4, 5, 6
		ORDER BY 1, 2, 3, 4, 5, 6
	`, shiftID)
	if err != nil {
		return nil, fmt.Errorf("failed to total the shift: %w", err)
	}
	defer rows.Close()
	totals := []ShiftTotalS{}
	for rows.Next() {
		var t ShiftTotalS
		if err := rows.Scan(&t.DocumentType, &t.Category, &t.Currency, &t.SaleCondition, &t.PaymentMethod,
			&t.Rejected, &t.Count, &t.Total); err != nil {
			return nil, fmt.Errorf("failed to read the shift totals: %w", err)
		}
		totals = append(totals, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read the shift totals: %w", err)
	}
	return totals, nil
}

// ShiftCountS counts the documents of a shift.
type ShiftCountS struct {
	Documents int
	Rejected  int
}

// SelectShiftCounts counts the documents of the shift and the rejected ones.
func SelectShiftCounts(exec dbmanager.Executor, shiftID int64) (ShiftCountS, error) {
	var c ShiftCountS
	if err := exec.QueryRow(`
		SELECT count(*), count(*) FILTER (WHERE hacienda_status = 'REJECTED')
		FROM public.tbl_inv_issued_document WHERE shift_id = $1
	`, shiftID).Scan(&c.Documents, &c.Rejected); err != nil {
		return c, fmt.Errorf("failed to count the documents of the shift: %w", err)
	}
	return c, nil
}

// LockShiftForIssue reads the status of the shift, locking it (FOR SHARE)
// until the document is saved, so it is not closed in the middle (the close
// locks it FOR UPDATE). found=false when it does not exist.
func LockShiftForIssue(exec dbmanager.Executor, shiftID int64) (status string, found bool, err error) {
	err = exec.QueryRow(`
		SELECT status FROM public.tbl_inv_cash_shift WHERE shift_id = $1 FOR SHARE
	`, shiftID).Scan(&status)
	if err == sql.ErrNoRows {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("failed to check the shift: %w", err)
	}
	return status, true, nil
}

// ShiftDocumentS is one document of a shift for the cash closing (invsys #42).
type ShiftDocumentS struct {
	IssuedID       int64     `json:"issuedId"`
	CreatedAt      time.Time `json:"createdAt"`
	DocumentType   string    `json:"documentType"`
	Category       string    `json:"category"`
	Consecutive    *string   `json:"consecutive"`
	InternalNumber int64     `json:"internalNumber"`
	Customer       *string   `json:"customer"` // receiver name (nil = without customer)
	Currency       string    `json:"currency"`
	SaleCondition  string    `json:"saleCondition"`
	Methods        []string  `json:"methods"` // payment methods ([] = on credit / without payment)
	Total          string    `json:"total"`
	Rejected       bool      `json:"rejected"` // rejected by Hacienda: listed, never summed
}

// SelectShiftDocuments returns the documents of the shift, oldest first (up
// to limit; more = the list is cut).
func SelectShiftDocuments(exec dbmanager.Executor, shiftID int64, limit int) ([]ShiftDocumentS, error) {
	rows, err := exec.Query(`
		SELECT d.issued_id, d.created_at, d.document_type, d.category, d.consecutive, COALESCE(d.internal_number, 0),
		       NULLIF(btrim(COALESCE(d.receiver_name, '')), ''), d.currency, COALESCE(d.sale_condition, ''),
		       COALESCE((SELECT string_agg(DISTINCT p.payment_method, ',' ORDER BY p.payment_method)
		                 FROM public.tbl_inv_issued_payment p WHERE p.issued_id = d.issued_id), ''),
		       d.total::text, d.hacienda_status = 'REJECTED'
		FROM public.tbl_inv_issued_document d
		WHERE d.shift_id = $1
		ORDER BY d.created_at, d.issued_id
		LIMIT $2`, shiftID, limit)
	if err != nil {
		return nil, fmt.Errorf("failed to list the documents of the shift: %w", err)
	}
	defer rows.Close()
	list := []ShiftDocumentS{}
	for rows.Next() {
		var d ShiftDocumentS
		var methods string
		if err := rows.Scan(&d.IssuedID, &d.CreatedAt, &d.DocumentType, &d.Category, &d.Consecutive, &d.InternalNumber,
			&d.Customer, &d.Currency, &d.SaleCondition, &methods, &d.Total, &d.Rejected); err != nil {
			return nil, fmt.Errorf("failed to read a document of the shift: %w", err)
		}
		d.Methods = []string{}
		for _, m := range strings.Split(methods, ",") {
			if m = strings.TrimSpace(m); m != "" {
				d.Methods = append(d.Methods, m)
			}
		}
		list = append(list, d)
	}
	return list, rows.Err()
}
