package blinvoicekeystatus

import (
	"errors"

	"github.com/milbertk/invsys/bussunessLedger/blhaciendaapi"
)

// Errors of "Check a key" (invsys #18, 2026-12-02). The handler turns them
// into HTTP status codes:
//
//	"invalid ..."        -> 400
//	ErrNotHacienda       -> 409
//	ErrNoCredentials     -> 409
//	ErrBadCredentials    -> 409
//	ErrNotAllowed        -> 409
//	ErrTooManyChecks     -> 429
//	ErrUnavailable       -> 503
var (
	// ErrNotHacienda: only companies with electronic invoice (Hacienda) can ask Hacienda.
	ErrNotHacienda = errors.New("checking a key is only for companies with electronic invoice (Hacienda); complete the Company configuration first")
	// ErrNoCredentials: Hacienda is asked with the ATV API user of the company.
	ErrNoCredentials = errors.New("save the ATV API user and password of Hacienda in Company configuration first")
	// ErrTooManyChecks: limit per company and hour (protects the ATV user of the company).
	ErrTooManyChecks = errors.New("too many keys checked in the last hour; try again later")

	ErrBadCredentials = blhaciendaapi.ErrBadCredentials
	ErrNotAllowed     = blhaciendaapi.ErrNotAllowed
	ErrUnavailable    = blhaciendaapi.ErrUnavailable
)
