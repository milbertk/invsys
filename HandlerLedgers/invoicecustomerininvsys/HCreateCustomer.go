package invoicecustomerininvsys

import (
	"log"
	"net/http"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicecustomer"
)

// HCreateCustomer creates a customer with the rules of the company's billing mode.
//
//	POST /companies/{companyId}/invoicing/customers
//	body: { identificationType, identificationNumber, name, commercialName?, email?, copyEmail?,
//	        phoneCountryCode?, phone?, provinceCode?, cantonCode?, districtCode?, neighborhood?,
//	        otherAddress?, foreignAddress? (type 05), economicActivityCode?, defaultSaleCondition?,
//	        defaultCreditDays? (with 02), isSupplier?, status? }
func HCreateCustomer(w http.ResponseWriter, r *http.Request) {
	companyID, user, ok := requesterFromRequest(w, r)
	if !ok {
		return
	}
	var body blinvoicecustomer.CustomerInput
	if err := decodeBody(r, &body); err != nil {
		writeResponse(w, http.StatusBadRequest, err.Error(), nil)
		return
	}

	result, err := blinvoicecustomer.BCreateCustomer(companyID, user, body)
	if err != nil {
		status := writeError(w, err, "An internal error occurred while saving the customer")
		log.Printf("[HCreateCustomer] Failed: status=%d error=%v", status, err)
		handlertracking.Record(r, "CreateInvoicingCustomerFailed", handlertracking.Details{
			"identificationType": body.IdentificationType,
			"status":             status,
		})
		return
	}
	c := result.Customer
	handlertracking.Record(r, "CreateInvoicingCustomer", handlertracking.Details{
		"customerId":         c.CustomerID,
		"identificationType": textOf(c.IdentificationType),
		"billingMode":        result.BillingMode,
		"hasEmail":           c.Email != nil,
		"isSupplier":         c.IsSupplier,
		"status":             c.Status,
	})
	writeResponse(w, http.StatusCreated, "Customer created.", result)
}
