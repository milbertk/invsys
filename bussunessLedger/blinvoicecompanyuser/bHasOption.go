package blinvoicecompanyuser

import (
	"fmt"
	"strings"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
	"github.com/milbertk/invsys/dataBasesLedger/invoicecompanyuser"
)

// HasOption tells if the user can use an invsys option (INV_*_ACCESS) in the
// company (invsys #15, 2026-11-30; first step of "decision B": the backend
// checks the options too, not only the menu).
//
//   - OWNER / MANAGER (session role): always.
//   - Other users: only an active local user with that option saved on the
//     Permissions screen.
//
// role comes from the validated session, never from the request.
func HasOption(companyID, userID, role, code string) (bool, error) {
	if IsFullAccessRole(role) {
		return true, nil
	}
	code = strings.ToUpper(strings.TrimSpace(code))
	if code == "" {
		return false, nil
	}
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return false, fmt.Errorf("database connection error: %w", err)
	}
	local, err := invoicecompanyuser.SelectCompanyUser(db, companyID, userID)
	if err != nil {
		return false, err
	}
	if local == nil || !local.Active {
		return false, nil
	}
	codes, err := invoicecompanyuser.SelectPermissionCodes(local.CompanyUserID)
	if err != nil {
		return false, err
	}
	for _, c := range codes {
		if c == code {
			return true, nil
		}
	}
	return false, nil
}
