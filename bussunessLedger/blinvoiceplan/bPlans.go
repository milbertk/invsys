package blinvoiceplan

import (
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/milbertk/invsys/dataBasesLedger/invoicecompany"
	"github.com/milbertk/invsys/dataBasesLedger/invoiceplan"
)

// CurrentPlanView is the plan the company uses now (same shape the frontend
// already used with the mock data).
type CurrentPlanView struct {
	PlanCode      string             `json:"planCode"`
	Status        string             `json:"status"` // ACTIVE | "" (no plan)
	Active        bool               `json:"active"` // ACTIVE and not ended
	Expired       bool               `json:"expired"`
	StartsAt      string             `json:"startsAt"` // YYYY-MM-DD
	EndsAt        string             `json:"endsAt"`   // YYYY-MM-DD, "" = no end
	CompanyPlanID int64              `json:"companyPlanId,omitempty"`
	Plan          *invoiceplan.PlanS `json:"plan"`
}

// PendingRequestView is the plan waiting for activation.
type PendingRequestView struct {
	CompanyPlanID int64              `json:"companyPlanId"`
	PlanCode      string             `json:"planCode"`
	RequestCode   string             `json:"requestCode,omitempty"`
	RequestedAt   time.Time          `json:"requestedAt"`
	ContactEmail  string             `json:"contactEmail,omitempty"`
	Plan          *invoiceplan.PlanS `json:"plan"`
}

// PlanStatusView is the answer of GET .../invoicing/plan.
type PlanStatusView struct {
	CompanyID      string              `json:"companyId"`
	HasSetup       bool                `json:"hasSetup"`
	InvoiceType    string              `json:"invoiceType"` // SIMPLE | ELECTRONIC
	Current        CurrentPlanView     `json:"current"`
	PendingRequest *PendingRequestView `json:"pendingRequest"`
	TrialUsed      bool                `json:"trialUsed"`
	Plans          []invoiceplan.PlanS `json:"plans"`
}

// InvoiceTypeFor returns the plan type of a company: a Costa Rica company
// with Hacienda = ELECTRONIC; everything else (CR without electronic
// invoice, US) = SIMPLE (pure, tested).
func InvoiceTypeFor(invoicingCountry string, haciendaEnabled bool) string {
	if strings.EqualFold(strings.TrimSpace(invoicingCountry), "CR") && haciendaEnabled {
		return invoiceplan.InvoiceTypeElectronic
	}
	return invoiceplan.InvoiceTypeSimple
}

// loadCompany returns the invoicing company copy, or ErrSetupFirst.
func loadCompany(companyID string) (*invoicecompany.InvCompanyS, error) {
	company := &invoicecompany.InvCompanyS{CompanyID: strings.TrimSpace(companyID)}
	if err := company.Select(); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrSetupFirst
		}
		return nil, err
	}
	if company.InvoicingCountry == nil || strings.TrimSpace(*company.InvoicingCountry) == "" {
		return nil, ErrSetupFirst
	}
	return company, nil
}

func companyInvoiceType(company *invoicecompany.InvCompanyS) string {
	country := ""
	if company.InvoicingCountry != nil {
		country = *company.InvoicingCountry
	}
	return InvoiceTypeFor(country, company.HaciendaEnabled)
}

func dateText(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.Format("2006-01-02")
}

// planEnded: an active plan whose end date already passed (pure, tested).
func planEnded(endsAt *time.Time, today time.Time) bool {
	if endsAt == nil {
		return false
	}
	return endsAt.Format("2006-01-02") < today.Format("2006-01-02")
}

func findPlan(plans []invoiceplan.PlanS, code string) *invoiceplan.PlanS {
	for i := range plans {
		if plans[i].PlanCode == code {
			return &plans[i]
		}
	}
	return nil
}

// planByCode loads a plan even when it is hidden now (a company can keep
// using a plan that is no longer offered).
func planByCode(plans []invoiceplan.PlanS, code string) *invoiceplan.PlanS {
	if p := findPlan(plans, code); p != nil {
		copyPlan := *p
		return &copyPlan
	}
	p := &invoiceplan.PlanS{PlanCode: code}
	if err := p.Select(); err != nil {
		return nil
	}
	return p
}

// BGetCompanyPlan returns the plans and the plan status of a company.
func BGetCompanyPlan(companyID string) (*PlanStatusView, error) {
	companyID = strings.TrimSpace(companyID)
	view := &PlanStatusView{CompanyID: companyID, Plans: []invoiceplan.PlanS{}}

	company, err := loadCompany(companyID)
	if errors.Is(err, ErrSetupFirst) {
		view.InvoiceType = invoiceplan.InvoiceTypeSimple
		return view, nil // the screen asks to complete the Company configuration
	}
	if err != nil {
		return nil, err
	}
	view.HasSetup = true
	view.InvoiceType = companyInvoiceType(company)

	plans, err := invoiceplan.SelectPlans(view.InvoiceType)
	if err != nil {
		return nil, err
	}
	view.Plans = plans

	active, err := invoiceplan.SelectCompanyPlanByStatus(companyID, invoiceplan.StatusActive)
	if err != nil {
		return nil, err
	}
	if active != nil {
		expired := planEnded(active.EndsAt, time.Now().UTC()) // UTC, like current_date
		view.Current = CurrentPlanView{
			PlanCode:      active.PlanCode,
			Status:        active.Status,
			Active:        !expired,
			Expired:       expired,
			StartsAt:      dateText(active.StartsAt),
			EndsAt:        dateText(active.EndsAt),
			CompanyPlanID: active.CompanyPlanID,
			Plan:          planByCode(plans, active.PlanCode),
		}
	}

	pending, err := invoiceplan.SelectCompanyPlanByStatus(companyID, invoiceplan.StatusPending)
	if err != nil {
		return nil, err
	}
	if pending != nil {
		p := &PendingRequestView{
			CompanyPlanID: pending.CompanyPlanID,
			PlanCode:      pending.PlanCode,
			RequestedAt:   pending.RequestedAt,
			Plan:          planByCode(plans, pending.PlanCode),
		}
		if request, err := invoiceplan.SelectRequestByCompanyPlan(pending.CompanyPlanID); err == nil && request != nil {
			p.RequestCode = request.RequestCode
			p.ContactEmail = request.ContactEmail
		}
		view.PendingRequest = p
	}

	used, err := invoiceplan.TrialUsed(companyID)
	if err != nil {
		return nil, err
	}
	view.TrialUsed = used
	return view, nil
}
