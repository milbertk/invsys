package invoicecompanyininvsys

import (
	"log"
	"net/http"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicecompany"
)

type saveCountryBody struct {
	Country string `json:"country"`
}

// HSaveCountry turns on invoicing (company copy from usersAK) and saves the
// invoicing country: CR = Hacienda, US = no tax authority.
//
//	PUT /companies/{companyId}/invoicing/setup/country
//	body: { "country": "CR" | "US" }
func HSaveCountry(w http.ResponseWriter, r *http.Request) {
	if !methodAllowed(w, r, http.MethodPut) {
		return
	}
	companyID := companyFromRequest(w, r)
	if companyID == "" {
		return
	}
	var body saveCountryBody
	if err := decodeBody(r, &body); err != nil {
		writeResponse(w, http.StatusBadRequest, err.Error(), nil)
		return
	}

	setup, err := blinvoicecompany.BSaveCountry(companyID, body.Country)
	if err != nil {
		status := writeError(w, err, "An internal error occurred while saving the invoicing country")
		log.Printf("[HSaveCountry] Failed: status=%d error=%v", status, err)
		return
	}
	handlertracking.Record(r, "SaveInvoicingCountry", handlertracking.Details{
		"country": setup.InvoicingCountry,
		"ready":   setup.Ready,
	})
	writeResponse(w, http.StatusOK, "Invoicing country saved.", setup)
}
