package invoiceplan

import (
	"fmt"
	"strings"
	"time"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
)

// Invoicing plans (invsys #8, 2026-11-24). Tables in sql/04_migration_plans.sql.

// Invoice types of a plan (tbl_inv_plan.invoice_type).
const (
	InvoiceTypeSimple     = "SIMPLE"     // invoices without Hacienda (CR no electronic, US)
	InvoiceTypeElectronic = "ELECTRONIC" // Costa Rica electronic invoice (Hacienda)
)

// PlanS represents one row of public.tbl_inv_plan (the catalog).
type PlanS struct {
	PlanCode         string    `json:"planCode"`
	InvoiceType      string    `json:"invoiceType"` // SIMPLE | ELECTRONIC
	NameEn           string    `json:"nameEn"`
	NameEs           string    `json:"nameEs"`
	DescriptionEn    *string   `json:"descriptionEn,omitempty"`
	DescriptionEs    *string   `json:"descriptionEs,omitempty"`
	DocumentsLimit   *int      `json:"documentsLimit"` // nil = no limit
	LimitPeriod      string    `json:"limitPeriod"`    // MONTH | TOTAL
	IsTrial          bool      `json:"isTrial"`
	TrialDays        *int      `json:"trialDays,omitempty"`
	BillingType      string    `json:"billingType"`         // PREPAID | POSTPAID
	Price            float64   `json:"price"`               // monthly (PREPAID)
	UnitPrice        *float64  `json:"unitPrice,omitempty"` // per document (POSTPAID)
	Currency         string    `json:"currency"`
	RequiresContract bool      `json:"requiresContract"`
	IncludesAPI      bool      `json:"includesApi"`
	VoiceDailyLimit  *int      `json:"voiceDailyLimit"` // invsys #36: invoice by voice, sentences per day (nil = no limit, 0 = not included)
	AutoActivate     bool      `json:"autoActivate"`
	SortOrder        int       `json:"sortOrder"`
	Active           bool      `json:"active"`
	CreatedAt        time.Time `json:"createdAt"`
	UpdatedAt        time.Time `json:"updatedAt"`
}

const planColumns = `
	plan_code, invoice_type, name_en, name_es, description_en, description_es,
	documents_limit, limit_period, is_trial, trial_days, billing_type,
	price::float8, unit_price::float8, currency, requires_contract, includes_api,
	auto_activate, sort_order, active, created_at, updated_at,
	voice_daily_limit
`

type scanner interface {
	Scan(dest ...any) error
}

func scanPlan(row scanner, p *PlanS) error {
	return row.Scan(
		&p.PlanCode, &p.InvoiceType, &p.NameEn, &p.NameEs, &p.DescriptionEn, &p.DescriptionEs,
		&p.DocumentsLimit, &p.LimitPeriod, &p.IsTrial, &p.TrialDays, &p.BillingType,
		&p.Price, &p.UnitPrice, &p.Currency, &p.RequiresContract, &p.IncludesAPI,
		&p.AutoActivate, &p.SortOrder, &p.Active, &p.CreatedAt, &p.UpdatedAt,
		&p.VoiceDailyLimit,
	)
}

// SelectPlans returns the ACTIVE plans of one invoice type (SIMPLE | ELECTRONIC),
// in display order. An empty invoiceType returns every active plan.
func SelectPlans(invoiceType string) ([]PlanS, error) {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, fmt.Errorf("database connection error: %w", err)
	}
	invoiceType = strings.ToUpper(strings.TrimSpace(invoiceType))

	rows, err := db.Query(`
		SELECT `+planColumns+`
		FROM public.tbl_inv_plan
		WHERE active
		  AND ($1 = '' OR invoice_type = $1)
		ORDER BY invoice_type, sort_order, plan_code
	`, invoiceType)
	if err != nil {
		return nil, fmt.Errorf("failed to select plans: %w", err)
	}
	defer rows.Close()

	plans := []PlanS{}
	for rows.Next() {
		var p PlanS
		if err := scanPlan(rows, &p); err != nil {
			return nil, fmt.Errorf("failed to read plan: %w", err)
		}
		plans = append(plans, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read plans: %w", err)
	}
	return plans, nil
}

// Select loads one plan by plan_code (active or not). Returns sql.ErrNoRows
// (wrapped) when it does not exist.
func (p *PlanS) Select() error {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return fmt.Errorf("database connection error: %w", err)
	}
	code := strings.ToUpper(strings.TrimSpace(p.PlanCode))
	if code == "" {
		return fmt.Errorf("planCode is required")
	}
	if err := scanPlan(db.QueryRow(`
		SELECT `+planColumns+`
		FROM public.tbl_inv_plan
		WHERE plan_code = $1
	`, code), p); err != nil {
		return fmt.Errorf("failed to select plan: %w", err)
	}
	return nil
}
