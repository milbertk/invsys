package blinvoicecompanyuser

import (
	"errors"
	"fmt"
)

// Errors of the invsys users and permissions (invsys #14, 2026-11-30).
// The handlers turn them into HTTP status codes:
//
//	"invalid ..."        -> 400
//	ErrNotMember         -> 404
//	ErrFullAccessRole    -> 409
//	ErrNotActivated      -> 409
var (
	// ErrNotMember: the user is not an active member of the company in AlephK.
	ErrNotMember = errors.New("the user is not an active member of this company in AlephK")
	// ErrFullAccessRole: owners and managers already have every option.
	ErrFullAccessRole = errors.New("owners and managers already have every invoicing option")
	// ErrNotActivated: invoicing is not activated for the company yet.
	ErrNotActivated = errors.New("invoicing is not activated for this company yet (choose the country first)")
)

func invalid(format string, args ...any) error {
	return fmt.Errorf("invalid permissions: "+format, args...)
}
