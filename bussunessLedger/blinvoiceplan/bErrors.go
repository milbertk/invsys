package blinvoiceplan

import "errors"

// Invoicing plans (invsys #8, 2026-11-24).
//
// Flow:
//  1. GET plan: the plans of the company's invoice type (SIMPLE = no Hacienda,
//     ELECTRONIC = Hacienda), the current plan and the pending request.
//  2. The customer chooses a plan and fills a form (contact data) ->
//     tbl_inv_company_plan PENDING + tbl_inv_plan_request; an email goes to
//     sales (SALES_EMAIL_TO) and a confirmation to the customer.
//  3. Sales confirms the customer and activates it with sql/05_activate_plan.sql.
//     A plan with auto_activate = TRUE is ACTIVE at once (all start FALSE).
//  4. "Request API access": same form, no plan (request_type API).
//
// Plan limits (documents) are stored; they are enforced when invoices move to
// the backend (they are still mock data in the frontend).

var (
	// ErrSetupFirst: the company has no invoicing setup yet (no company copy).
	ErrSetupFirst = errors.New("invalid plan request: complete the Company configuration first")
	// ErrPlanNotFound: the plan does not exist or is hidden.
	ErrPlanNotFound = errors.New("plan not found")
	// ErrPlanWrongType: the plan is for the other invoice type (SIMPLE / ELECTRONIC).
	ErrPlanWrongType = errors.New("invalid plan request: this plan is not for the billing mode of the company (change the billing mode in Company configuration)")
	// ErrPlanPending: the company already has a request waiting for activation.
	ErrPlanPending = errors.New("invalid plan request: the company already has a plan request pending activation")
	// ErrPlanAlreadyActive: the company already uses that plan.
	ErrPlanAlreadyActive = errors.New("invalid plan request: the company already has this plan")
	// ErrTrialUsed: the free trial is given once per company.
	ErrTrialUsed = errors.New("invalid plan request: the free trial was already used by this company")
)
