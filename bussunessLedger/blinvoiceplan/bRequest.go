package blinvoiceplan

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
	"github.com/milbertk/invsys/dataBasesLedger/invoiceplan"
)

// Requester is the logged user who sends the form (from the validated token,
// never from the body).
type Requester struct {
	UID         string
	Email       string
	CompanyName string // for the emails
}

// RequestResult is the answer of a plan / API request.
type RequestResult struct {
	RequestCode     string             `json:"requestCode"`
	RequestType     string             `json:"requestType"`      // PLAN | API
	Status          string             `json:"status,omitempty"` // PENDING | ACTIVE (plan requests)
	PlanCode        string             `json:"planCode,omitempty"`
	Plan            *invoiceplan.PlanS `json:"plan,omitempty"`
	ContactEmail    string             `json:"contactEmail"`
	EmailsScheduled bool               `json:"emailsScheduled"` // false = SMTP / SALES_EMAIL_TO not configured
	CompanyPlanID   int64              `json:"companyPlanId,omitempty"`
}

// newRequestCode returns e.g. PLN-20261124-7F3A or API-20261124-09BC.
func newRequestCode(prefix string, now time.Time) string {
	b := make([]byte, 2)
	if _, err := rand.Read(b); err != nil {
		b = []byte{byte(now.UnixNano()), byte(now.UnixNano() >> 8)}
	}
	return fmt.Sprintf("%s-%s-%s", prefix, now.Format("20060102"), strings.ToUpper(hex.EncodeToString(b)))
}

func optional(value string) *string {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	return &value
}

// CheckPlanChoice applies the plan rules (pure, tested): the plan must be
// active, of the company's invoice type, not the current plan, no other
// request pending, and the trial only once.
func CheckPlanChoice(plan *invoiceplan.PlanS, invoiceType string, current *invoiceplan.CompanyPlanS, pending *invoiceplan.CompanyPlanS, trialUsed bool, today time.Time) error {
	if plan == nil || !plan.Active {
		return ErrPlanNotFound
	}
	if plan.InvoiceType != invoiceType {
		return ErrPlanWrongType
	}
	if pending != nil {
		return ErrPlanPending
	}
	if current != nil && current.PlanCode == plan.PlanCode && !planEnded(current.EndsAt, today) {
		return ErrPlanAlreadyActive
	}
	if plan.IsTrial && trialUsed {
		return ErrTrialUsed
	}
	return nil
}

// isPendingConflict: two requests at the same time hit the unique index.
func isPendingConflict(err error) bool {
	return err != nil && strings.Contains(err.Error(), "ux_inv_cplan_one_pending")
}

// BRequestPlan saves the chosen plan as PENDING (or ACTIVE when the plan has
// auto_activate) with the contact form, then emails sales and the customer.
func BRequestPlan(companyID string, user Requester, input ContactInput) (*RequestResult, error) {
	companyID = strings.TrimSpace(companyID)
	form, err := NormalizeContact(input, true)
	if err != nil {
		return nil, err
	}

	company, err := loadCompany(companyID)
	if err != nil {
		return nil, err
	}
	invoiceType := companyInvoiceType(company)

	plan := &invoiceplan.PlanS{PlanCode: form.PlanCode}
	if err := plan.Select(); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrPlanNotFound
		}
		return nil, err
	}
	current, err := invoiceplan.SelectCompanyPlanByStatus(companyID, invoiceplan.StatusActive)
	if err != nil {
		return nil, err
	}
	pending, err := invoiceplan.SelectCompanyPlanByStatus(companyID, invoiceplan.StatusPending)
	if err != nil {
		return nil, err
	}
	trialUsed, err := invoiceplan.TrialUsed(companyID)
	if err != nil {
		return nil, err
	}
	// Dates in UTC, like the server and the database (current_date).
	now := time.Now().UTC()
	if err := CheckPlanChoice(plan, invoiceType, current, pending, trialUsed, now); err != nil {
		return nil, err
	}

	companyPlan := &invoiceplan.CompanyPlanS{
		CompanyID:        companyID,
		PlanCode:         plan.PlanCode,
		Status:           invoiceplan.StatusPending,
		RequestedByUID:   optional(user.UID),
		RequestedByEmail: optional(user.Email),
	}
	if plan.AutoActivate {
		today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
		companyPlan.Status = invoiceplan.StatusActive
		companyPlan.StartsAt = &today
		if plan.IsTrial && plan.TrialDays != nil {
			ends := today.AddDate(0, 0, *plan.TrialDays)
			companyPlan.EndsAt = &ends
		}
		companyPlan.ActivatedAt = &now
		auto := "AUTO"
		companyPlan.ActivatedBy = &auto
	}

	planCode := plan.PlanCode
	request := &invoiceplan.PlanRequestS{
		RequestCode:      newRequestCode("PLN", now),
		CompanyID:        companyID,
		RequestType:      invoiceplan.RequestTypePlan,
		PlanCode:         &planCode,
		ContactName:      form.ContactName,
		ContactEmail:     form.ContactEmail,
		ContactPhone:     optional(form.ContactPhone),
		PreferredContact: form.PreferredContact,
		Message:          optional(form.Message),
		Language:         form.Language,
		UserUID:          optional(user.UID),
		UserEmail:        optional(user.Email),
	}

	err = dbmanager.WithTx(func(tx *sql.Tx) error {
		if companyPlan.Status == invoiceplan.StatusActive {
			if err := invoiceplan.CancelActive(tx, companyID, plan.PlanCode); err != nil {
				return err
			}
		}
		if err := companyPlan.Insert(tx); err != nil {
			return err
		}
		request.CompanyPlanID = &companyPlan.CompanyPlanID
		return request.Insert(tx)
	})
	if isPendingConflict(err) {
		return nil, ErrPlanPending
	}
	if err != nil {
		return nil, err
	}

	if user.CompanyName == "" {
		user.CompanyName = company.CompanyName
	}
	scheduled := sendRequestEmails(*request, plan, companyPlan.Status, user)
	return &RequestResult{
		RequestCode:     request.RequestCode,
		RequestType:     request.RequestType,
		Status:          companyPlan.Status,
		PlanCode:        plan.PlanCode,
		Plan:            plan,
		ContactEmail:    request.ContactEmail,
		EmailsScheduled: scheduled,
		CompanyPlanID:   companyPlan.CompanyPlanID,
	}, nil
}

// BRequestAPI saves an API access request (no plan) and emails sales and the customer.
func BRequestAPI(companyID string, user Requester, input ContactInput) (*RequestResult, error) {
	companyID = strings.TrimSpace(companyID)
	form, err := NormalizeContact(input, false)
	if err != nil {
		return nil, err
	}
	company, err := loadCompany(companyID)
	if err != nil {
		return nil, err
	}

	request := &invoiceplan.PlanRequestS{
		RequestCode:      newRequestCode("API", time.Now().UTC()),
		CompanyID:        companyID,
		RequestType:      invoiceplan.RequestTypeAPI,
		ContactName:      form.ContactName,
		ContactEmail:     form.ContactEmail,
		ContactPhone:     optional(form.ContactPhone),
		PreferredContact: form.PreferredContact,
		Message:          optional(form.Message),
		Language:         form.Language,
		UserUID:          optional(user.UID),
		UserEmail:        optional(user.Email),
	}
	if err := dbmanager.WithTx(func(tx *sql.Tx) error { return request.Insert(tx) }); err != nil {
		return nil, err
	}

	if user.CompanyName == "" {
		user.CompanyName = company.CompanyName
	}
	scheduled := sendRequestEmails(*request, nil, "", user)
	return &RequestResult{
		RequestCode:     request.RequestCode,
		RequestType:     request.RequestType,
		ContactEmail:    request.ContactEmail,
		EmailsScheduled: scheduled,
	}, nil
}

// sendRequestEmails sends both emails in the background. Returns false when
// the email settings are missing (the request is still saved).
func sendRequestEmails(request invoiceplan.PlanRequestS, plan *invoiceplan.PlanS, status string, user Requester) bool {
	config := LoadEmailConfig()
	if problem := config.Problem(); problem != "" {
		log.Printf("[blinvoiceplan] %s saved; emails not sent (%s)", request.RequestCode, problem)
		return false
	}
	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("[blinvoiceplan] email panic: %s %v", request.RequestCode, r)
			}
		}()
		sales := BuildSalesEmail(config, request, plan, status, user)
		customer := BuildCustomerEmail(config, request, plan, status, user)

		salesSent := true
		if err := config.Send(sales); err != nil {
			salesSent = false
			log.Printf("[blinvoiceplan] sales email failed: %s %v", request.RequestCode, err)
		}
		customerSent := true
		if err := config.Send(customer); err != nil {
			customerSent = false
			log.Printf("[blinvoiceplan] customer email failed: %s %v", request.RequestCode, err)
		}
		if err := invoiceplan.MarkEmailsSent(request.RequestID, salesSent, customerSent); err != nil {
			log.Printf("[blinvoiceplan] email flags not saved: %s %v", request.RequestCode, err)
		}
	}()
	return true
}
