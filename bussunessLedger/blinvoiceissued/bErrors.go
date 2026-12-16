package blinvoiceissued

import (
	"errors"
	"fmt"
)

// Errors of the issued documents (invsys #21, 2026-12-02). The handlers turn
// them into HTTP status codes:
//
//	"invalid ..."        -> 400
//	ErrNotFound          -> 404
//	ErrSetupIncomplete   -> 409
//	ErrNoActivePlan      -> 409
//	ErrPlanLimit         -> 409
//	ErrTypeNotAllowed    -> 409
//	ErrAlreadyCancelled  -> 409
//	ErrAlreadyReplaced   -> 409
//	ErrSendingBusy       -> 409 (#24)
//	ErrEmailOff          -> 409 (#24)
//	ErrPosShiftRequired  -> 409 (#28)
//	ErrDuplicateExternal -> 409 with the first document (#29, DuplicateExternalError)
//	ErrReceiverConflict  -> 409 (#29)
var (
	// ErrNotFound: the document (or its file) does not exist in this company.
	ErrNotFound = errors.New("the document does not exist")
	// ErrSetupIncomplete: the company configuration misses data the document needs.
	ErrSetupIncomplete = errors.New("complete the Company configuration first")
	// ErrNoActivePlan: the company has no active plan.
	ErrNoActivePlan = errors.New("your company has no active plan; choose one in Plans")
	// ErrPlanLimit: the plan already used all its documents.
	ErrPlanLimit = errors.New("your plan has no documents left for this period; choose a bigger plan in Plans")
	// ErrTypeNotAllowed: the document type is not available for the billing mode of the company.
	ErrTypeNotAllowed = errors.New("this document type is not available for your company")
	// ErrAlreadyCancelled: the document was already cancelled by a credit note.
	ErrAlreadyCancelled = errors.New("this document is already cancelled")
	// ErrAlreadyReplaced: the document was already replaced by another one.
	ErrAlreadyReplaced = errors.New("this document was already replaced by another one")
	// ErrSendingBusy: the document is being sent or checked right now (#24).
	ErrSendingBusy = errors.New("the document is being sent to Hacienda right now; wait a few seconds")
	// ErrEmailOff: the server has no SMTP settings (#24).
	ErrEmailOff = errors.New("e-mail is off on the server (SMTP settings missing in .env)")
	// ErrPosShiftRequired: the point of sale needs the open shift of the cashier (#28).
	ErrPosShiftRequired = errors.New("the point of sale needs your open shift: open it in Cash registers")
	// ErrDuplicateExternal: the sale of the other system was already invoiced (#29).
	ErrDuplicateExternal = errors.New("this sale of the other system was already invoiced")
	// ErrReceiverConflict: the customer sent with the document was created by
	// another save at the same moment (#29).
	ErrReceiverConflict = errors.New("the customer of this document was saved at the same moment by another user; send the document again")
)

func invalid(format string, args ...any) error {
	return fmt.Errorf("invalid: "+format, args...)
}

// setupMissing explains which data of the Company configuration is missing.
func setupMissing(format string, args ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrSetupIncomplete}, args...)...)
}
