package invoicecustomerininvsys

import (
	"log"
	"net/http"
	"strconv"
	"strings"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicecustomer"
	"github.com/milbertk/invsys/dataBasesLedger/invoicecustomer"
)

// HGetCustomers returns the customers of the company and its billing mode.
//
//	GET /companies/{companyId}/invoicing/customers?term=&status=ACTIVE|INACTIVE|ALL&supplier=true&limit=
func HGetCustomers(w http.ResponseWriter, r *http.Request) {
	companyID, _, ok := requesterFromRequest(w, r)
	if !ok {
		return
	}
	query := r.URL.Query()
	limit, _ := strconv.Atoi(query.Get("limit"))
	onlySupplier, _ := strconv.ParseBool(strings.TrimSpace(query.Get("supplier")))
	filter := invoicecustomer.CustomerFilter{
		Term:         query.Get("term"),
		Status:       query.Get("status"),
		OnlySupplier: onlySupplier,
		Limit:        limit,
	}

	view, err := blinvoicecustomer.BGetCustomers(companyID, filter)
	if err != nil {
		status := writeError(w, err, "An internal error occurred while loading the customers")
		log.Printf("[HGetCustomers] Failed: status=%d error=%v", status, err)
		handlertracking.Record(r, "GetInvoicingCustomersFailed", handlertracking.Details{
			"status": status,
		})
		return
	}
	handlertracking.Record(r, "GetInvoicingCustomers", handlertracking.Details{
		"billingMode":  view.BillingMode,
		"count":        view.Count,
		"term":         filter.Term != "",
		"status":       filter.Status,
		"onlySupplier": filter.OnlySupplier,
	})
	writeResponse(w, http.StatusOK, "Customers loaded.", view)
}
