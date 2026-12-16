package invoicecashregister

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
)

// Branches, cash registers, cashiers and shifts of a company (invsys #26,
// 2026-12-05). Tables in sql/16_migration_cash_registers.sql.
//
// Hacienda numbers each document with the branch (3 digits) and the terminal
// / point of sale (5 digits); the counters live in tbl_inv_document_sequence
// per company, document type, branch and terminal, so every register has its
// own consecutive numbers.

// Status of a branch or register.
const (
	StatusActive   = "ACTIVE"
	StatusInactive = "INACTIVE"
)

// ErrDuplicateCode: another branch of the company (or register of the
// branch) already uses that code.
var ErrDuplicateCode = errors.New("duplicate code")

type scanner interface {
	Scan(dest ...any) error
}

func isConstraint(err error, name string) bool {
	return err != nil && strings.Contains(err.Error(), name)
}

// BranchS represents one row of public.tbl_inv_branch.
type BranchS struct {
	BranchID   int64     `json:"branchId"`
	CompanyID  string    `json:"-"`
	BranchCode string    `json:"branchCode"`
	Name       string    `json:"name"`
	Address    *string   `json:"address"`
	Status     string    `json:"status"`
	CreatedBy  *string   `json:"-"`
	UpdatedBy  *string   `json:"-"`
	CreatedAt  time.Time `json:"createdAt"`
	UpdatedAt  time.Time `json:"updatedAt"`
}

const branchColumns = `
	branch_id, company_id, branch_code, name, address, status, created_by, updated_by, created_at, updated_at`

func scanBranch(row scanner, b *BranchS) error {
	return row.Scan(&b.BranchID, &b.CompanyID, &b.BranchCode, &b.Name, &b.Address, &b.Status,
		&b.CreatedBy, &b.UpdatedBy, &b.CreatedAt, &b.UpdatedAt)
}

// SelectBranches returns the branches of the company ordered by code.
func SelectBranches(exec dbmanager.Executor, companyID string) ([]BranchS, error) {
	rows, err := exec.Query(`
		SELECT `+branchColumns+`
		FROM public.tbl_inv_branch
		WHERE company_id = $1
		ORDER BY branch_code
		LIMIT 1000
	`, strings.TrimSpace(companyID))
	if err != nil {
		return nil, fmt.Errorf("failed to select branches: %w", err)
	}
	defer rows.Close()
	branches := []BranchS{}
	for rows.Next() {
		var b BranchS
		if err := scanBranch(rows, &b); err != nil {
			return nil, fmt.Errorf("failed to read branch: %w", err)
		}
		branches = append(branches, b)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read branches: %w", err)
	}
	return branches, nil
}

// Select loads one branch of the company (BranchID + CompanyID); sql.ErrNoRows
// (wrapped) when it does not exist there.
func (b *BranchS) Select(exec dbmanager.Executor) error {
	if err := scanBranch(exec.QueryRow(`
		SELECT `+branchColumns+`
		FROM public.tbl_inv_branch
		WHERE branch_id = $1 AND company_id = $2
	`, b.BranchID, strings.TrimSpace(b.CompanyID)), b); err != nil {
		return fmt.Errorf("failed to select branch: %w", err)
	}
	return nil
}

// Insert creates the branch; ErrDuplicateCode when the code is taken.
func (b *BranchS) Insert(exec dbmanager.Executor) error {
	err := scanBranch(exec.QueryRow(`
		INSERT INTO public.tbl_inv_branch (company_id, branch_code, name, address, status, created_by, updated_by)
		VALUES ($1, $2, $3, $4, $5, $6, $6)
		RETURNING `+branchColumns,
		strings.TrimSpace(b.CompanyID), b.BranchCode, b.Name, b.Address, b.Status, b.CreatedBy,
	), b)
	if isConstraint(err, "ux_inv_branch_code") {
		return ErrDuplicateCode
	}
	if err != nil {
		return fmt.Errorf("failed to insert branch: %w", err)
	}
	return nil
}

// Update saves the branch (BranchID + CompanyID); sql.ErrNoRows (wrapped)
// when it does not exist; ErrDuplicateCode when the new code is taken.
func (b *BranchS) Update(exec dbmanager.Executor) error {
	err := scanBranch(exec.QueryRow(`
		UPDATE public.tbl_inv_branch SET
			branch_code = $3, name = $4, address = $5, status = $6, updated_by = $7, updated_at = now()
		WHERE branch_id = $1 AND company_id = $2
		RETURNING `+branchColumns,
		b.BranchID, strings.TrimSpace(b.CompanyID), b.BranchCode, b.Name, b.Address, b.Status, b.UpdatedBy,
	), b)
	if isConstraint(err, "ux_inv_branch_code") {
		return ErrDuplicateCode
	}
	if err != nil {
		return fmt.Errorf("failed to update branch: %w", err)
	}
	return nil
}

// Delete removes the branch (only without registers, the caller checks).
func (b *BranchS) Delete(exec dbmanager.Executor) error {
	result, err := exec.Exec(`
		DELETE FROM public.tbl_inv_branch WHERE branch_id = $1 AND company_id = $2
	`, b.BranchID, strings.TrimSpace(b.CompanyID))
	if err != nil {
		return fmt.Errorf("failed to delete branch: %w", err)
	}
	if n, _ := result.RowsAffected(); n == 0 {
		return fmt.Errorf("failed to delete branch: %w", sql.ErrNoRows)
	}
	return nil
}

// CountRegistersOfBranch counts the registers (any status) of a branch.
func CountRegistersOfBranch(exec dbmanager.Executor, branchID int64) (int, error) {
	var n int
	if err := exec.QueryRow(`
		SELECT count(*) FROM public.tbl_inv_cash_register WHERE branch_id = $1
	`, branchID).Scan(&n); err != nil {
		return 0, fmt.Errorf("failed to count registers: %w", err)
	}
	return n, nil
}
