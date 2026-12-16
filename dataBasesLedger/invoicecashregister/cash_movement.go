package invoicecashregister

import (
	"database/sql"
	"fmt"
	"strings"
	"time"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
)

// Cash movements of a shift (public.tbl_inv_cash_movement, invsys #33):
// money that leaves the drawer for the safe (PICKUP) or is added to it (ADD)
// without a document. A movement is never deleted: it is cancelled with a
// reason while the shift is open.

// Types and status of a movement.
const (
	MovementPickup    = "PICKUP"
	MovementAdd       = "ADD"
	MovementActive    = "ACTIVE"
	MovementCancelled = "CANCELLED"
)

// CashMovementS represents one row of public.tbl_inv_cash_movement, with the
// register and branch (read only). Amount is an exact text (NUMERIC::text).
type CashMovementS struct {
	MovementID     int64      `json:"movementId"`
	CompanyID      string     `json:"-"`
	ShiftID        int64      `json:"shiftId"`
	CashRegisterID int64      `json:"cashRegisterId"`
	RegisterName   string     `json:"registerName"` // from the register
	BranchCode     string     `json:"branchCode"`   // from the branch
	BranchName     string     `json:"branchName"`   // from the branch
	TerminalCode   string     `json:"terminalCode"` // from the register
	ShiftUserLabel *string    `json:"shiftUserLabel"`
	MovementType   string     `json:"movementType"`
	Currency       string     `json:"currency"`
	Amount         string     `json:"amount"`
	HandedTo       *string    `json:"handedTo"`
	Notes          *string    `json:"notes"`
	Status         string     `json:"status"`
	CreatedBy      *string    `json:"createdBy"`
	CreatedByID    string     `json:"-"`
	CreatedAt      time.Time  `json:"createdAt"`
	CancelledBy    *string    `json:"cancelledBy"`
	CancelledAt    *time.Time `json:"cancelledAt"`
	CancelReason   *string    `json:"cancelReason"`
}

const movementColumns = `
	m.movement_id, m.company_id, m.shift_id, m.cash_register_id, r.name, b.branch_code, b.name, r.terminal_code,
	s.user_label, m.movement_type, m.currency, m.amount::text, m.handed_to, m.notes, m.status,
	m.created_by, m.created_by_id, m.created_at, m.cancelled_by, m.cancelled_at, m.cancel_reason`

const movementFrom = `
	FROM public.tbl_inv_cash_movement m
	JOIN public.tbl_inv_cash_shift s ON s.shift_id = m.shift_id
	JOIN public.tbl_inv_cash_register r ON r.cash_register_id = m.cash_register_id
	JOIN public.tbl_inv_branch b ON b.branch_id = r.branch_id`

func scanMovement(row scanner, m *CashMovementS) error {
	return row.Scan(&m.MovementID, &m.CompanyID, &m.ShiftID, &m.CashRegisterID, &m.RegisterName, &m.BranchCode,
		&m.BranchName, &m.TerminalCode, &m.ShiftUserLabel, &m.MovementType, &m.Currency, &m.Amount, &m.HandedTo,
		&m.Notes, &m.Status, &m.CreatedBy, &m.CreatedByID, &m.CreatedAt, &m.CancelledBy, &m.CancelledAt, &m.CancelReason)
}

// MovementFilter selects movements in the list (empty fields = any).
type MovementFilter struct {
	ShiftID      int64
	RegisterID   int64
	ShiftUserID  string // only the movements of the shifts of this cashier
	MovementType string
	Status       string
	From         *time.Time // created at or after
	To           *time.Time // created before
	Limit        int
}

// SelectMovements returns the movements of the company, oldest first.
func SelectMovements(exec dbmanager.Executor, companyID string, f MovementFilter) ([]CashMovementS, error) {
	where := []string{"m.company_id = $1"}
	args := []any{strings.TrimSpace(companyID)}
	add := func(condition string, value any) {
		args = append(args, value)
		where = append(where, fmt.Sprintf(condition, len(args)))
	}
	if f.ShiftID > 0 {
		add("m.shift_id = $%d", f.ShiftID)
	}
	if f.RegisterID > 0 {
		add("m.cash_register_id = $%d", f.RegisterID)
	}
	if strings.TrimSpace(f.ShiftUserID) != "" {
		add("s.user_id = $%d", strings.TrimSpace(f.ShiftUserID))
	}
	if f.MovementType != "" {
		add("m.movement_type = $%d", f.MovementType)
	}
	if f.Status != "" {
		add("m.status = $%d", f.Status)
	}
	if f.From != nil {
		add("m.created_at >= $%d", *f.From)
	}
	if f.To != nil {
		add("m.created_at < $%d", *f.To)
	}
	limit := f.Limit
	if limit <= 0 || limit > 1000 {
		limit = 500
	}
	rows, err := exec.Query(`SELECT `+movementColumns+movementFrom+`
		WHERE `+strings.Join(where, " AND ")+`
		ORDER BY m.created_at, m.movement_id
		LIMIT `+fmt.Sprint(limit), args...)
	if err != nil {
		return nil, fmt.Errorf("failed to select cash movements: %w", err)
	}
	defer rows.Close()
	movements := []CashMovementS{}
	for rows.Next() {
		var m CashMovementS
		if err := scanMovement(rows, &m); err != nil {
			return nil, fmt.Errorf("failed to read cash movement: %w", err)
		}
		movements = append(movements, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read cash movements: %w", err)
	}
	return movements, nil
}

// SelectMovement loads one movement of the company, or (nil, nil). forUpdate
// locks the movement row until the end of the transaction.
func SelectMovement(exec dbmanager.Executor, companyID string, movementID int64, forUpdate bool) (*CashMovementS, error) {
	lock := ""
	if forUpdate {
		lock = " FOR UPDATE OF m"
	}
	var m CashMovementS
	err := scanMovement(exec.QueryRow(`SELECT `+movementColumns+movementFrom+`
		WHERE m.movement_id = $1 AND m.company_id = $2`+lock, movementID, strings.TrimSpace(companyID)), &m)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to select cash movement: %w", err)
	}
	return &m, nil
}

// Insert saves the movement (CompanyID, ShiftID, CashRegisterID, MovementType,
// Currency, Amount, HandedTo, Notes, CreatedBy, CreatedByID) and fills
// MovementID, Status and CreatedAt.
func (m *CashMovementS) Insert(exec dbmanager.Executor) error {
	err := exec.QueryRow(`
		INSERT INTO public.tbl_inv_cash_movement
			(company_id, shift_id, cash_register_id, movement_type, currency, amount, handed_to, notes, created_by, created_by_id)
		VALUES ($1, $2, $3, $4, $5, $6::numeric, $7, $8, $9, $10)
		RETURNING movement_id, status, created_at`,
		strings.TrimSpace(m.CompanyID), m.ShiftID, m.CashRegisterID, m.MovementType, m.Currency, m.Amount,
		m.HandedTo, m.Notes, m.CreatedBy, m.CreatedByID,
	).Scan(&m.MovementID, &m.Status, &m.CreatedAt)
	if err != nil {
		return fmt.Errorf("failed to save cash movement: %w", err)
	}
	return nil
}

// CancelMovement marks an ACTIVE movement as CANCELLED with the reason. false when it
// was not active any more.
func CancelMovement(exec dbmanager.Executor, companyID string, movementID int64, by *string, reason string) (bool, error) {
	result, err := exec.Exec(`
		UPDATE public.tbl_inv_cash_movement SET
			status = 'CANCELLED', cancelled_by = $3, cancelled_at = now(), cancel_reason = $4
		WHERE movement_id = $1 AND company_id = $2 AND status = 'ACTIVE'`,
		movementID, strings.TrimSpace(companyID), by, reason,
	)
	if err != nil {
		return false, fmt.Errorf("failed to cancel cash movement: %w", err)
	}
	n, _ := result.RowsAffected()
	return n > 0, nil
}
