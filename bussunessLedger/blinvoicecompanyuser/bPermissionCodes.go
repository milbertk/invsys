package blinvoicecompanyuser

import (
	"sort"
	"strings"
)

// Options of invsys that the owner or a manager can give to a user
// (invsys #14). They are the menu keys of the invsys frontend
// (src/Modules/invsys/mainInvsys/templates/invsysMenu.js, MENU_ITEMS): add a
// new screen there AND here.
//
// Not in the list:
//
//	INV_HOME_ACCESS         Home is open to every member.
//	INV_PERMISSIONS_ACCESS  only OWNER / MANAGER manage permissions (decided
//	                        2026-11-30), so it is never given to a user.
var PermissionCodes = []string{
	"INV_INVOICES_ACCESS",
	"INV_CREDIT_NOTES_ACCESS",
	"INV_CANCELLATIONS_ACCESS",
	"INV_DEBIT_NOTES_ACCESS",
	"INV_ISSUED_DOCUMENTS_ACCESS", // Issued documents window (invsys #22)
	"INV_PURCHASE_INVOICES_ACCESS",
	"INV_EXPORT_INVOICES_ACCESS",
	"INV_PAYMENT_RECEIPTS_ACCESS",
	"INV_RECEIVER_MESSAGES_ACCESS",
	"INV_KEY_STATUS_ACCESS",       // Check a key at Hacienda (invsys #18)
	"INV_CASH_REGISTERS_ACCESS",   // Cash registers: open and close my shift (invsys #26)
	"INV_POS_ACCESS",              // Point of sale (invsys #28)
	"INV_CASH_CLOSING_ACCESS",     // Cash closing: pickups and the close of the shifts (invsys #33)
	"INV_IMPORT_DOCUMENTS_ACCESS", // Import invoices from Excel / CSV (invsys #30)
	"INV_REPORTS_ACCESS",          // Reports (invsys #34)
	"INV_PRODUCTS_ACCESS",
	"INV_CUSTOMERS_ACCESS",
	"INV_OTHER_CHARGES_ACCESS",
	"INV_COMPANY_SETUP_ACCESS",
}

// FullAccessRoles always have every option (same rule as AlephTelos).
var FullAccessRoles = map[string]bool{
	"OWNER":   true,
	"MANAGER": true,
}

// IsFullAccessRole tells if the AlephK role has every option.
func IsFullAccessRole(role string) bool {
	return FullAccessRoles[NormalizeRole(role)]
}

// NormalizeRole: upper case, no spaces.
func NormalizeRole(role string) string {
	return strings.ToUpper(strings.TrimSpace(role))
}

// NormalizePermissionCodes checks the codes against PermissionCodes, removes
// repeated ones and sorts them (pure, tested).
func NormalizePermissionCodes(codes []string) ([]string, error) {
	allowed := map[string]bool{}
	for _, code := range PermissionCodes {
		allowed[code] = true
	}
	seen := map[string]bool{}
	result := []string{}
	for _, raw := range codes {
		code := strings.ToUpper(strings.TrimSpace(raw))
		if code == "" || seen[code] {
			continue
		}
		if code == "INV_PERMISSIONS_ACCESS" {
			return nil, invalid("the Permissions option is only for owners and managers")
		}
		if !allowed[code] {
			return nil, invalid("unknown option %q", raw)
		}
		seen[code] = true
		result = append(result, code)
	}
	sort.Strings(result)
	return result, nil
}

// knownCodes keeps only the codes that are still options (an option removed
// from the menu is not sent to the screen).
func knownCodes(codes []string) []string {
	allowed := map[string]bool{}
	for _, code := range PermissionCodes {
		allowed[code] = true
	}
	result := []string{}
	for _, code := range codes {
		if allowed[strings.TrimSpace(code)] {
			result = append(result, strings.TrimSpace(code))
		}
	}
	return result
}
