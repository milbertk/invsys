package blinvoicecompanyuser

import (
	"strings"

	"github.com/milbertk/invsys/dataBasesLedger/invoicecompanyuser"
)

// Sync of the local users with AlephK (invsys #14). AlephK is the source of
// the members, their names and their role; the local table keeps a copy.

// syncAction says what to do with a local user after comparing him with AlephK.
type syncAction int

const (
	syncNothing syncAction = iota // the same data: only the check time
	syncUpdate                    // role, name, e-mail or active changed
)

// planSync compares the local user with the AlephK data and returns the
// action and the row to save (pure, tested). member == nil means the user is
// no longer a member of the company in AlephK (he becomes inactive).
func planSync(local invoicecompanyuser.InvCompanyUserS, member *invoicecompanyuser.AlephKMemberS) (syncAction, invoicecompanyuser.InvCompanyUserS) {
	next := local
	if member == nil {
		next.Active = false
	} else {
		next.Active = true
		next.Role = NormalizeRole(member.Role)
		next.Email = optional(member.Email, local.Email)
		next.DisplayName = optional(member.DisplayName, local.DisplayName)
	}
	changed := next.Active != local.Active ||
		NormalizeRole(next.Role) != NormalizeRole(local.Role) ||
		value(next.Email) != value(local.Email) ||
		value(next.DisplayName) != value(local.DisplayName)
	if changed {
		return syncUpdate, next
	}
	return syncNothing, next
}

// optional: the AlephK value, or the saved one when AlephK has none.
func optional(fromAlephK string, saved *string) *string {
	text := strings.TrimSpace(fromAlephK)
	if text == "" {
		return saved
	}
	if len([]rune(text)) > 200 {
		text = string([]rune(text)[:200])
	}
	return &text
}

func value(text *string) string {
	if text == nil {
		return ""
	}
	return strings.TrimSpace(*text)
}

func ptr(text string) *string {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	if len([]rune(text)) > 200 {
		text = string([]rune(text)[:200])
	}
	return &text
}
