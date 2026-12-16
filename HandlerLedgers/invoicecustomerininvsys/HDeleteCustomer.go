package invoicecustomerininvsys

import (
	"log"
	"net/http"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicecustomer"
)

// HDeleteCustomer deletes a customer of the company. Issued invoices keep
// their own copy of the receiver, so they are not affected.
//
//	DELETE /companies/{companyId}/invoicing/customers/{customerId}
func HDeleteCustomer(w http.ResponseWriter, r *http.Request) {
	companyID, _, ok := requesterFromRequest(w, r)
	if !ok {
		return
	}
	customerID, ok := customerIDFromPath(w, r)
	if !ok {
		return
	}

	deleted, err := blinvoicecustomer.BDeleteCustomer(companyID, customerID)
	if err != nil {
		status := writeError(w, err, "An internal error occurred while deleting the customer")
		log.Printf("[HDeleteCustomer] Failed: status=%d customerId=%d error=%v", status, customerID, err)
		handlertracking.Record(r, "DeleteInvoicingCustomerFailed", handlertracking.Details{
			"customerId": customerID,
			"status":     status,
		})
		return
	}
	handlertracking.Record(r, "DeleteInvoicingCustomer", handlertracking.Details{
		"customerId":         deleted.CustomerID,
		"identificationType": textOf(deleted.IdentificationType),
		"name":               deleted.Name,
	})
	writeResponse(w, http.StatusOK, "Customer deleted.", map[string]interface{}{
		"customerId": deleted.CustomerID,
		"name":       deleted.Name,
	})
}
