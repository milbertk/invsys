package invoicecashregister

import (
	"database/sql"
	"fmt"
	"strings"
	"time"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
)

// CashRegisterS represents one row of public.tbl_inv_cash_register, with the
// code and name of its branch (read only).
type CashRegisterS struct {
	CashRegisterID int64  `json:"cashRegisterId"`
	CompanyID      string `json:"-"`
	BranchID       int64  `json:"branchId"`
	BranchCode     string `json:"branchCode"` // from the branch
	BranchName     string `json:"branchName"` // from the branch
	BranchStatus   string `json:"branchStatus"`
	TerminalCode   string `json:"terminalCode"`
	Name           string `json:"name"`
	IsDefault      bool   `json:"isDefault"`
	Status         string `json:"status"`
	// ShiftControl (invsys #51): a sale opens the shift of the user
	// automatically and the register is only his until it is closed.
	ShiftControl bool      `json:"shiftControl"`
	CreatedBy    *string   `json:"-"`
	UpdatedBy    *string   `json:"-"`
	CreatedAt    time.Time `json:"createdAt"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

const registerColumns = `
	r.cash_register_id, r.company_id, r.branch_id, b.branch_code, b.name, b.status, r.terminal_code, r.name,
	r.is_default, r.status, r.created_by, r.updated_by, r.created_at, r.updated_at, r.shift_control`

const registerFrom = `
	FROM public.tbl_inv_cash_register r
	JOIN public.tbl_inv_branch b ON b.branch_id = r.branch_id`

func scanRegister(row scanner, r *CashRegisterS) error {
	return row.Scan(&r.CashRegisterID, &r.CompanyID, &r.BranchID, &r.BranchCode, &r.BranchName, &r.BranchStatus,
		&r.TerminalCode, &r.Name, &r.IsDefault, &r.Status, &r.CreatedBy, &r.UpdatedBy, &r.CreatedAt, &r.UpdatedAt, &r.ShiftControl)
}

func selectRegisters(exec dbmanager.Executor, where string, args ...any) ([]CashRegisterS, error) {
	rows, err := exec.Query(`SELECT `+registerColumns+registerFrom+` WHERE `+where+`
		ORDER BY b.branch_code, r.terminal_code LIMIT 2000`, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to select cash registers: %w", err)
	}
	defer rows.Close()
	registers := []CashRegisterS{}
	for rows.Next() {
		var r CashRegisterS
		if err := scanRegister(rows, &r); err != nil {
			return nil, fmt.Errorf("failed to read cash register: %w", err)
		}
		registers = append(registers, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read cash registers: %w", err)
	}
	return registers, nil
}

// SelectRegisters returns the registers of the company ordered by branch and code.
func SelectRegisters(exec dbmanager.Executor, companyID string) ([]CashRegisterS, error) {
	return selectRegisters(exec, `r.company_id = $1`, strings.TrimSpace(companyID))
}

// SelectRegister loads one register of the company; (nil, nil) when it does
// not exist there. forUpdate locks the row until the end of the transaction.
func SelectRegister(exec dbmanager.Executor, companyID string, registerID int64, forUpdate bool) (*CashRegisterS, error) {
	lock := ""
	if forUpdate {
		lock = " FOR UPDATE OF r"
	}
	var r CashRegisterS
	err := scanRegister(exec.QueryRow(`SELECT `+registerColumns+registerFrom+`
		WHERE r.cash_register_id = $1 AND r.company_id = $2`+lock,
		registerID, strings.TrimSpace(companyID)), &r)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to select cash register: %w", err)
	}
	return &r, nil
}

// SelectDefaultRegister returns the default register of the company, or (nil, nil).
func SelectDefaultRegister(exec dbmanager.Executor, companyID string) (*CashRegisterS, error) {
	var r CashRegisterS
	err := scanRegister(exec.QueryRow(`SELECT `+registerColumns+registerFrom+`
		WHERE r.company_id = $1 AND r.is_default`, strings.TrimSpace(companyID)), &r)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to select the default cash register: %w", err)
	}
	return &r, nil
}

// Insert creates the register; ErrDuplicateCode when the branch already has
// that code. The caller clears the other default first.
func (r *CashRegisterS) Insert(exec dbmanager.Executor) error {
	var id int64
	err := exec.QueryRow(`
		INSERT INTO public.tbl_inv_cash_register (company_id, branch_id, terminal_code, name, is_default, status, created_by, updated_by, shift_control)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $7, $8)
		RETURNING cash_register_id`,
		strings.TrimSpace(r.CompanyID), r.BranchID, r.TerminalCode, r.Name, r.IsDefault, r.Status, r.CreatedBy, r.ShiftControl,
	).Scan(&id)
	if isConstraint(err, "ux_inv_cash_register_code") {
		return ErrDuplicateCode
	}
	if err != nil {
		return fmt.Errorf("failed to insert cash register: %w", err)
	}
	r.CashRegisterID = id
	return nil
}

// Update saves the register (CashRegisterID + CompanyID); sql.ErrNoRows
// (wrapped) when it does not exist; ErrDuplicateCode when the branch already
// has the new code. The caller clears the other default first.
func (r *CashRegisterS) Update(exec dbmanager.Executor) error {
	result, err := exec.Exec(`
		UPDATE public.tbl_inv_cash_register SET
			branch_id = $3, terminal_code = $4, name = $5, is_default = $6, status = $7,
			updated_by = $8, updated_at = now(), shift_control = $9
		WHERE cash_register_id = $1 AND company_id = $2`,
		r.CashRegisterID, strings.TrimSpace(r.CompanyID), r.BranchID, r.TerminalCode, r.Name, r.IsDefault, r.Status, r.UpdatedBy, r.ShiftControl,
	)
	if isConstraint(err, "ux_inv_cash_register_code") {
		return ErrDuplicateCode
	}
	if err != nil {
		return fmt.Errorf("failed to update cash register: %w", err)
	}
	if n, _ := result.RowsAffected(); n == 0 {
		return fmt.Errorf("failed to update cash register: %w", sql.ErrNoRows)
	}
	return nil
}

// ClearDefault removes the default mark of every register of the company
// except keepID (0 = all).
func ClearDefault(exec dbmanager.Executor, companyID string, keepID int64) error {
	if _, err := exec.Exec(`
		UPDATE public.tbl_inv_cash_register SET is_default = FALSE, updated_at = now()
		WHERE company_id = $1 AND is_default AND cash_register_id <> $2
	`, strings.TrimSpace(companyID), keepID); err != nil {
		return fmt.Errorf("failed to clear the default cash register: %w", err)
	}
	return nil
}

// Delete removes the register (CashRegisterID + CompanyID; only when it was
// never used, the caller checks).
func (r *CashRegisterS) Delete(exec dbmanager.Executor) error {
	result, err := exec.Exec(`
		DELETE FROM public.tbl_inv_cash_register WHERE cash_register_id = $1 AND company_id = $2
	`, r.CashRegisterID, strings.TrimSpace(r.CompanyID))
	if err != nil {
		return fmt.Errorf("failed to delete cash register: %w", err)
	}
	if n, _ := result.RowsAffected(); n == 0 {
		return fmt.Errorf("failed to delete cash register: %w", sql.ErrNoRows)
	}
	return nil
}

// CountRegisterUses counts the issued documents and the shifts of a register.
func CountRegisterUses(exec dbmanager.Executor, registerID int64) (documents, shifts int, err error) {
	err = exec.QueryRow(`
		SELECT (SELECT count(*) FROM public.tbl_inv_issued_document WHERE cash_register_id = $1),
		       (SELECT count(*) FROM public.tbl_inv_cash_shift WHERE cash_register_id = $1)
	`, registerID).Scan(&documents, &shifts)
	if err != nil {
		return 0, 0, fmt.Errorf("failed to count the uses of the cash register: %w", err)
	}
	return documents, shifts, nil
}

// SyncHaciendaCodes writes the codes of the default register into the
// Company configuration (tbl_inv_hacienda_config), so both show the same
// branch and terminal. Nothing happens when the company has no Hacienda data.
func SyncHaciendaCodes(exec dbmanager.Executor, companyID, branchCode, terminalCode string) error {
	if _, err := exec.Exec(`
		UPDATE public.tbl_inv_hacienda_config SET branch_code = $2, terminal_code = $3, updated_at = now()
		WHERE company_id = $1 AND (branch_code <> $2 OR terminal_code <> $3)
	`, strings.TrimSpace(companyID), branchCode, terminalCode); err != nil {
		return fmt.Errorf("failed to update the branch and terminal of the Company configuration: %w", err)
	}
	return nil
}

// CompanyExists tells if the company has its invoicing row (tbl_inv_company).
func CompanyExists(exec dbmanager.Executor, companyID string) (bool, error) {
	var exists bool
	if err := exec.QueryRow(`
		SELECT EXISTS (SELECT 1 FROM public.tbl_inv_company WHERE company_id = $1)
	`, strings.TrimSpace(companyID)).Scan(&exists); err != nil {
		return false, fmt.Errorf("failed to check the company: %w", err)
	}
	return exists, nil
}

// HaciendaCodes returns the branch and terminal of the Company configuration
// (found=false when the company has no Hacienda data).
func HaciendaCodes(exec dbmanager.Executor, companyID string) (branchCode, terminalCode string, found bool, err error) {
	err = exec.QueryRow(`
		SELECT branch_code, terminal_code FROM public.tbl_inv_hacienda_config WHERE company_id = $1
	`, strings.TrimSpace(companyID)).Scan(&branchCode, &terminalCode)
	if err == sql.ErrNoRows {
		return "", "", false, nil
	}
	if err != nil {
		return "", "", false, fmt.Errorf("failed to read the branch and terminal of the Company configuration: %w", err)
	}
	return strings.TrimSpace(branchCode), strings.TrimSpace(terminalCode), true, nil
}

// LockCompanyRegisters serializes the changes of the registers of one company
// until the end of the transaction (default register, first register).
func LockCompanyRegisters(exec dbmanager.Executor, companyID string) error {
	if _, err := exec.Exec(`SELECT pg_advisory_xact_lock(hashtext('invsys-cash-registers'), hashtext($1))`,
		strings.TrimSpace(companyID)); err != nil {
		return fmt.Errorf("failed to lock the cash registers: %w", err)
	}
	return nil
}

// SelectBranchByCode loads the branch of the company with that code, or (nil, nil).
func SelectBranchByCode(exec dbmanager.Executor, companyID, branchCode string) (*BranchS, error) {
	var b BranchS
	err := scanBranch(exec.QueryRow(`
		SELECT `+branchColumns+`
		FROM public.tbl_inv_branch
		WHERE company_id = $1 AND branch_code = $2
	`, strings.TrimSpace(companyID), branchCode), &b)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to select branch: %w", err)
	}
	return &b, nil
}

// MakeDefault marks the register as the default (and ACTIVE); the caller
// clears the other default first.
func MakeDefault(exec dbmanager.Executor, companyID string, registerID int64, updatedBy *string) error {
	if _, err := exec.Exec(`
		UPDATE public.tbl_inv_cash_register SET is_default = TRUE, status = 'ACTIVE', updated_by = $3, updated_at = now()
		WHERE cash_register_id = $1 AND company_id = $2
	`, registerID, strings.TrimSpace(companyID), updatedBy); err != nil {
		return fmt.Errorf("failed to set the default cash register: %w", err)
	}
	return nil
}

// LockRegisterForIssue reads the status of the register and of its branch,
// locking the register (FOR SHARE) until the document is saved, so it is not
// made inactive in the middle. found=false when it is not of the company.
// shiftControl (invsys #51): the register controls shifts.
func LockRegisterForIssue(exec dbmanager.Executor, companyID string, registerID int64) (registerStatus, branchStatus string, shiftControl, found bool, err error) {
	err = exec.QueryRow(`
		SELECT r.status, b.status, r.shift_control
		FROM public.tbl_inv_cash_register r
		JOIN public.tbl_inv_branch b ON b.branch_id = r.branch_id
		WHERE r.cash_register_id = $1 AND r.company_id = $2
		FOR SHARE OF r
	`, registerID, strings.TrimSpace(companyID)).Scan(&registerStatus, &branchStatus, &shiftControl)
	if err == sql.ErrNoRows {
		return "", "", false, false, nil
	}
	if err != nil {
		return "", "", false, false, fmt.Errorf("failed to check the cash register: %w", err)
	}
	return registerStatus, branchStatus, shiftControl, true, nil
}

// CountBranchDocuments counts the issued documents of the registers of a branch.
func CountBranchDocuments(exec dbmanager.Executor, branchID int64) (int, error) {
	var n int
	if err := exec.QueryRow(`
		SELECT count(*)
		FROM public.tbl_inv_issued_document d
		JOIN public.tbl_inv_cash_register r ON r.cash_register_id = d.cash_register_id
		WHERE r.branch_id = $1
	`, branchID).Scan(&n); err != nil {
		return 0, fmt.Errorf("failed to count the documents of the branch: %w", err)
	}
	return n, nil
}

// CountActiveRegistersOfBranch counts the ACTIVE registers of a branch.
func CountActiveRegistersOfBranch(exec dbmanager.Executor, branchID int64) (int, error) {
	var n int
	if err := exec.QueryRow(`
		SELECT count(*) FROM public.tbl_inv_cash_register WHERE branch_id = $1 AND status = 'ACTIVE'
	`, branchID).Scan(&n); err != nil {
		return 0, fmt.Errorf("failed to count registers: %w", err)
	}
	return n, nil
}
