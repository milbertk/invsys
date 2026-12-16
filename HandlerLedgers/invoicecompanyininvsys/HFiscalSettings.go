package invoicecompanyininvsys

import (
	"log"
	"net/http"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicecompany"
)

// Fiscal credits settings (invsys #40, 2026-12-07).
//
//	GET /companies/{companyId}/invoicing/fiscal-settings   (any member: the answer form reads it)
//	PUT /companies/{companyId}/invoicing/fiscal-settings   { "proportionalityPercent": 83.5, "proportionalityYear": 2026 }   (OWNER / MANAGER)

// HGetFiscalSettings returns the VAT proportionality of the company.
func HGetFiscalSettings(w http.ResponseWriter, r *http.Request) {
	companyID := companyFromRequest(w, r)
	if companyID == "" {
		return
	}
	view, err := blinvoicecompany.BGetFiscalSettings(companyID)
	if err != nil {
		status := writeError(w, err, "An internal error occurred while reading the fiscal settings")
		if status == http.StatusInternalServerError {
			log.Printf("[HGetFiscalSettings] Failed: status=%d error=%v", status, err)
		}
		handlertracking.Record(r, "GetFiscalSettingsFailed", handlertracking.Details{"status": status})
		return
	}
	handlertracking.Record(r, "GetFiscalSettings", handlertracking.Details{"hasProportionality": view.ProportionalityPercent != nil})
	writeResponse(w, http.StatusOK, "Fiscal settings loaded.", view)
}

// HSaveFiscalSettings saves the VAT proportionality of the company.
func HSaveFiscalSettings(w http.ResponseWriter, r *http.Request) {
	companyID := companyFromRequest(w, r)
	if companyID == "" {
		return
	}
	var input blinvoicecompany.FiscalSettingsInput
	if err := decodeBody(r, &input); err != nil {
		writeResponse(w, http.StatusBadRequest, err.Error(), nil)
		handlertracking.Record(r, "SaveFiscalSettingsFailed", handlertracking.Details{"status": http.StatusBadRequest})
		return
	}
	view, err := blinvoicecompany.BSaveFiscalSettings(companyID, input)
	if err != nil {
		status := writeError(w, err, "An internal error occurred while saving the fiscal settings")
		if status == http.StatusInternalServerError {
			log.Printf("[HSaveFiscalSettings] Failed: status=%d error=%v", status, err)
		}
		handlertracking.Record(r, "SaveFiscalSettingsFailed", handlertracking.Details{"status": status})
		return
	}
	handlertracking.Record(r, "SaveFiscalSettings", handlertracking.Details{
		"hasProportionality": view.ProportionalityPercent != nil, "proportionalityYear": view.ProportionalityYear,
	})
	writeResponse(w, http.StatusOK, "Fiscal settings saved.", view)
}
