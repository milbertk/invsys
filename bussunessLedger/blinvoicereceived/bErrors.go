package blinvoicereceived

import (
	"errors"
	"fmt"
)

// Errors of the received documents (invsys #15, 2026-11-30). The handlers
// turn them into HTTP status codes:
//
//	"invalid ..."          -> 400
//	ErrNotFound            -> 404
//	ErrFileRemoved         -> 410
//	ErrNotHacienda         -> 409
//	ErrAlephKUnavailable   -> 409
//	ErrCheckRunning        -> 409
//	ErrMailboxOff          -> 409
//	ErrAnswerBusy          -> 409 (invsys #39, bAnswerSend.go)
var (
	// ErrNotHacienda: only companies with electronic invoice (Hacienda) receive documents.
	ErrNotHacienda = errors.New("receiver messages are only for companies with electronic invoice (Hacienda); complete the Company configuration first")
	// ErrAlephKUnavailable: the shared AlephK mailbox is not configured on this server.
	ErrAlephKUnavailable = errors.New("the AlephK mailbox is not available yet; use your own mailbox")
	// ErrCheckRunning: another check of the same mailbox is running.
	ErrCheckRunning = errors.New("this mailbox is being checked right now; try again in a moment")
	// ErrMailboxOff: the company did not choose how to receive the documents.
	ErrMailboxOff = errors.New("choose how to receive the documents first (Mailbox settings)")
	// ErrNotFound: the received document or file does not exist in this company.
	ErrNotFound = errors.New("the received document or file does not exist")
	// ErrFileRemoved: the content of the file was removed (old PDF).
	ErrFileRemoved = errors.New("this file was removed (PDF files are kept for a limited time; the XML files are kept)")
)

func invalid(format string, args ...any) error {
	return fmt.Errorf("invalid: "+format, args...)
}
