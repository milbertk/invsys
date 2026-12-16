package invoicecompanyininvsys

import (
	"log"
	"net/http"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicecompany"
)

// HSaveUSConfig saves the United States configuration (no tax authority).
//
//	PUT /companies/{companyId}/invoicing/setup/us
//	body: { "taxName"?: "Sales tax", "taxRate"?: 7.25, "invoicePrefix"?: "INV-" }
func HSaveUSConfig(w http.ResponseWriter, r *http.Request) {
	if !methodAllowed(w, r, http.MethodPut) {
		return
	}
	companyID := companyFromRequest(w, r)
	if companyID == "" {
		return
	}
	var input blinvoicecompany.USInput
	if err := decodeBody(r, &input); err != nil {
		writeResponse(w, http.StatusBadRequest, err.Error(), nil)
		return
	}

	setup, err := blinvoicecompany.BSaveUSConfig(companyID, input)
	if err != nil {
		status := writeError(w, err, "An internal error occurred while saving the US configuration")
		log.Printf("[HSaveUSConfig] Failed: status=%d error=%v", status, err)
		return
	}
	details := handlertracking.Details{"ready": setup.Ready}
	if setup.US != nil {
		details["taxName"] = setup.US.TaxName
		details["taxRate"] = setup.US.TaxRate
		details["invoicePrefix"] = setup.US.InvoicePrefix
	}
	handlertracking.Record(r, "SaveUSInvoicingConfig", details)
	writeResponse(w, http.StatusOK, "US configuration saved.", setup)
}
