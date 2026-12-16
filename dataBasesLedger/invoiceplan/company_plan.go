package invoiceplan

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
)

// Status of a company plan (tbl_inv_company_plan.status).
const (
	StatusPending   = "PENDING"   // chosen, waiting for activation (sql/05_activate_plan.sql)
	StatusActive    = "ACTIVE"    // in use
	StatusRejected  = "REJECTED"  // not approved (the company can ask again)
	StatusCancelled = "CANCELLED" // replaced or stopped
	StatusExpired   = "EXPIRED"   // ended (optional tidy-up, see sql/05)
)

// CompanyPlanS represents one row of public.tbl_inv_company_plan (the control table).
type CompanyPlanS struct {
	CompanyPlanID    int64      `json:"companyPlanId"`
	CompanyID        string     `json:"companyId"`
	PlanCode         string     `json:"planCode"`
	Status           string     `json:"status"`
	RequestedByUID   *string    `json:"-"`
	RequestedByEmail *string    `json:"requestedByEmail,omitempty"`
	RequestedAt      time.Time  `json:"requestedAt"`
	StartsAt         *time.Time `json:"startsAt,omitempty"`
	EndsAt           *time.Time `json:"endsAt,omitempty"`
	ActivatedAt      *time.Time `json:"activatedAt,omitempty"`
	ActivatedBy      *string    `json:"-"`
	StatusNote       *string    `json:"-"`
	CreatedAt        time.Time  `json:"createdAt"`
	UpdatedAt        time.Time  `json:"updatedAt"`
}

const companyPlanColumns = `
	company_plan_id, company_id, plan_code, status, requested_by_uid, requested_by_email,
	requested_at, starts_at, ends_at, activated_at, activated_by, status_note, created_at, updated_at
`

func scanCompanyPlan(row scanner, c *CompanyPlanS) error {
	return row.Scan(
		&c.CompanyPlanID, &c.CompanyID, &c.PlanCode, &c.Status, &c.RequestedByUID, &c.RequestedByEmail,
		&c.RequestedAt, &c.StartsAt, &c.EndsAt, &c.ActivatedAt, &c.ActivatedBy, &c.StatusNote, &c.CreatedAt, &c.UpdatedAt,
	)
}

// SelectCompanyPlanByStatus returns the company plan with that status
// (PENDING or ACTIVE: at most one each). nil, nil when there is none.
func SelectCompanyPlanByStatus(companyID, status string) (*CompanyPlanS, error) {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, fmt.Errorf("database connection error: %w", err)
	}
	companyID = strings.TrimSpace(companyID)
	if companyID == "" {
		return nil, fmt.Errorf("companyId is required")
	}
	var c CompanyPlanS
	err = scanCompanyPlan(db.QueryRow(`
		SELECT `+companyPlanColumns+`
		FROM public.tbl_inv_company_plan
		WHERE company_id = $1 AND status = $2
		ORDER BY requested_at DESC
		LIMIT 1
	`, companyID, status), &c)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to select company plan: %w", err)
	}
	return &c, nil
}

// TrialUsed tells whether the company already had a trial plan (any status
// except REJECTED): the trial is given once per company.
func TrialUsed(companyID string) (bool, error) {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return false, fmt.Errorf("database connection error: %w", err)
	}
	var used bool
	if err := db.QueryRow(`
		SELECT EXISTS (
			SELECT 1
			FROM public.tbl_inv_company_plan cp
			JOIN public.tbl_inv_plan p ON p.plan_code = cp.plan_code
			WHERE cp.company_id = $1
			  AND p.is_trial
			  AND cp.status <> 'REJECTED'
		)
	`, strings.TrimSpace(companyID)).Scan(&used); err != nil {
		return false, fmt.Errorf("failed to check the trial: %w", err)
	}
	return used, nil
}

// Insert saves a new company plan (PENDING, or ACTIVE when auto-activated).
// Run it inside a transaction.
func (c *CompanyPlanS) Insert(exec dbmanager.Executor) error {
	err := exec.QueryRow(`
		INSERT INTO public.tbl_inv_company_plan
			(company_id, plan_code, status, requested_by_uid, requested_by_email,
			 starts_at, ends_at, activated_at, activated_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		RETURNING company_plan_id, requested_at, created_at, updated_at
	`, c.CompanyID, c.PlanCode, c.Status, c.RequestedByUID, c.RequestedByEmail,
		c.StartsAt, c.EndsAt, c.ActivatedAt, c.ActivatedBy,
	).Scan(&c.CompanyPlanID, &c.RequestedAt, &c.CreatedAt, &c.UpdatedAt)
	if err != nil {
		return fmt.Errorf("failed to save company plan: %w", err)
	}
	return nil
}

// CancelActive ends today the ACTIVE plan of the company (used before an
// auto-activated plan replaces it). Run it inside a transaction.
func CancelActive(exec dbmanager.Executor, companyID, replacedBy string) error {
	if _, err := exec.Exec(`
		UPDATE public.tbl_inv_company_plan
		SET status      = 'CANCELLED',
		    ends_at     = GREATEST(COALESCE(starts_at, current_date), current_date),
		    status_note = COALESCE(status_note || ' | ', '') || 'replaced by ' || $2,
		    updated_at  = now()
		WHERE company_id = $1 AND status = 'ACTIVE'
	`, strings.TrimSpace(companyID), replacedBy); err != nil {
		return fmt.Errorf("failed to cancel the active plan: %w", err)
	}
	return nil
}
