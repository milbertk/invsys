package invoicecashregister

import (
	"database/sql"
	"fmt"
	"strings"
	"time"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
)

// Company rules of the cash registers (invsys #33; several shifts #35).

// SelectOnlyAssigned tells if only the users assigned to a register can use
// it (tbl_inv_company.cash_register_only_assigned). false when the company
// does not exist (its other checks answer that case).
func SelectOnlyAssigned(exec dbmanager.Executor, companyID string) (bool, error) {
	var value bool
	err := exec.QueryRow(`
		SELECT cash_register_only_assigned FROM public.tbl_inv_company WHERE company_id = $1
	`, strings.TrimSpace(companyID)).Scan(&value)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("failed to read the cash register rules: %w", err)
	}
	return value, nil
}

// UpdateOnlyAssigned saves the rule; false when the company does not exist.
func UpdateOnlyAssigned(exec dbmanager.Executor, companyID string, value bool) (bool, error) {
	result, err := exec.Exec(`
		UPDATE public.tbl_inv_company SET cash_register_only_assigned = $2 WHERE company_id = $1
	`, strings.TrimSpace(companyID), value)
	if err != nil {
		return false, fmt.Errorf("failed to save the cash register rules: %w", err)
	}
	n, _ := result.RowsAffected()
	return n > 0, nil
}

// SelectMultiShift tells if a cashier can keep open shifts on several
// registers at the same time (tbl_inv_company.cash_register_multi_shift,
// invsys #35). false when the company does not exist.
func SelectMultiShift(exec dbmanager.Executor, companyID string) (bool, error) {
	var value bool
	err := exec.QueryRow(`
		SELECT cash_register_multi_shift FROM public.tbl_inv_company WHERE company_id = $1
	`, strings.TrimSpace(companyID)).Scan(&value)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("failed to read the cash register rules: %w", err)
	}
	return value, nil
}

// UpdateMultiShift saves the rule; false when the company does not exist.
func UpdateMultiShift(exec dbmanager.Executor, companyID string, value bool) (bool, error) {
	result, err := exec.Exec(`
		UPDATE public.tbl_inv_company SET cash_register_multi_shift = $2 WHERE company_id = $1
	`, strings.TrimSpace(companyID), value)
	if err != nil {
		return false, fmt.Errorf("failed to save the cash register rules: %w", err)
	}
	n, _ := result.RowsAffected()
	return n > 0, nil
}

// BusyRegisterS is a register with an open shift of another user (invsys #51).
type BusyRegisterS struct {
	CashRegisterID int64     `json:"cashRegisterId"`
	UserLabel      *string   `json:"userLabel"`
	OpenedAt       time.Time `json:"openedAt"`
}

// SelectBusyRegisters returns the registers of the company with an open shift
// of another user than userID, with who has it and since when (invsys #51).
func SelectBusyRegisters(exec dbmanager.Executor, companyID, userID string) ([]BusyRegisterS, error) {
	rows, err := exec.Query(`
		SELECT cash_register_id, user_label, opened_at FROM public.tbl_inv_cash_shift
		WHERE company_id = $1 AND status = 'OPEN' AND user_id <> $2
		ORDER BY cash_register_id
	`, strings.TrimSpace(companyID), strings.TrimSpace(userID))
	if err != nil {
		return nil, fmt.Errorf("failed to select the busy cash registers: %w", err)
	}
	defer rows.Close()
	list := []BusyRegisterS{}
	for rows.Next() {
		var b BusyRegisterS
		if err := rows.Scan(&b.CashRegisterID, &b.UserLabel, &b.OpenedAt); err != nil {
			return nil, fmt.Errorf("failed to read the busy cash registers: %w", err)
		}
		list = append(list, b)
	}
	return list, rows.Err()
}

// SelectBusyRegisterIDs returns the registers of the company that have an
// open shift of another user than userID.
func SelectBusyRegisterIDs(exec dbmanager.Executor, companyID, userID string) ([]int64, error) {
	rows, err := exec.Query(`
		SELECT cash_register_id FROM public.tbl_inv_cash_shift
		WHERE company_id = $1 AND status = 'OPEN' AND user_id <> $2
		ORDER BY cash_register_id
	`, strings.TrimSpace(companyID), strings.TrimSpace(userID))
	if err != nil {
		return nil, fmt.Errorf("failed to select the busy cash registers: %w", err)
	}
	defer rows.Close()
	ids := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("failed to read the busy cash registers: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read the busy cash registers: %w", err)
	}
	return ids, nil
}
