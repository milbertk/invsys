package invoicecompany

import (
	"fmt"
	"strings"
	"time"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
)

// EconomicActivityS represents one row of public.tbl_inv_economic_activity
// (invsys #3): an activity registered in Hacienda for the company. Each
// invoice uses one of them; IsDefault = used when the invoice chooses none.
type EconomicActivityS struct {
	CompanyID    string    `json:"companyId"`
	ActivityCode string    `json:"code"`
	Description  *string   `json:"description,omitempty"`
	IsDefault    bool      `json:"isDefault"`
	Active       bool      `json:"active"`
	CreatedAt    time.Time `json:"createdAt"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

// SelectActivities returns the activities of a company: active first, the
// default on top, then by code. includeInactive=false hides the old ones.
func SelectActivities(companyID string, includeInactive bool) ([]EconomicActivityS, error) {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, fmt.Errorf("database connection error: %w", err)
	}
	companyID = strings.TrimSpace(companyID)
	if companyID == "" {
		return nil, fmt.Errorf("companyId is required")
	}

	rows, err := db.Query(`
		SELECT company_id, activity_code, description, is_default, active, created_at, updated_at
		FROM public.tbl_inv_economic_activity
		WHERE company_id = $1
		  AND ($2 OR active)
		ORDER BY active DESC, is_default DESC, activity_code
	`, companyID, includeInactive)
	if err != nil {
		return nil, fmt.Errorf("failed to select economic activities: %w", err)
	}
	defer rows.Close()

	activities := []EconomicActivityS{}
	for rows.Next() {
		var a EconomicActivityS
		if err := rows.Scan(&a.CompanyID, &a.ActivityCode, &a.Description, &a.IsDefault, &a.Active, &a.CreatedAt, &a.UpdatedAt); err != nil {
			return nil, fmt.Errorf("failed to read economic activity: %w", err)
		}
		activities = append(activities, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read economic activities: %w", err)
	}
	return activities, nil
}

// ReplaceActivities makes `activities` the active list of the company:
// they are inserted/updated as active; the ones not in the list become
// inactive (kept as history, never deleted). Run it inside a transaction.
func ReplaceActivities(exec dbmanager.Executor, companyID string, activities []EconomicActivityS) error {
	companyID = strings.TrimSpace(companyID)

	// 1) Nobody is default / everything inactive (the list turns them on again).
	if _, err := exec.Exec(`
		UPDATE public.tbl_inv_economic_activity
		SET is_default = FALSE,
		    active     = FALSE,
		    updated_at = now()
		WHERE company_id = $1
	`, companyID); err != nil {
		return fmt.Errorf("failed to reset economic activities: %w", err)
	}

	// 2) The new list.
	for _, a := range activities {
		if _, err := exec.Exec(`
			INSERT INTO public.tbl_inv_economic_activity (company_id, activity_code, description, is_default, active)
			VALUES ($1, $2, $3, $4, TRUE)
			ON CONFLICT (company_id, activity_code) DO UPDATE SET
				description = EXCLUDED.description,
				is_default  = EXCLUDED.is_default,
				active      = TRUE,
				updated_at  = now()
		`, companyID, a.ActivityCode, a.Description, a.IsDefault); err != nil {
			return fmt.Errorf("failed to save economic activity %s: %w", a.ActivityCode, err)
		}
	}
	return nil
}
