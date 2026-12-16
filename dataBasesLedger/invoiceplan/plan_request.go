package invoiceplan

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
)

// Request types (tbl_inv_plan_request.request_type).
const (
	RequestTypePlan = "PLAN" // "Choose this plan"
	RequestTypeAPI  = "API"  // "Request API access"
)

// PlanRequestS represents one row of public.tbl_inv_plan_request: the form the
// customer sends to sales.
type PlanRequestS struct {
	RequestID         int64     `json:"requestId"`
	RequestCode       string    `json:"requestCode"`
	CompanyID         string    `json:"companyId"`
	RequestType       string    `json:"requestType"` // PLAN | API
	PlanCode          *string   `json:"planCode,omitempty"`
	CompanyPlanID     *int64    `json:"companyPlanId,omitempty"`
	ContactName       string    `json:"contactName"`
	ContactEmail      string    `json:"contactEmail"`
	ContactPhone      *string   `json:"contactPhone,omitempty"`
	PreferredContact  string    `json:"preferredContact"` // email | phone | whatsapp
	Message           *string   `json:"message,omitempty"`
	Language          string    `json:"language"` // en | es
	UserUID           *string   `json:"-"`
	UserEmail         *string   `json:"-"`
	SalesEmailSent    bool      `json:"salesEmailSent"`
	CustomerEmailSent bool      `json:"customerEmailSent"`
	CreatedAt         time.Time `json:"createdAt"`
}

// Insert saves the request. Run it inside a transaction (with the company plan).
func (p *PlanRequestS) Insert(exec dbmanager.Executor) error {
	err := exec.QueryRow(`
		INSERT INTO public.tbl_inv_plan_request
			(request_code, company_id, request_type, plan_code, company_plan_id,
			 contact_name, contact_email, contact_phone, preferred_contact, message,
			 language, user_uid, user_email)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
		RETURNING request_id, created_at
	`, p.RequestCode, p.CompanyID, p.RequestType, p.PlanCode, p.CompanyPlanID,
		p.ContactName, p.ContactEmail, p.ContactPhone, p.PreferredContact, p.Message,
		p.Language, p.UserUID, p.UserEmail,
	).Scan(&p.RequestID, &p.CreatedAt)
	if err != nil {
		return fmt.Errorf("failed to save plan request: %w", err)
	}
	return nil
}

// MarkEmailsSent stores which of the two emails went out.
func MarkEmailsSent(requestID int64, salesSent, customerSent bool) error {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return fmt.Errorf("database connection error: %w", err)
	}
	if _, err := db.Exec(`
		UPDATE public.tbl_inv_plan_request
		SET sales_email_sent    = sales_email_sent OR $2,
		    customer_email_sent = customer_email_sent OR $3
		WHERE request_id = $1
	`, requestID, salesSent, customerSent); err != nil {
		return fmt.Errorf("failed to mark plan request emails: %w", err)
	}
	return nil
}

// SelectRequestByCompanyPlan returns the request (form) of a company plan,
// nil, nil when there is none.
func SelectRequestByCompanyPlan(companyPlanID int64) (*PlanRequestS, error) {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, fmt.Errorf("database connection error: %w", err)
	}
	var p PlanRequestS
	err = db.QueryRow(`
		SELECT request_id, request_code, company_id, request_type, plan_code, company_plan_id,
		       contact_name, contact_email, contact_phone, preferred_contact, message, language,
		       sales_email_sent, customer_email_sent, created_at
		FROM public.tbl_inv_plan_request
		WHERE company_plan_id = $1
		ORDER BY created_at DESC
		LIMIT 1
	`, companyPlanID).Scan(&p.RequestID, &p.RequestCode, &p.CompanyID, &p.RequestType, &p.PlanCode, &p.CompanyPlanID,
		&p.ContactName, &p.ContactEmail, &p.ContactPhone, &p.PreferredContact, &p.Message, &p.Language,
		&p.SalesEmailSent, &p.CustomerEmailSent, &p.CreatedAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to select plan request: %w", err)
	}
	return &p, nil
}
