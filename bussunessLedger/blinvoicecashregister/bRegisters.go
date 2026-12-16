package blinvoicecashregister

import (
	"database/sql"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
	"github.com/milbertk/invsys/dataBasesLedger/invoicecashregister"
	"github.com/milbertk/invsys/dataBasesLedger/invoicecompanyuser"
)

// RegisterInput is the body of POST / PUT .../invoicing/cash-registers.
type RegisterInput struct {
	BranchID     int64  `json:"branchId"`
	TerminalCode string `json:"terminalCode"` // 5 digits, 00001..99999 ("2" -> "00002")
	Name         string `json:"name"`         // 1..100
	IsDefault    bool   `json:"isDefault"`
	Status       string `json:"status"` // ACTIVE | INACTIVE (default ACTIVE)
	// ShiftControl (invsys #51): a sale opens the shift of the user
	// automatically and the register is only his until the shift is closed.
	ShiftControl bool `json:"shiftControl"`
}

// RegisterUsersInput is the body of PUT .../cash-registers/{registerId}/users.
type RegisterUsersInput struct {
	UserIDs []string `json:"userIds"`
}

// OpenShiftBrief is the open shift of a register, as the list shows it.
type OpenShiftBrief struct {
	ShiftID   int64     `json:"shiftId"`
	UserID    string    `json:"userId"`
	UserLabel *string   `json:"userLabel"`
	OpenedAt  time.Time `json:"openedAt"`
}

// RegisterView is one register with its users and open shift.
type RegisterView struct {
	invoicecashregister.CashRegisterS
	UserIDs   []string        `json:"userIds"`
	OpenShift *OpenShiftBrief `json:"openShift"`
}

// RegisterListView is the answer of GET .../invoicing/cash-registers.
type RegisterListView struct {
	Count     int            `json:"count"`
	Registers []RegisterView `json:"registers"`
}

// MyRegistersView is the answer of GET .../cash-registers/mine: the registers
// the user can issue on, the one the screens choose first and his open shift.
type MyRegistersView struct {
	Registers           []invoicecashregister.CashRegisterS `json:"registers"`
	SuggestedRegisterID int64                               `json:"suggestedRegisterId"` // 0 = none
	CanChoose           bool                                `json:"canChoose"`           // more than one
	FullAccess          bool                                `json:"fullAccess"`
	OpenShift           *invoicecashregister.ShiftS         `json:"openShift"` // the newest open shift
	// invsys #33: registers with an open shift of another cashier, and the
	// company rule "only assigned users" (owners and managers are not limited).
	BusyRegisterIDs   []int64 `json:"busyRegisterIds"`
	OnlyAssignedUsers bool    `json:"onlyAssignedUsers"`
	// invsys #35: every open shift of the user (newest first) and the company
	// rule "a cashier can have open shifts on several registers".
	OpenShifts []invoicecashregister.ShiftS `json:"openShifts"`
	MultiShift bool                         `json:"multiShift"`
	// invsys #51: the busy registers with who has the shift and since when.
	BusyRegisters []invoicecashregister.BusyRegisterS `json:"busyRegisters"`
}

// RegisterSettings are the company rules of the cash registers (invsys #33).
type RegisterSettings struct {
	// OnlyAssignedUsers: a user without registers assigned can not use any
	// register (false = he uses the default one). Owners and managers always
	// use every register.
	OnlyAssignedUsers bool `json:"onlyAssignedUsers"`
	// MultiShift: a cashier can keep open shifts on several registers at the
	// same time, one per register (invsys #35; false = one open shift).
	MultiShift bool `json:"multiShift"`
}

// RegisterSettingsInput is the body of PUT .../cash-registers/settings: one
// or both rules (a rule left out keeps its value).
type RegisterSettingsInput struct {
	OnlyAssignedUsers *bool `json:"onlyAssignedUsers"`
	MultiShift        *bool `json:"multiShift"`
}

// RegisterChoice is the register (and shift) of a document being issued.
type RegisterChoice struct {
	RegisterID   int64
	RegisterName string
	BranchCode   string
	TerminalCode string
	ShiftID      *int64 // the open shift of the user on this register
	// invsys #51: the register controls shifts; AutoOpened = the save opened
	// the shift; System = a document of another system (never in a shift).
	ShiftControl bool
	AutoOpened   bool
	System       bool
	// ConfirmSecondShift (invsys #52): the user confirmed opening a second
	// register (a sale on a register that controls shifts).
	ConfirmSecondShift bool
}

const maxRegisterUsers = 200

// NormalizeRegister checks the input and returns the row to save (pure,
// tested). keepCode: the terminal code saved now (an existing 00000 can stay).
func NormalizeRegister(input RegisterInput, keepCode string) (*invoicecashregister.CashRegisterS, error) {
	r := &invoicecashregister.CashRegisterS{}
	if input.BranchID <= 0 {
		return nil, invalid("cash register", "choose the branch (branchId)")
	}
	r.BranchID = input.BranchID
	r.TerminalCode = padCode(input.TerminalCode, 5)
	if !terminalCodePattern.MatchString(r.TerminalCode) || (r.TerminalCode == "00000" && keepCode != "00000") {
		return nil, invalid("cash register", "the terminal code has 5 digits, from 00001 to 99999 (terminalCode)")
	}
	r.Name = cleanText(input.Name)
	if r.Name == "" {
		return nil, invalid("cash register", "name is required")
	}
	if runeCount(r.Name) > maxNameLength || hasControlChars(r.Name) {
		return nil, invalid("cash register", "the name can have up to %d characters", maxNameLength)
	}
	status, err := normalizeStatus("cash register", input.Status)
	if err != nil {
		return nil, err
	}
	r.Status = status
	r.IsDefault = input.IsDefault
	r.ShiftControl = input.ShiftControl // invsys #51
	if r.IsDefault && r.Status != invoicecashregister.StatusActive {
		return nil, invalid("cash register", "the default cash register must be active")
	}
	return r, nil
}

// EnsureDefaultRegister returns the default register of the company. A
// company without one gets it now: the first active register becomes the
// default, or (no registers) the branch and terminal of the Company
// configuration (001 / 00001 without it) are created as "Principal" /
// "Caja 1".
func EnsureDefaultRegister(companyID string) (*invoicecashregister.CashRegisterS, error) {
	companyID = strings.TrimSpace(companyID)
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, fmt.Errorf("database connection error: %w", err)
	}
	if def, err := invoicecashregister.SelectDefaultRegister(db, companyID); err != nil || def != nil {
		return def, err
	}
	var def *invoicecashregister.CashRegisterS
	err = dbmanager.WithTx(func(tx *sql.Tx) error {
		if err := requireCompany(tx, companyID); err != nil {
			return err
		}
		if err := invoicecashregister.LockCompanyRegisters(tx, companyID); err != nil {
			return err
		}
		var err error
		if def, err = invoicecashregister.SelectDefaultRegister(tx, companyID); err != nil || def != nil {
			return err // made by another request meanwhile
		}
		registers, err := invoicecashregister.SelectRegisters(tx, companyID)
		if err != nil {
			return err
		}
		var registerID int64
		for _, r := range registers {
			if r.Status == invoicecashregister.StatusActive && r.BranchStatus == invoicecashregister.StatusActive {
				registerID = r.CashRegisterID
				break
			}
		}
		if registerID == 0 {
			if registerID, err = createFirstRegister(tx, companyID, registers); err != nil {
				return err
			}
		}
		by := "invsys"
		if err := invoicecashregister.MakeDefault(tx, companyID, registerID, &by); err != nil {
			return err
		}
		if def, err = invoicecashregister.SelectRegister(tx, companyID, registerID, false); err != nil {
			return err
		}
		return invoicecashregister.SyncHaciendaCodes(tx, companyID, def.BranchCode, def.TerminalCode)
	})
	if err != nil {
		return nil, err
	}
	return def, nil
}

// createFirstRegister creates (or reuses) the branch and register of the
// Company configuration codes and returns the register id.
func createFirstRegister(tx *sql.Tx, companyID string, registers []invoicecashregister.CashRegisterS) (int64, error) {
	branchCode, terminalCode, found, err := invoicecashregister.HaciendaCodes(tx, companyID)
	if err != nil {
		return 0, err
	}
	if !found || !branchCodePattern.MatchString(branchCode) || !terminalCodePattern.MatchString(terminalCode) {
		branchCode, terminalCode = "001", "00001"
	}
	by := "invsys"
	branch, err := invoicecashregister.SelectBranchByCode(tx, companyID, branchCode)
	if err != nil {
		return 0, err
	}
	if branch == nil {
		branch = &invoicecashregister.BranchS{CompanyID: companyID, BranchCode: branchCode, Name: "Principal",
			Status: invoicecashregister.StatusActive, CreatedBy: &by}
		if err := branch.Insert(tx); err != nil {
			return 0, err
		}
	} else if branch.Status != invoicecashregister.StatusActive {
		branch.Status, branch.UpdatedBy = invoicecashregister.StatusActive, &by
		if err := branch.Update(tx); err != nil {
			return 0, err
		}
	}
	for _, r := range registers {
		if r.BranchID == branch.BranchID && r.TerminalCode == terminalCode {
			return r.CashRegisterID, nil // MakeDefault activates it
		}
	}
	register := &invoicecashregister.CashRegisterS{CompanyID: companyID, BranchID: branch.BranchID, TerminalCode: terminalCode,
		Name: "Caja 1", Status: invoicecashregister.StatusActive, CreatedBy: &by}
	if err := register.Insert(tx); err != nil {
		return 0, err
	}
	return register.CashRegisterID, nil
}

// BGetRegisters returns the registers of the company with their users and
// open shifts (the first one is created when the company has none).
func BGetRegisters(companyID string) (*RegisterListView, error) {
	companyID = strings.TrimSpace(companyID)
	if _, err := EnsureDefaultRegister(companyID); err != nil {
		return nil, err
	}
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, fmt.Errorf("database connection error: %w", err)
	}
	registers, err := invoicecashregister.SelectRegisters(db, companyID)
	if err != nil {
		return nil, err
	}
	users, err := invoicecashregister.SelectRegisterUsers(db, companyID)
	if err != nil {
		return nil, err
	}
	open, err := invoicecashregister.SelectShifts(db, companyID, invoicecashregister.ShiftFilter{Status: invoicecashregister.ShiftOpen, Limit: 500})
	if err != nil {
		return nil, err
	}
	openByRegister := map[int64]*OpenShiftBrief{}
	for _, s := range open {
		openByRegister[s.CashRegisterID] = &OpenShiftBrief{ShiftID: s.ShiftID, UserID: s.UserID, UserLabel: s.UserLabel, OpenedAt: s.OpenedAt}
	}
	// invsys #42: only the active users are shown (a user deactivated in
	// AlephK stays in the table until the register is saved again).
	active, activeErr := map[string]bool(nil), error(nil)
	if len(users) > 0 {
		if active, activeErr = activeMembers(companyID); activeErr != nil {
			log.Printf("[BGetRegisters] the active users could not be read; all are shown: %v", activeErr)
		}
	}
	view := &RegisterListView{Registers: make([]RegisterView, 0, len(registers))}
	for _, r := range registers {
		ids := users[r.CashRegisterID]
		if active != nil {
			ids = onlyActive(ids, active)
		}
		if ids == nil {
			ids = []string{}
		}
		view.Registers = append(view.Registers, RegisterView{CashRegisterS: r, UserIDs: ids, OpenShift: openByRegister[r.CashRegisterID]})
	}
	view.Count = len(view.Registers)
	return view, nil
}

// loadBranchForRegister: the branch must be of the company (and active for
// an active register).
func loadBranchForRegister(exec dbmanager.Executor, companyID string, r *invoicecashregister.CashRegisterS) error {
	branch := &invoicecashregister.BranchS{BranchID: r.BranchID, CompanyID: companyID}
	if err := branch.Select(exec); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrBranchNotFound
		}
		return err
	}
	if r.Status == invoicecashregister.StatusActive && branch.Status != invoicecashregister.StatusActive {
		return ErrBranchInactive
	}
	return nil
}

// BCreateRegister validates and creates a register. A new default register
// takes the mark from the old one and its codes go to the Company configuration.
func BCreateRegister(companyID string, user Requester, input RegisterInput) (*invoicecashregister.CashRegisterS, error) {
	companyID = strings.TrimSpace(companyID)
	register, err := NormalizeRegister(input, "")
	if err != nil {
		return nil, err
	}
	if _, err := EnsureDefaultRegister(companyID); err != nil {
		return nil, err
	}
	var saved *invoicecashregister.CashRegisterS
	err = dbmanager.WithTx(func(tx *sql.Tx) error {
		if err := invoicecashregister.LockCompanyRegisters(tx, companyID); err != nil {
			return err
		}
		if err := loadBranchForRegister(tx, companyID, register); err != nil {
			return err
		}
		if register.IsDefault {
			if err := invoicecashregister.ClearDefault(tx, companyID, 0); err != nil {
				return err
			}
		}
		register.CompanyID = companyID
		register.CreatedBy = userLabel(user)
		if err := register.Insert(tx); err != nil {
			if errors.Is(err, invoicecashregister.ErrDuplicateCode) {
				return ErrDuplicateTerminalCode
			}
			return err
		}
		var err error
		if saved, err = invoicecashregister.SelectRegister(tx, companyID, register.CashRegisterID, false); err != nil {
			return err
		}
		if saved.IsDefault {
			return invoicecashregister.SyncHaciendaCodes(tx, companyID, saved.BranchCode, saved.TerminalCode)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return saved, nil
}

// BUpdateRegister validates and saves a register (see the rules in bErrors.go).
func BUpdateRegister(companyID string, user Requester, registerID int64, input RegisterInput) (*invoicecashregister.CashRegisterS, error) {
	companyID = strings.TrimSpace(companyID)
	var saved *invoicecashregister.CashRegisterS
	err := dbmanager.WithTx(func(tx *sql.Tx) error {
		if err := invoicecashregister.LockCompanyRegisters(tx, companyID); err != nil {
			return err
		}
		current, err := invoicecashregister.SelectRegister(tx, companyID, registerID, true)
		if err != nil {
			return err
		}
		if current == nil {
			return ErrRegisterNotFound
		}
		register, err := NormalizeRegister(input, current.TerminalCode)
		if err != nil {
			return err
		}
		if current.IsDefault && !register.IsDefault {
			return ErrDefaultRegister
		}
		if register.BranchID != current.BranchID || register.TerminalCode != current.TerminalCode {
			documents, _, err := invoicecashregister.CountRegisterUses(tx, registerID)
			if err != nil {
				return err
			}
			if documents > 0 {
				return ErrRegisterUsed
			}
		}
		if register.Status == invoicecashregister.StatusInactive && current.Status != invoicecashregister.StatusInactive {
			open, err := invoicecashregister.SelectOpenShiftOfRegister(tx, registerID)
			if err != nil {
				return err
			}
			if open != nil {
				return ErrRegisterOpenShift
			}
		}
		if err := loadBranchForRegister(tx, companyID, register); err != nil {
			return err
		}
		if register.IsDefault && !current.IsDefault {
			if err := invoicecashregister.ClearDefault(tx, companyID, registerID); err != nil {
				return err
			}
		}
		register.CashRegisterID, register.CompanyID = registerID, companyID
		register.UpdatedBy = userLabel(user)
		if err := register.Update(tx); err != nil {
			if errors.Is(err, invoicecashregister.ErrDuplicateCode) {
				return ErrDuplicateTerminalCode
			}
			return err
		}
		if saved, err = invoicecashregister.SelectRegister(tx, companyID, registerID, false); err != nil {
			return err
		}
		if saved.IsDefault {
			return invoicecashregister.SyncHaciendaCodes(tx, companyID, saved.BranchCode, saved.TerminalCode)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return saved, nil
}

// BDeleteRegister deletes a register that was never used and is not the default.
func BDeleteRegister(companyID string, registerID int64) (*invoicecashregister.CashRegisterS, error) {
	companyID = strings.TrimSpace(companyID)
	var deleted *invoicecashregister.CashRegisterS
	err := dbmanager.WithTx(func(tx *sql.Tx) error {
		if err := invoicecashregister.LockCompanyRegisters(tx, companyID); err != nil {
			return err
		}
		register, err := invoicecashregister.SelectRegister(tx, companyID, registerID, true)
		if err != nil {
			return err
		}
		if register == nil {
			return ErrRegisterNotFound
		}
		if register.IsDefault {
			return ErrDefaultRegister
		}
		documents, shifts, err := invoicecashregister.CountRegisterUses(tx, registerID)
		if err != nil {
			return err
		}
		if documents > 0 || shifts > 0 {
			return ErrRegisterInUse
		}
		if err := register.Delete(tx); err != nil {
			return err
		}
		deleted = register
		return nil
	})
	if err != nil {
		return nil, err
	}
	return deleted, nil
}

// NormalizeUserIDs removes empty and repeated ids (pure, tested).
func NormalizeUserIDs(ids []string) ([]string, error) {
	seen := map[string]bool{}
	result := []string{}
	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		if id == "" || seen[id] {
			continue
		}
		if len(id) > 128 || hasControlChars(id) {
			return nil, invalid("cash register users", "unknown user id")
		}
		seen[id] = true
		result = append(result, id)
	}
	if len(result) > maxRegisterUsers {
		return nil, invalid("cash register users", "up to %d users per register", maxRegisterUsers)
	}
	return result, nil
}

// loadMembers reads the AlephK members of the company (replaced in the tests).
var loadMembers = invoicecompanyuser.SelectAlephKMembers

// activeMembers returns the ids of the members that can work on a cash
// register (invsys #42): an active member of the company in AlephK
// (company_users, or the owner) whose AlephK user is active (usfirebasedata:
// localstatus ACTIVE, active true, disabled false).
func activeMembers(companyID string) (map[string]bool, error) {
	members, err := loadMembers(companyID)
	if err != nil {
		return nil, err
	}
	active := map[string]bool{}
	for _, m := range members {
		if m.Active {
			active[m.UserID] = true
		}
	}
	return active, nil
}

// keepActiveUsers decides the users of a register (pure, tested): an active
// member stays; a user already on the register who is no longer active is
// dropped without an error (he was deactivated in AlephK); a new user who is
// not an active member is refused.
func keepActiveUsers(ids, current []string, active map[string]bool) ([]string, int, error) {
	before := map[string]bool{}
	for _, id := range current {
		before[id] = true
	}
	kept := []string{}
	dropped := 0
	for _, id := range ids {
		switch {
		case active[id]:
			kept = append(kept, id)
		case before[id]:
			dropped++
		default:
			return nil, 0, invalid("cash register users", "a user is inactive or not a member of the company")
		}
	}
	return kept, dropped, nil
}

// onlyActive filters the users of the registers for the screens (pure).
func onlyActive(ids []string, active map[string]bool) []string {
	result := []string{}
	for _, id := range ids {
		if active[id] {
			result = append(result, id)
		}
	}
	return result
}

// BReplaceRegisterUsers saves the users of a register: they must be active
// members of the company in AlephK (invsys #42).
func BReplaceRegisterUsers(companyID string, user Requester, registerID int64, input RegisterUsersInput) (*RegisterView, error) {
	companyID = strings.TrimSpace(companyID)
	ids, err := NormalizeUserIDs(input.UserIDs)
	if err != nil {
		return nil, err
	}
	var active map[string]bool
	if len(ids) > 0 {
		if active, err = activeMembers(companyID); err != nil {
			return nil, err
		}
	}
	by := ""
	if label := userLabel(user); label != nil {
		by = *label
	}
	var view *RegisterView
	err = dbmanager.WithTx(func(tx *sql.Tx) error {
		register, err := invoicecashregister.SelectRegister(tx, companyID, registerID, true)
		if err != nil {
			return err
		}
		if register == nil {
			return ErrRegisterNotFound
		}
		if len(ids) > 0 {
			users, err := invoicecashregister.SelectRegisterUsers(tx, companyID)
			if err != nil {
				return err
			}
			var dropped int
			if ids, dropped, err = keepActiveUsers(ids, users[registerID], active); err != nil {
				return err
			}
			if dropped > 0 {
				log.Printf("[BReplaceRegisterUsers] registerId=%d: %d inactive user(s) removed", registerID, dropped)
			}
		}
		if err := invoicecashregister.ReplaceRegisterUsers(tx, registerID, ids, by); err != nil {
			return err
		}
		view = &RegisterView{CashRegisterS: *register, UserIDs: ids}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return view, nil
}

// usable: the register and its branch are active.
func usable(r invoicecashregister.CashRegisterS) bool {
	return r.Status == invoicecashregister.StatusActive && r.BranchStatus == invoicecashregister.StatusActive
}

// allowedRegisters returns the registers the user can issue on (active ones):
// owners and managers all; a user with registers those; any other user the
// default, or none when the company allows only assigned users (invsys #33)
// (pure, tested).
func allowedRegisters(all []invoicecashregister.CashRegisterS, assigned []int64, fullAccess, onlyAssigned bool) []invoicecashregister.CashRegisterS {
	result := []invoicecashregister.CashRegisterS{}
	mine := map[int64]bool{}
	for _, id := range assigned {
		mine[id] = true
	}
	for _, r := range all {
		if !usable(r) {
			continue
		}
		switch {
		case fullAccess, len(assigned) > 0 && mine[r.CashRegisterID], len(assigned) == 0 && !onlyAssigned && r.IsDefault:
			result = append(result, r)
		}
	}
	return result
}

// suggestRegister: the register of the newest open shift, else the first
// assigned one, else the default, else the first allowed (pure, tested).
func suggestRegister(allowed []invoicecashregister.CashRegisterS, assigned []int64, open []invoicecashregister.ShiftS) int64 {
	has := func(id int64) bool {
		for _, r := range allowed {
			if r.CashRegisterID == id {
				return true
			}
		}
		return false
	}
	for _, shift := range open {
		if has(shift.CashRegisterID) {
			return shift.CashRegisterID
		}
	}
	for _, id := range assigned {
		if has(id) {
			return id
		}
	}
	for _, r := range allowed {
		if r.IsDefault {
			return r.CashRegisterID
		}
	}
	if len(allowed) > 0 {
		return allowed[0].CashRegisterID
	}
	return 0
}

// userRegisters loads what the user can use and his open shifts (newest first).
func userRegisters(exec dbmanager.Executor, companyID string, user Requester) ([]invoicecashregister.CashRegisterS, []int64, []invoicecashregister.ShiftS, error) {
	all, err := invoicecashregister.SelectRegisters(exec, companyID)
	if err != nil {
		return nil, nil, nil, err
	}
	assigned, err := invoicecashregister.SelectRegisterIDsOfUser(exec, companyID, user.UID)
	if err != nil {
		return nil, nil, nil, err
	}
	open, err := invoicecashregister.SelectOpenShiftsOfUser(exec, companyID, user.UID)
	if err != nil {
		return nil, nil, nil, err
	}
	onlyAssigned, err := invoicecashregister.SelectOnlyAssigned(exec, companyID)
	if err != nil {
		return nil, nil, nil, err
	}
	return allowedRegisters(all, assigned, user.fullAccess(), onlyAssigned), assigned, open, nil
}

// BGetMyRegisters returns the registers the user can use and his open shift.
func BGetMyRegisters(companyID string, user Requester) (*MyRegistersView, error) {
	companyID = strings.TrimSpace(companyID)
	if _, err := EnsureDefaultRegister(companyID); err != nil {
		return nil, err
	}
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, fmt.Errorf("database connection error: %w", err)
	}
	allowed, assigned, open, err := userRegisters(db, companyID, user)
	if err != nil {
		return nil, err
	}
	busyRegisters, err := invoicecashregister.SelectBusyRegisters(db, companyID, user.UID) // #51
	if err != nil {
		return nil, err
	}
	busy := make([]int64, 0, len(busyRegisters))
	for _, b := range busyRegisters {
		busy = append(busy, b.CashRegisterID)
	}
	onlyAssigned, err := invoicecashregister.SelectOnlyAssigned(db, companyID)
	if err != nil {
		return nil, err
	}
	multiShift, err := invoicecashregister.SelectMultiShift(db, companyID)
	if err != nil {
		return nil, err
	}
	var newest *invoicecashregister.ShiftS
	if len(open) > 0 {
		newest = &open[0]
	}
	return &MyRegistersView{
		Registers:           allowed,
		SuggestedRegisterID: suggestRegister(allowed, assigned, open),
		CanChoose:           len(allowed) > 1,
		FullAccess:          user.fullAccess(),
		OpenShift:           newest,
		BusyRegisterIDs:     busy,
		OnlyAssignedUsers:   onlyAssigned,
		OpenShifts:          open,
		MultiShift:          multiShift,
		BusyRegisters:       busyRegisters,
	}, nil
}

// BGetRegisterSettings returns the company rules of the cash registers.
func BGetRegisterSettings(companyID string) (*RegisterSettings, error) {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, fmt.Errorf("database connection error: %w", err)
	}
	if err := requireCompany(db, strings.TrimSpace(companyID)); err != nil {
		return nil, err
	}
	return readRegisterSettings(db, companyID)
}

// readRegisterSettings reads both company rules.
func readRegisterSettings(exec dbmanager.Executor, companyID string) (*RegisterSettings, error) {
	onlyAssigned, err := invoicecashregister.SelectOnlyAssigned(exec, companyID)
	if err != nil {
		return nil, err
	}
	multiShift, err := invoicecashregister.SelectMultiShift(exec, companyID)
	if err != nil {
		return nil, err
	}
	return &RegisterSettings{OnlyAssignedUsers: onlyAssigned, MultiShift: multiShift}, nil
}

// BSaveRegisterSettings saves the company rules of the cash registers
// (owners and managers: checked by the router).
func BSaveRegisterSettings(companyID string, input RegisterSettingsInput) (*RegisterSettings, error) {
	if input.OnlyAssignedUsers == nil && input.MultiShift == nil {
		return nil, invalid("cash register settings", "onlyAssignedUsers or multiShift is required (true or false)")
	}
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, fmt.Errorf("database connection error: %w", err)
	}
	if err := requireCompany(db, strings.TrimSpace(companyID)); err != nil {
		return nil, err
	}
	if input.OnlyAssignedUsers != nil {
		if _, err := invoicecashregister.UpdateOnlyAssigned(db, companyID, *input.OnlyAssignedUsers); err != nil {
			return nil, err
		}
	}
	if input.MultiShift != nil {
		if _, err := invoicecashregister.UpdateMultiShift(db, companyID, *input.MultiShift); err != nil {
			return nil, err
		}
	}
	return readRegisterSettings(db, companyID)
}

// chooseRegister decides the register of a document (pure, tested):
//   - the user has open shifts (newest first): the register asked must be one
//     of them (another one is refused); nothing asked = the newest shift;
//   - no open shift, a register was asked: it must be one the user can use;
//   - nothing asked: the suggested one.
func chooseRegister(allowed []invoicecashregister.CashRegisterS, assigned []int64, open []invoicecashregister.ShiftS, all []invoicecashregister.CashRegisterS, requestedID *int64) (*RegisterChoice, error) {
	find := func(list []invoicecashregister.CashRegisterS, id int64) *invoicecashregister.CashRegisterS {
		for i := range list {
			if list[i].CashRegisterID == id {
				return &list[i]
			}
		}
		return nil
	}
	var chosen *invoicecashregister.CashRegisterS
	var shift *invoicecashregister.ShiftS
	switch {
	case len(open) > 0:
		shift = &open[0]
		if requestedID != nil {
			shift = nil
			for i := range open {
				if open[i].CashRegisterID == *requestedID {
					shift = &open[i]
					break
				}
			}
			if shift == nil {
				return nil, ErrShiftOnOtherRegister
			}
		}
		// The register of the shift (even if the user was moved since he opened it).
		if chosen = find(all, shift.CashRegisterID); chosen == nil || !usable(*chosen) {
			return nil, ErrRegisterInactive
		}
	case requestedID != nil:
		if chosen = find(allowed, *requestedID); chosen == nil {
			if r := find(all, *requestedID); r == nil {
				return nil, ErrRegisterNotFound
			} else if !usable(*r) {
				return nil, ErrRegisterInactive
			}
			return nil, ErrRegisterNotAllowed
		}
	default:
		id := suggestRegister(allowed, assigned, nil)
		if id == 0 {
			return nil, ErrNoRegister
		}
		chosen = find(allowed, id)
	}
	choice := &RegisterChoice{
		RegisterID:   chosen.CashRegisterID,
		RegisterName: chosen.Name,
		BranchCode:   chosen.BranchCode,
		TerminalCode: chosen.TerminalCode,
		ShiftControl: chosen.ShiftControl, // #51
	}
	if shift != nil {
		shiftID := shift.ShiftID
		choice.ShiftID = &shiftID
	}
	return choice, nil
}

// ResolveRegister decides the register (and shift) of a document the user is
// issuing. requestedID nil = the suggested one. Used by blinvoiceissued.
func ResolveRegister(companyID string, user Requester, requestedID *int64) (*RegisterChoice, error) {
	companyID = strings.TrimSpace(companyID)
	if requestedID != nil && *requestedID <= 0 {
		requestedID = nil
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
	allowed, assigned, open, err := userRegisters(db, companyID, user)
	if err != nil {
		return nil, err
	}
	choice, err := chooseRegister(allowed, assigned, open, all, requestedID)
	if errors.Is(err, ErrShiftOnOtherRegister) {
		// invsys #52: with several open registers allowed, a sale on a free
		// register that controls shifts opens a second one (confirmed).
		multiShift, mErr := invoicecashregister.SelectMultiShift(db, companyID)
		if mErr != nil {
			return nil, mErr
		}
		if second := secondShiftChoice(allowed, requestedID, multiShift); second != nil {
			choice, err = second, nil
		}
	}
	if err != nil {
		return nil, err
	}
	// invsys #51 / #52: a register with the open shift of another user is
	// his until it is closed, for everybody (owners and managers too;
	// checked again when the document is saved).
	if choice.ShiftID == nil {
		shift, err := invoicecashregister.SelectOpenShiftOfRegister(db, choice.RegisterID)
		if err != nil {
			return nil, err
		}
		if err := registerFreeFor(shift, choice, user); err != nil {
			return nil, err
		}
	}
	return choice, nil
}

// secondShiftChoice: the register asked for a second open register, when the
// company allows several and the register controls shifts (a sale opens it);
// nil otherwise (pure, tested; invsys #52).
func secondShiftChoice(allowed []invoicecashregister.CashRegisterS, requestedID *int64, multiShift bool) *RegisterChoice {
	if !multiShift || requestedID == nil {
		return nil
	}
	for _, r := range allowed {
		if r.CashRegisterID == *requestedID && r.ShiftControl && usable(r) {
			return &RegisterChoice{RegisterID: r.CashRegisterID, RegisterName: r.Name, BranchCode: r.BranchCode,
				TerminalCode: r.TerminalCode, ShiftControl: true}
		}
	}
	return nil
}

// RegisterBusyError: the register controls shifts and another user has it
// (invsys #51). errors.Is(err, ErrRegisterBusy).
type RegisterBusyError struct {
	RegisterName string
	UserLabel    string
	OpenedAt     time.Time
}

func (e *RegisterBusyError) Error() string {
	return fmt.Sprintf("the cash register %s is in use by %s since %s (Costa Rica time): only he can use it until his shift is closed, by him, an owner or a manager",
		e.RegisterName, e.UserLabel, e.OpenedAt.In(costaRicaTime).Format("02/01/2006 15:04"))
}

func (e *RegisterBusyError) Is(target error) bool { return target == ErrRegisterBusy }

var costaRicaTime = time.FixedZone("CST", -6*3600)

// registerFreeFor: nil when the open shift of the register (or none) lets
// the user issue on it (pure, tested; invsys #51).
func registerFreeFor(shift *invoicecashregister.ShiftS, choice *RegisterChoice, user Requester) error {
	if shift == nil || shift.UserID == strings.TrimSpace(user.UID) {
		return nil
	}
	who := strings.TrimSpace(shift.UserID)
	if shift.UserLabel != nil && strings.TrimSpace(*shift.UserLabel) != "" {
		who = strings.TrimSpace(*shift.UserLabel)
	}
	return &RegisterBusyError{RegisterName: choice.RegisterName, UserLabel: who, OpenedAt: shift.OpenedAt}
}

// ClaimShiftForIssue runs in the transaction that saves a document, after
// ConfirmChoice. Every register: another user's open shift stops the save
// (RegisterBusyError, invsys #52). A register that controls shifts (#51): a
// user without his shift there gets one now (opening cash 0, auto_opened);
// a second open register needs ConfirmSecondShift (#52). Nothing happens for
// a user who already has his shift there or for a document of another system.
func ClaimShiftForIssue(exec dbmanager.Executor, companyID string, user Requester, choice *RegisterChoice) error {
	if choice == nil || choice.System || choice.ShiftID != nil {
		return nil
	}
	companyID = strings.TrimSpace(companyID)
	uid := strings.TrimSpace(user.UID)
	if err := invoicecashregister.LockCashier(exec, companyID, uid); err != nil {
		return err
	}
	current, err := invoicecashregister.SelectOpenShiftOfRegister(exec, choice.RegisterID)
	if err != nil {
		return err
	}
	if current != nil {
		if err := registerFreeFor(current, choice, user); err != nil {
			return err
		}
		id := current.ShiftID // his own shift (opened in the meantime)
		choice.ShiftID = &id
		return nil
	}
	if !choice.ShiftControl {
		return nil // a free register without shift control: no shift, as before
	}
	mine, err := invoicecashregister.SelectOpenShiftsOfUser(exec, companyID, uid)
	if err != nil {
		return err
	}
	multiShift, err := invoicecashregister.SelectMultiShift(exec, companyID)
	if err != nil {
		return err
	}
	if err := canOpenAnother(mine, multiShift, choice.RegisterID); err != nil {
		return err
	}
	if len(mine) > 0 && !choice.ConfirmSecondShift { // #52
		return ErrSecondShiftNotConfirmed
	}
	notes := "Opened automatically by a sale (register with shift control)"
	shift := &invoicecashregister.ShiftS{
		CompanyID:      companyID,
		CashRegisterID: choice.RegisterID,
		UserID:         uid,
		UserLabel:      userLabel(user),
		OpeningCash:    "0",
		OpeningNotes:   &notes,
		AutoOpened:     true,
	}
	switch err := shift.Open(exec); {
	case errors.Is(err, invoicecashregister.ErrRegisterHasOpenShift):
		// Another user opened it at the same moment.
		other, selErr := invoicecashregister.SelectOpenShiftOfRegister(exec, choice.RegisterID)
		if selErr == nil && other != nil {
			if busy := registerFreeFor(other, choice, user); busy != nil {
				return busy
			}
		}
		return ErrRegisterBusy
	case errors.Is(err, invoicecashregister.ErrUserHasOpenShift):
		return ErrUserHasOpenShift
	case err != nil:
		return err
	}
	id := shift.ShiftID
	choice.ShiftID, choice.AutoOpened = &id, true
	return nil
}

// ResolveRegisterForSystem decides the register of a document sent by another
// system (invsys #43). Each cashier of that system is a cash register copied
// from Aleph Invoicing, so the register is always the one requested (the
// caller checks it was sent), it must be one the user may use, and the
// document never goes into an Aleph Invoicing cash shift: the other system
// closes its own cash. Used by blinvoiceissued.
func ResolveRegisterForSystem(companyID string, user Requester, requestedID int64) (*RegisterChoice, error) {
	companyID = strings.TrimSpace(companyID)
	if requestedID <= 0 {
		return nil, ErrRegisterNotFound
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
	choice, err := chooseRegister(allowed, nil, nil, all, &requestedID) // no open shift: never in a shift
	if err != nil {
		return nil, err
	}
	choice.System = true // #51: no automatic shift either
	return choice, nil
}

// ConfirmChoice runs in the transaction that saves the document: the register
// must still be active and the shift still open (both stay locked until the
// commit, so they can not change in the middle).
func ConfirmChoice(exec dbmanager.Executor, companyID string, choice *RegisterChoice) error {
	registerStatus, branchStatus, shiftControl, found, err := invoicecashregister.LockRegisterForIssue(exec, companyID, choice.RegisterID)
	if err != nil {
		return err
	}
	if !found {
		return ErrRegisterNotFound
	}
	if registerStatus != invoicecashregister.StatusActive || branchStatus != invoicecashregister.StatusActive {
		return ErrRegisterInactive
	}
	choice.ShiftControl = shiftControl // #51: as it is now (ClaimShiftForIssue)
	if choice.ShiftID == nil {
		return nil
	}
	status, found, err := invoicecashregister.LockShiftForIssue(exec, *choice.ShiftID)
	if err != nil {
		return err
	}
	if !found || status != invoicecashregister.ShiftOpen {
		return ErrShiftClosedWhileSaving
	}
	return nil
}
