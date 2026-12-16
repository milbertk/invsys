package blinvoicecashregister

import (
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/milbertk/invsys/bussunessLedger/blinvoicecompanyuser"
	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
	"github.com/milbertk/invsys/dataBasesLedger/invoicecashregister"
)

// Requester is the signed-in user (validated by the security middleware).
type Requester struct {
	UID   string
	Email string
	Role  string // AlephK role of the session (OWNER / MANAGER use any register)
}

// fullAccess: owners and managers.
func (r Requester) fullAccess() bool {
	return blinvoicecompanyuser.IsFullAccessRole(r.Role)
}

// BranchInput is the body of POST / PUT .../invoicing/branches.
type BranchInput struct {
	BranchCode string `json:"branchCode"` // 3 digits, 001..999 ("1" -> "001")
	Name       string `json:"name"`       // 1..100
	Address    string `json:"address"`    // optional, up to 250
	Status     string `json:"status"`     // ACTIVE | INACTIVE (default ACTIVE)
}

// BranchView is one branch with its registers count.
type BranchView struct {
	invoicecashregister.BranchS
	Registers int `json:"registers"`
}

// BranchListView is the answer of GET .../invoicing/branches.
type BranchListView struct {
	Count    int          `json:"count"`
	Branches []BranchView `json:"branches"`
}

var (
	branchCodePattern   = regexp.MustCompile(`^[0-9]{3}$`)
	terminalCodePattern = regexp.MustCompile(`^[0-9]{5}$`)
)

const (
	maxNameLength    = 100
	maxAddressLength = 250
	maxNotesLength   = 500
)

func invalid(subject, format string, args ...any) error {
	return fmt.Errorf("invalid "+subject+": "+format, args...)
}

// cleanText joins spaces ("  Caja   1 " -> "Caja 1").
func cleanText(value string) string {
	return strings.Join(strings.Fields(value), " ")
}

func optionalText(value string) *string {
	value = cleanText(value)
	if value == "" {
		return nil
	}
	return &value
}

func hasControlChars(value string) bool {
	for _, r := range value {
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}

func runeCount(value string) int {
	return utf8.RuneCountInString(value)
}

// padCode: "1" -> "001" (only digits are padded).
func padCode(value string, size int) string {
	value = strings.TrimSpace(value)
	if value == "" || len(value) >= size {
		return value
	}
	for _, r := range value {
		if r < '0' || r > '9' {
			return value
		}
	}
	return strings.Repeat("0", size-len(value)) + value
}

func normalizeStatus(subject, value string) (string, error) {
	status := strings.ToUpper(strings.TrimSpace(value))
	if status == "" {
		status = invoicecashregister.StatusActive
	}
	if status != invoicecashregister.StatusActive && status != invoicecashregister.StatusInactive {
		return "", invalid(subject, "status must be ACTIVE or INACTIVE")
	}
	return status, nil
}

// userLabel: the e-mail (or the id) saved as created_by / updated_by.
func userLabel(user Requester) *string {
	label := strings.TrimSpace(user.Email)
	if label == "" {
		label = strings.TrimSpace(user.UID)
	}
	if runeCount(label) > 150 {
		label = string([]rune(label)[:150])
	}
	return optionalText(label)
}

// NormalizeBranch checks the input and returns the row to save (pure, tested).
// keepCode: the code saved now (an existing 000 can stay; a new code is 001..999).
func NormalizeBranch(input BranchInput, keepCode string) (*invoicecashregister.BranchS, error) {
	b := &invoicecashregister.BranchS{}
	b.BranchCode = padCode(input.BranchCode, 3)
	if !branchCodePattern.MatchString(b.BranchCode) || (b.BranchCode == "000" && keepCode != "000") {
		return nil, invalid("branch", "the code has 3 digits, from 001 to 999 (branchCode)")
	}
	b.Name = cleanText(input.Name)
	if b.Name == "" {
		return nil, invalid("branch", "name is required")
	}
	if runeCount(b.Name) > maxNameLength || hasControlChars(b.Name) {
		return nil, invalid("branch", "the name can have up to %d characters", maxNameLength)
	}
	b.Address = optionalText(input.Address)
	if b.Address != nil && (runeCount(*b.Address) > maxAddressLength || hasControlChars(*b.Address)) {
		return nil, invalid("branch", "the address can have up to %d characters", maxAddressLength)
	}
	status, err := normalizeStatus("branch", input.Status)
	if err != nil {
		return nil, err
	}
	b.Status = status
	return b, nil
}

// requireCompany: the company must have its invoicing setup (the branches
// belong to tbl_inv_company).
func requireCompany(exec dbmanager.Executor, companyID string) error {
	exists, err := invoicecashregister.CompanyExists(exec, companyID)
	if err != nil {
		return err
	}
	if !exists {
		return ErrSetupFirst
	}
	return nil
}

// BGetBranches returns the branches of the company (the first branch and
// register are created when the company has none).
func BGetBranches(companyID string) (*BranchListView, error) {
	companyID = strings.TrimSpace(companyID)
	if _, err := EnsureDefaultRegister(companyID); err != nil {
		return nil, err
	}
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, fmt.Errorf("database connection error: %w", err)
	}
	branches, err := invoicecashregister.SelectBranches(db, companyID)
	if err != nil {
		return nil, err
	}
	registers, err := invoicecashregister.SelectRegisters(db, companyID)
	if err != nil {
		return nil, err
	}
	count := map[int64]int{}
	for _, r := range registers {
		count[r.BranchID]++
	}
	view := &BranchListView{Branches: make([]BranchView, 0, len(branches))}
	for _, b := range branches {
		view.Branches = append(view.Branches, BranchView{BranchS: b, Registers: count[b.BranchID]})
	}
	view.Count = len(view.Branches)
	return view, nil
}

// BCreateBranch validates and creates a branch.
func BCreateBranch(companyID string, user Requester, input BranchInput) (*invoicecashregister.BranchS, error) {
	companyID = strings.TrimSpace(companyID)
	branch, err := NormalizeBranch(input, "")
	if err != nil {
		return nil, err
	}
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, fmt.Errorf("database connection error: %w", err)
	}
	if err := requireCompany(db, companyID); err != nil {
		return nil, err
	}
	branch.CompanyID = companyID
	branch.CreatedBy = userLabel(user)
	if err := branch.Insert(db); err != nil {
		if errors.Is(err, invoicecashregister.ErrDuplicateCode) {
			return nil, ErrDuplicateBranchCode
		}
		return nil, err
	}
	return branch, nil
}

// BUpdateBranch validates and saves a branch. Its code can not change after
// its registers issued documents; it can not be inactive with active registers.
func BUpdateBranch(companyID string, user Requester, branchID int64, input BranchInput) (*invoicecashregister.BranchS, error) {
	companyID = strings.TrimSpace(companyID)
	var saved *invoicecashregister.BranchS
	err := dbmanager.WithTx(func(tx *sql.Tx) error {
		if err := invoicecashregister.LockCompanyRegisters(tx, companyID); err != nil {
			return err
		}
		current := &invoicecashregister.BranchS{BranchID: branchID, CompanyID: companyID}
		if err := current.Select(tx); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrBranchNotFound
			}
			return err
		}
		branch, err := NormalizeBranch(input, current.BranchCode)
		if err != nil {
			return err
		}
		if branch.BranchCode != current.BranchCode {
			used, err := invoicecashregister.CountBranchDocuments(tx, branchID)
			if err != nil {
				return err
			}
			if used > 0 {
				return ErrBranchUsed
			}
		}
		if branch.Status == invoicecashregister.StatusInactive && current.Status != invoicecashregister.StatusInactive {
			active, err := invoicecashregister.CountActiveRegistersOfBranch(tx, branchID)
			if err != nil {
				return err
			}
			if active > 0 {
				return ErrBranchHasActiveRegisters
			}
		}
		branch.BranchID, branch.CompanyID = branchID, companyID
		branch.UpdatedBy = userLabel(user)
		if err := branch.Update(tx); err != nil {
			if errors.Is(err, invoicecashregister.ErrDuplicateCode) {
				return ErrDuplicateBranchCode
			}
			return err
		}
		// The default register lives here: the Company configuration follows its code.
		if def, err := invoicecashregister.SelectDefaultRegister(tx, companyID); err != nil {
			return err
		} else if def != nil && def.BranchID == branchID {
			if err := invoicecashregister.SyncHaciendaCodes(tx, companyID, def.BranchCode, def.TerminalCode); err != nil {
				return err
			}
		}
		saved = branch
		return nil
	})
	if err != nil {
		return nil, err
	}
	return saved, nil
}

// BDeleteBranch deletes a branch without registers.
func BDeleteBranch(companyID string, branchID int64) (*invoicecashregister.BranchS, error) {
	companyID = strings.TrimSpace(companyID)
	var deleted *invoicecashregister.BranchS
	err := dbmanager.WithTx(func(tx *sql.Tx) error {
		if err := invoicecashregister.LockCompanyRegisters(tx, companyID); err != nil {
			return err
		}
		branch := &invoicecashregister.BranchS{BranchID: branchID, CompanyID: companyID}
		if err := branch.Select(tx); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrBranchNotFound
			}
			return err
		}
		n, err := invoicecashregister.CountRegistersOfBranch(tx, branchID)
		if err != nil {
			return err
		}
		if n > 0 {
			return ErrBranchInUse
		}
		if err := branch.Delete(tx); err != nil {
			return err
		}
		deleted = branch
		return nil
	})
	if err != nil {
		return nil, err
	}
	return deleted, nil
}
