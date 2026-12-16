package blinvoicecashregister

import "errors"

// Branches, cash registers and cashier shifts (invsys #26, 2026-12-05).
//
//   - Branch (sucursal, 3 digits) and register (terminal / punto de venta,
//     5 digits): the consecutive of every document starts with them, and each
//     register has its own counters (tbl_inv_document_sequence). The register
//     chosen when a document is issued gives both codes.
//   - Exactly one register is the company's default; it is created on the
//     fly (from the Company configuration codes, or 001 / 00001) for a company
//     that has none. Its codes are copied into the Company configuration, so
//     both screens show the same branch and terminal.
//   - A register (or branch) that was already used is never deleted: it is
//     made inactive. The default register can not be inactive or deleted:
//     choose another default first. Codes of a register that issued documents
//     can not change (create a new register).
//   - Users: owners and managers use any register. A user assigned to
//     registers uses only those; a user with no registers uses the default.
//   - Shift: opened with the colones in the drawer, closed with a cash count.
//     A document issued by the cashier on the register of his open shift is
//     linked to it. Expected cash = opening + cash sales - cash refunds -
//     cash purchases (payment method 01, not on credit).

var (
	// ErrSetupFirst: the company has no invoicing setup yet.
	ErrSetupFirst = errors.New("invalid cash register: complete the Company configuration first")
	// ErrBranchNotFound: the branch does not exist in this company.
	ErrBranchNotFound = errors.New("branch not found")
	// ErrRegisterNotFound: the register does not exist in this company.
	ErrRegisterNotFound = errors.New("cash register not found")
	// ErrShiftNotFound: the shift does not exist in this company.
	ErrShiftNotFound = errors.New("shift not found")
	// ErrDuplicateBranchCode: another branch of the company has that code.
	ErrDuplicateBranchCode = errors.New("invalid branch: another branch of the company already has this code")
	// ErrDuplicateTerminalCode: another register of the branch has that code.
	ErrDuplicateTerminalCode = errors.New("invalid cash register: another register of this branch already has this terminal code")
	// ErrBranchInUse: the branch has registers (delete or move them first).
	ErrBranchInUse = errors.New("the branch has cash registers: it can not be deleted (make it inactive instead)")
	// ErrBranchHasActiveRegisters: an active register stops the branch being inactive.
	ErrBranchHasActiveRegisters = errors.New("the branch has active cash registers: make them inactive first")
	// ErrBranchUsed: the branch code can not change after its registers issued documents.
	ErrBranchUsed = errors.New("the registers of this branch already issued documents: its code can not change (create a new branch)")
	// ErrBranchInactive: a register can not be active in an inactive branch.
	ErrBranchInactive = errors.New("invalid cash register: the branch is inactive")
	// ErrRegisterInUse: the register issued documents or had shifts.
	ErrRegisterInUse = errors.New("the cash register was already used: it can not be deleted (make it inactive instead)")
	// ErrRegisterUsed: the codes can not change after the register issued documents.
	ErrRegisterUsed = errors.New("the cash register already issued documents: its branch and terminal can not change (create a new register)")
	// ErrDefaultRegister: the default register can not be inactive or deleted.
	ErrDefaultRegister = errors.New("this is the default cash register: choose another default register first")
	// ErrRegisterOpenShift: the register has an open shift.
	ErrRegisterOpenShift = errors.New("the cash register has an open shift: close it first")
	// ErrRegisterInactive: the register (or its branch) is inactive.
	ErrRegisterInactive = errors.New("the cash register is inactive")
	// ErrRegisterNotAllowed: the user can not use that register.
	ErrRegisterNotAllowed = errors.New("you can not use this cash register: ask the owner or a manager of the company")
	// ErrNoRegister: the user has no active register to use.
	ErrNoRegister = errors.New("you have no active cash register: ask the owner or a manager of the company")
	// ErrRegisterHasOpenShift: the register already has an open shift.
	ErrRegisterHasOpenShift = errors.New("the cash register already has an open shift")
	// ErrUserHasOpenShift: the user already has an open shift in the company.
	ErrUserHasOpenShift = errors.New("you already have an open cash register: close it first (or ask an owner to turn on \"A user can work with several open cash registers at the same time\")")
	// ErrShiftClosed: the shift is already closed.
	ErrShiftClosed = errors.New("the shift is already closed")
	// ErrNotYourShift: only the cashier, an owner or a manager can see or close it.
	ErrNotYourShift = errors.New("this shift belongs to another cashier: only he, an owner or a manager can use it")
	// ErrShiftOnOtherRegister: the cashier has an open shift on another register.
	ErrShiftOnOtherRegister = errors.New("you have an open shift on another cash register: issue on the register of one of your open shifts")
	// ErrMovementNotFound: the cash movement does not exist in this company (invsys #33).
	ErrMovementNotFound = errors.New("cash movement not found")
	// ErrPickupTooBig: the pickup is more than the cash the drawer should have.
	ErrPickupTooBig = errors.New("the pickup is more than the cash the drawer should have")
	// ErrMovementCancelled: the movement was already cancelled.
	ErrMovementCancelled = errors.New("the cash movement is already cancelled")
	// ErrOnlyFullAccess: only an owner or a manager can do it.
	ErrOnlyFullAccess = errors.New("only the owner or a manager of the company can do this")
	// ErrRegisterBusy (invsys #51): a register that controls shifts has the open
	// shift of another user (RegisterBusyError has who and since when).
	ErrRegisterBusy = errors.New("the cash register is in use by another user until his shift is closed")
	// ErrSecondShiftNotConfirmed (invsys #52): the user already has an open
	// register; a second one needs his explicit confirmation.
	ErrSecondShiftNotConfirmed = errors.New("you already have an open cash register: confirm that you want to open a second one")
	// ErrShiftClosedWhileSaving: the shift was closed while the document was being saved.
	ErrShiftClosedWhileSaving = errors.New("your shift was closed while the document was being saved: open a new shift and try again")
)
