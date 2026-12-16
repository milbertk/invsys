package invoicecashregister

import (
	"fmt"
	"strings"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
)

// Users who can sell on a register (public.tbl_inv_cash_register_user). A
// user with no rows works on the default register; a user with rows works
// only on those registers. Owners and managers can use any register.

// SelectRegisterUsers returns the users of every register of the company:
// register id -> user ids (ordered).
func SelectRegisterUsers(exec dbmanager.Executor, companyID string) (map[int64][]string, error) {
	rows, err := exec.Query(`
		SELECT ru.cash_register_id, ru.user_id
		FROM public.tbl_inv_cash_register_user ru
		JOIN public.tbl_inv_cash_register r ON r.cash_register_id = ru.cash_register_id
		WHERE r.company_id = $1
		ORDER BY ru.cash_register_id, ru.user_id
	`, strings.TrimSpace(companyID))
	if err != nil {
		return nil, fmt.Errorf("failed to select the users of the cash registers: %w", err)
	}
	defer rows.Close()
	users := map[int64][]string{}
	for rows.Next() {
		var registerID int64
		var userID string
		if err := rows.Scan(&registerID, &userID); err != nil {
			return nil, fmt.Errorf("failed to read the users of the cash registers: %w", err)
		}
		users[registerID] = append(users[registerID], userID)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read the users of the cash registers: %w", err)
	}
	return users, nil
}

// ReplaceRegisterUsers saves the full list of users of a register.
func ReplaceRegisterUsers(exec dbmanager.Executor, registerID int64, userIDs []string, createdBy string) error {
	if _, err := exec.Exec(`
		DELETE FROM public.tbl_inv_cash_register_user WHERE cash_register_id = $1
	`, registerID); err != nil {
		return fmt.Errorf("failed to clear the users of the cash register: %w", err)
	}
	for _, userID := range userIDs {
		if _, err := exec.Exec(`
			INSERT INTO public.tbl_inv_cash_register_user (cash_register_id, user_id, created_by)
			VALUES ($1, $2, $3)
			ON CONFLICT (cash_register_id, user_id) DO NOTHING
		`, registerID, userID, createdBy); err != nil {
			return fmt.Errorf("failed to save the users of the cash register: %w", err)
		}
	}
	return nil
}

// SelectRegisterIDsOfUser returns the registers assigned to the user in the
// company (empty = none assigned).
func SelectRegisterIDsOfUser(exec dbmanager.Executor, companyID, userID string) ([]int64, error) {
	rows, err := exec.Query(`
		SELECT ru.cash_register_id
		FROM public.tbl_inv_cash_register_user ru
		JOIN public.tbl_inv_cash_register r ON r.cash_register_id = ru.cash_register_id
		WHERE r.company_id = $1 AND ru.user_id = $2
		ORDER BY ru.cash_register_id
	`, strings.TrimSpace(companyID), strings.TrimSpace(userID))
	if err != nil {
		return nil, fmt.Errorf("failed to select the cash registers of the user: %w", err)
	}
	defer rows.Close()
	ids := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("failed to read the cash registers of the user: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read the cash registers of the user: %w", err)
	}
	return ids, nil
}
