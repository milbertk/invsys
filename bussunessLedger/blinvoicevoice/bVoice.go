package blinvoicevoice

import (
	"errors"
	"time"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
	"github.com/milbertk/invsys/dataBasesLedger/invoiceplan"
	"github.com/milbertk/invsys/dataBasesLedger/invoicevoice"
)

// Invoice by voice (invsys #36, 2026-12-07).
//
// The "Invoice by voice" panel of the invoice screen sends each sentence to
// Aleph, the AI assistant of usersAppAK (Claude Haiku, POST /aichat/voice-invoice),
// which answers a list of actions; the browser applies them to the normal
// invoice form. invsys only keeps the daily limit of the plan:
//
//	tbl_inv_plan.voice_daily_limit   nil = no limit, 0 = not included, N = sentences per day
//	tbl_inv_voice_usage              sentences used per company and day (Costa Rica date)
//
// The panel asks here for ONE sentence (BTakeVoiceSentence) before it calls
// the assistant. Short answers ("yes", "the first one", "undo") are handled
// by the browser and do not count. When Aleph could not answer (no
// connection, an error of usersAppAK), the panel gives the sentence back
// (BGiveBackVoiceSentence, invsys #38).

// VoiceOption: the option of the invoice screen also opens the voice panel.
const VoiceOption = "INV_INVOICES_ACCESS"

var (
	// ErrNoActivePlan: the company has no active plan.
	ErrNoActivePlan = errors.New("your company has no active plan; choose one in Plans")
	// ErrVoiceNotIncluded: the plan has a voice limit of 0.
	ErrVoiceNotIncluded = errors.New("your plan does not include invoice by voice; choose another plan in Plans")
	// ErrVoiceLimit: the sentences of today are used.
	ErrVoiceLimit = errors.New("your company used all the sentences by voice of today; they start again tomorrow (or choose a bigger plan in Plans)")
)

// costaRica: the day changes at midnight Costa Rica time (UTC-6, no summer time).
var costaRica = time.FixedZone("CST", -6*3600)

// VoiceUsage is what the panel shows ("12 of 40 sentences today").
type VoiceUsage struct {
	Day       string `json:"day"`       // Costa Rica date, 2006-01-02
	Used      int    `json:"used"`      // sentences used today
	Limit     *int   `json:"limit"`     // nil = no limit
	Remaining *int   `json:"remaining"` // nil = no limit
	Included  bool   `json:"included"`  // false = the plan has 0
	PlanCode  string `json:"planCode"`
}

// dayOf returns the Costa Rica date of the moment (pure, tested).
func dayOf(now time.Time) string {
	return now.In(costaRica).Format("2006-01-02")
}

// usageView builds the answer (pure, tested).
func usageView(day, planCode string, used int, limit *int) *VoiceUsage {
	view := &VoiceUsage{Day: day, Used: used, PlanCode: planCode, Included: limit == nil || *limit > 0}
	if limit != nil {
		l := *limit
		left := l - used
		if left < 0 {
			left = 0
		}
		view.Limit = &l
		view.Remaining = &left
	}
	return view
}

// planEnded: the end date already passed (Costa Rica date), the same rule
// as the documents (blinvoiceissued) (pure, tested).
func planEnded(endsAt *time.Time, now time.Time) bool {
	if endsAt == nil {
		return false
	}
	return endsAt.Format("2006-01-02") < dayOf(now)
}

// activePlan returns the plan in use (ErrNoActivePlan without one).
func activePlan(companyID string, now time.Time) (*invoiceplan.PlanS, error) {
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
	return plan, nil
}

// BGetVoiceUsage returns the sentences of today and the limit of the plan.
func BGetVoiceUsage(companyID string, now time.Time) (*VoiceUsage, error) {
	plan, err := activePlan(companyID, now)
	if err != nil {
		return nil, err
	}
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, err
	}
	day := dayOf(now)
	used, err := invoicevoice.UsedOn(db, companyID, day)
	if err != nil {
		return nil, err
	}
	return usageView(day, plan.PlanCode, used, plan.VoiceDailyLimit), nil
}

// BTakeVoiceSentence counts one sentence for today. It answers
// ErrVoiceNotIncluded (limit 0) or ErrVoiceLimit (limit reached) without
// counting it.
func BTakeVoiceSentence(companyID string, now time.Time) (*VoiceUsage, error) {
	plan, err := activePlan(companyID, now)
	if err != nil {
		return nil, err
	}
	if plan.VoiceDailyLimit != nil && *plan.VoiceDailyLimit <= 0 {
		return nil, ErrVoiceNotIncluded
	}
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, err
	}
	day := dayOf(now)
	used, taken, err := invoicevoice.TakeOne(db, companyID, day, plan.VoiceDailyLimit)
	if err != nil {
		return nil, err
	}
	if !taken {
		return nil, ErrVoiceLimit
	}
	return usageView(day, plan.PlanCode, used, plan.VoiceDailyLimit), nil
}

// BGiveBackVoiceSentence gives back one sentence of today (invsys #38): the
// panel counted it but Aleph could not answer. Never below 0. Like the
// counter itself, it trusts the panel of the app (the words never come to
// invsys).
func BGiveBackVoiceSentence(companyID string, now time.Time) (*VoiceUsage, error) {
	plan, err := activePlan(companyID, now)
	if err != nil {
		return nil, err
	}
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, err
	}
	day := dayOf(now)
	used, err := invoicevoice.GiveBackOne(db, companyID, day)
	if err != nil {
		return nil, err
	}
	return usageView(day, plan.PlanCode, used, plan.VoiceDailyLimit), nil
}
