package invoicecompanyuser

import (
	"fmt"
	"strings"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
)

// Permissions of the local users (invsys #14): public.tbl_inv_company_user_permission.
// Each row is one invsys option (INV_*_ACCESS, the menu key) of one user.

// SelectPermissionCodes returns the option codes of one local user, sorted.
func SelectPermissionCodes(companyUserID int64) ([]string, error) {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, fmt.Errorf("database connection error: %w", err)
	}
	rows, err := db.Query(`
		SELECT permission_code
		FROM public.tbl_inv_company_user_permission
		WHERE company_user_id = $1
		ORDER BY permission_code
	`, companyUserID)
	if err != nil {
		return nil, fmt.Errorf("failed to select permissions: %w", err)
	}
	defer rows.Close()
	return readCodes(rows)
}

// SelectCompanyPermissions returns the option codes of every local user of
// the company, by company_user_id.
func SelectCompanyPermissions(companyID string) (map[int64][]string, error) {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, fmt.Errorf("database connection error: %w", err)
	}
	rows, err := db.Query(`
		SELECT p.company_user_id, p.permission_code
		FROM public.tbl_inv_company_user_permission p
		JOIN public.tbl_inv_company_user u ON u.company_user_id = p.company_user_id
		WHERE u.company_id = $1
		ORDER BY p.company_user_id, p.permission_code
	`, strings.TrimSpace(companyID))
	if err != nil {
		return nil, fmt.Errorf("failed to select company permissions: %w", err)
	}
	defer rows.Close()

	result := map[int64][]string{}
	for rows.Next() {
		var id int64
		var code string
		if err := rows.Scan(&id, &code); err != nil {
			return nil, fmt.Errorf("failed to read permission: %w", err)
		}
		result[id] = append(result[id], strings.TrimSpace(code))
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read permissions: %w", err)
	}
	return result, nil
}

// ReplacePermissions deletes the options of the user and saves the given
// ones (use it inside a transaction).
func ReplacePermissions(exec dbmanager.Executor, companyUserID int64, codes []string, grantedBy string) error {
	if _, err := exec.Exec(`
		DELETE FROM public.tbl_inv_company_user_permission WHERE company_user_id = $1
	`, companyUserID); err != nil {
		return fmt.Errorf("failed to delete permissions: %w", err)
	}
	for _, code := range codes {
		if _, err := exec.Exec(`
			INSERT INTO public.tbl_inv_company_user_permission (company_user_id, permission_code, granted_by_user_id)
			VALUES ($1, $2, NULLIF($3, ''))
		`, companyUserID, code, strings.TrimSpace(grantedBy)); err != nil {
			return fmt.Errorf("failed to save permission %s: %w", code, err)
		}
	}
	return nil
}

func readCodes(rows interface {
	Next() bool
	Scan(dest ...any) error
	Err() error
}) ([]string, error) {
	codes := []string{}
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err != nil {
			return nil, fmt.Errorf("failed to read permission: %w", err)
		}
		codes = append(codes, strings.TrimSpace(code))
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read permissions: %w", err)
	}
	return codes, nil
}
