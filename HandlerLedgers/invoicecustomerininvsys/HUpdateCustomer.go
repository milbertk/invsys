package invoicecustomerininvsys

import (
	"log"
	"net/http"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicecustomer"
)

// HUpdateCustomer saves a customer of the company (same body as HCreateCustomer).
//
//	PUT /companies/{companyId}/invoicing/customers/{customerId}
func HUpdateCustomer(w http.ResponseWriter, r *http.Request) {
	companyID, user, ok := requesterFromRequest(w, r)
	if !ok {
		return
	}
	customerID, ok := customerIDFromPath(w, r)
	if !ok {
		return
	}
	var body blinvoicecustomer.CustomerInput
	if err := decodeBody(r, &body); err != nil {
		writeResponse(w, http.StatusBadRequest, err.Error(), nil)
		return
	}

	result, err := blinvoicecustomer.BUpdateCustomer(companyID, customerID, user, body)
	if err != nil {
		status := writeError(w, err, "An internal error occurred while saving the customer")
		log.Printf("[HUpdateCustomer] Failed: status=%d customerId=%d error=%v", status, customerID, err)
		handlertracking.Record(r, "UpdateInvoicingCustomerFailed", handlertracking.Details{
			"customerId": customerID,
			"status":     status,
		})
		return
	}
	c := result.Customer
	handlertracking.Record(r, "UpdateInvoicingCustomer", handlertracking.Details{
		"customerId":         c.CustomerID,
		"identificationType": textOf(c.IdentificationType),
		"billingMode":        result.BillingMode,
		"hasEmail":           c.Email != nil,
		"isSupplier":         c.IsSupplier,
		"status":             c.Status,
	})
	writeResponse(w, http.StatusOK, "Customer updated.", result)
}
