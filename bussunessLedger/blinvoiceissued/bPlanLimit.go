package blinvoiceissued

import (
	"time"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
	"github.com/milbertk/invsys/dataBasesLedger/invoiceissued"
	"github.com/milbertk/invsys/dataBasesLedger/invoiceplan"
)

// Plan limit (invsys #21): a company issues documents only with an ACTIVE
// plan that did not end, and only up to the documents of its plan:
//
//	MONTH  documents made this calendar month (Costa Rica time)
//	TOTAL  documents made since the plan started (e.g. the trial)
//	NULL   no limit (postpaid)
//
// Every document counts (invoices, tickets, notes, cancellations). The check
// runs inside the transaction that already locked the internal number of the
// company, so two saves at the same time cannot pass the limit.

// planPeriodStart returns from when the documents count (pure, tested).
func planPeriodStart(period string, startsAt *time.Time, now time.Time) time.Time {
	local := now.In(costaRica)
	monthStart := time.Date(local.Year(), local.Month(), 1, 0, 0, 0, 0, costaRica)
	if period == "TOTAL" && startsAt != nil {
		s := startsAt.In(costaRica)
		return time.Date(s.Year(), s.Month(), s.Day(), 0, 0, 0, 0, costaRica)
	}
	return monthStart
}

// planEnded: the end date already passed (Costa Rica date) (pure, tested).
func planEnded(endsAt *time.Time, now time.Time) bool {
	if endsAt == nil {
		return false
	}
	return endsAt.Format("2006-01-02") < now.In(costaRica).Format("2006-01-02")
}

// checkPlan returns ErrNoActivePlan / ErrPlanLimit when the company cannot
// issue one more document.
func checkPlan(exec dbmanager.Executor, companyID string, now time.Time) error {
	left, err := documentsLeft(exec, companyID, now)
	if err != nil {
		return err
	}
	if left != nil && *left <= 0 {
		return ErrPlanLimit
	}
	return nil
}

// documentsLeft: the documents the plan still allows in this period (nil =
// no limit); ErrNoActivePlan without an active plan (#30: also for the
// import of invoices).
func documentsLeft(exec dbmanager.Executor, companyID string, now time.Time) (*int64, error) {
	active, err := invoiceplan.SelectCompanyPlanByStatus(companyID, invoiceplan.StatusActive)
	if err != nil {
		return nil, err
	}
	if active == nil || planEnded(active.EndsAt, now) {
		return nil, ErrNoActivePlan
	}
	plan := &invoiceplan.PlanS{PlanCode: active.PlanCode}
	if err := plan.Select(); err != nil {
		return nil, err
	}
	if plan.DocumentsLimit == nil {
		return nil, nil
	}
	used, err := invoiceissued.CountIssuedSince(exec, companyID, planPeriodStart(plan.LimitPeriod, active.StartsAt, now))
	if err != nil {
		return nil, err
	}
	left := int64(*plan.DocumentsLimit) - int64(used)
	if left < 0 {
		left = 0
	}
	return &left, nil
}
