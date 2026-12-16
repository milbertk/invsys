package invoicebrandininvsys

import (
	"log"
	"net/http"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicebrand"
)

// HSaveBrandSettings turns Multi-brand on or off (OWNER / MANAGER; the
// brands are kept).
//
//	PUT /companies/{companyId}/invoicing/brands/settings   { "multiBrand": true }
func HSaveBrandSettings(w http.ResponseWriter, r *http.Request) {
	companyID := companyFromRequest(w, r)
	if companyID == "" {
		return
	}
	var input blinvoicebrand.SettingsInput
	if err := decodeBody(r, &input); err != nil {
		writeResponse(w, http.StatusBadRequest, err.Error(), nil)
		handlertracking.Record(r, "SaveBrandSettingsFailed", handlertracking.Details{"status": http.StatusBadRequest})
		return
	}
	view, err := blinvoicebrand.BSaveSettings(companyID, input)
	if err != nil {
		status := writeError(w, err, "An internal error occurred while saving the brand settings")
		if status == http.StatusInternalServerError {
			log.Printf("[HSaveBrandSettings] Failed: status=%d error=%v", status, err)
		}
		handlertracking.Record(r, "SaveBrandSettingsFailed", handlertracking.Details{"status": status})
		return
	}
	handlertracking.Record(r, "SaveBrandSettings", handlertracking.Details{"multiBrand": view.MultiBrand})
	writeResponse(w, http.StatusOK, "Brand settings saved.", view)
}

// HSaveBranchBrands sets the default brand of the branches (OWNER / MANAGER).
//
//	PUT /companies/{companyId}/invoicing/brands/branches   { "branches": [ { "branchId": 1, "brandId": 2 } ] }
func HSaveBranchBrands(w http.ResponseWriter, r *http.Request) {
	companyID := companyFromRequest(w, r)
	if companyID == "" {
		return
	}
	var input blinvoicebrand.BranchBrandsInput
	if err := decodeBody(r, &input); err != nil {
		writeResponse(w, http.StatusBadRequest, err.Error(), nil)
		handlertracking.Record(r, "SaveBranchBrandsFailed", handlertracking.Details{"status": http.StatusBadRequest})
		return
	}
	view, err := blinvoicebrand.BSaveBranchBrands(companyID, input)
	if err != nil {
		status := writeError(w, err, "An internal error occurred while saving the brands of the branches")
		if status == http.StatusInternalServerError {
			log.Printf("[HSaveBranchBrands] Failed: status=%d error=%v", status, err)
		}
		handlertracking.Record(r, "SaveBranchBrandsFailed", handlertracking.Details{"status": status, "branches": len(input.Branches)})
		return
	}
	handlertracking.Record(r, "SaveBranchBrands", handlertracking.Details{"branches": len(input.Branches)})
	writeResponse(w, http.StatusOK, "Brands of the branches saved.", view)
}
