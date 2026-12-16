package invoiceplanininvsys

import (
	"log"
	"net/http"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoiceplan"
)

// HRequestPlan saves the chosen plan as PENDING (control table) with the
// contact form and emails sales + the customer.
//
//	POST /companies/{companyId}/invoicing/plan/request
//	body: { planCode, contactName, contactEmail, contactPhone?, preferredContact?, message?, language? }
func HRequestPlan(w http.ResponseWriter, r *http.Request) {
	companyID, user, ok := requesterFromRequest(w, r)
	if !ok {
		return
	}
	var body blinvoiceplan.ContactInput
	if err := decodeBody(r, &body); err != nil {
		writeResponse(w, http.StatusBadRequest, err.Error(), nil)
		return
	}
	body.Language = languageOf(r, body.Language)

	result, err := blinvoiceplan.BRequestPlan(companyID, user, body)
	if err != nil {
		status := writeError(w, err, "An internal error occurred while saving the plan request")
		log.Printf("[HRequestPlan] Failed: status=%d error=%v", status, err)
		handlertracking.Record(r, "RequestInvoicingPlanFailed", handlertracking.Details{
			"planCode": body.PlanCode,
			"status":   status,
		})
		return
	}
	handlertracking.Record(r, "RequestInvoicingPlan", handlertracking.Details{
		"requestCode":     result.RequestCode,
		"planCode":        result.PlanCode,
		"planStatus":      result.Status,
		"companyPlanId":   result.CompanyPlanID,
		"emailsScheduled": result.EmailsScheduled,
	})
	message := "Plan request sent. It is pending activation."
	if result.Status == "ACTIVE" {
		message = "Plan activated."
	}
	writeResponse(w, http.StatusCreated, message, result)
}
