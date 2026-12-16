package invoiceproductininvsys

import (
	"log"
	"net/http"
	"strconv"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoiceproduct"
	"github.com/milbertk/invsys/dataBasesLedger/invoiceproduct"
)

// HGetProducts returns the products of the company and its billing mode.
//
//	GET /companies/{companyId}/invoicing/products?term=&status=ACTIVE|INACTIVE|ALL&limit=
func HGetProducts(w http.ResponseWriter, r *http.Request) {
	companyID, _, ok := requesterFromRequest(w, r)
	if !ok {
		return
	}
	query := r.URL.Query()
	limit, _ := strconv.Atoi(query.Get("limit"))
	filter := invoiceproduct.ProductFilter{
		Term:   query.Get("term"),
		Status: query.Get("status"),
		Limit:  limit,
	}

	view, err := blinvoiceproduct.BGetProducts(companyID, filter)
	if err != nil {
		status := writeError(w, err, "An internal error occurred while loading the products")
		log.Printf("[HGetProducts] Failed: status=%d error=%v", status, err)
		return
	}
	handlertracking.Record(r, "GetInvoicingProducts", handlertracking.Details{
		"billingMode": view.BillingMode,
		"count":       view.Count,
		"term":        filter.Term != "",
		"status":      filter.Status,
	})
	writeResponse(w, http.StatusOK, "Products loaded.", view)
}
