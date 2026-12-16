package invoicebrandininvsys

import (
	"log"
	"net/http"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicebrand"
)

// HCreateBrand adds a brand to the company (OWNER / MANAGER).
//
//	POST /companies/{companyId}/invoicing/brands   { "name": "Kuantum K", "email": "", "phone": "", "active": true, "activityCode": "" }
//	activityCode (#46): one of the active economic activities of the company ("" = its default).
func HCreateBrand(w http.ResponseWriter, r *http.Request) {
	companyID := companyFromRequest(w, r)
	if companyID == "" {
		return
	}
	var input blinvoicebrand.BrandInput
	if err := decodeBody(r, &input); err != nil {
		writeResponse(w, http.StatusBadRequest, err.Error(), nil)
		handlertracking.Record(r, "CreateBrandFailed", handlertracking.Details{"status": http.StatusBadRequest})
		return
	}
	brand, err := blinvoicebrand.BCreateBrand(companyID, input)
	if err != nil {
		status := writeError(w, err, "An internal error occurred while saving the brand")
		if status == http.StatusInternalServerError {
			log.Printf("[HCreateBrand] Failed: status=%d error=%v", status, err)
		}
		handlertracking.Record(r, "CreateBrandFailed", handlertracking.Details{"status": status})
		return
	}
	handlertracking.Record(r, "CreateBrand", handlertracking.Details{"brandId": brand.BrandID, "active": brand.Active, "ownActivity": brand.ActivityCode != nil}) // #46
	writeResponse(w, http.StatusCreated, "Brand created.", brand)
}

// HUpdateBrand saves a brand (OWNER / MANAGER). A brand is never deleted:
// "active": false turns it off.
//
//	PUT /companies/{companyId}/invoicing/brands/{brandId}
func HUpdateBrand(w http.ResponseWriter, r *http.Request) {
	companyID := companyFromRequest(w, r)
	if companyID == "" {
		return
	}
	brandID, err := idFromPath(r, "brandId")
	if err != nil {
		writeResponse(w, http.StatusBadRequest, err.Error(), nil)
		handlertracking.Record(r, "UpdateBrandFailed", handlertracking.Details{"status": http.StatusBadRequest})
		return
	}
	var input blinvoicebrand.BrandInput
	if err := decodeBody(r, &input); err != nil {
		writeResponse(w, http.StatusBadRequest, err.Error(), nil)
		handlertracking.Record(r, "UpdateBrandFailed", handlertracking.Details{"status": http.StatusBadRequest, "brandId": brandID})
		return
	}
	brand, err := blinvoicebrand.BUpdateBrand(companyID, brandID, input)
	if err != nil {
		status := writeError(w, err, "An internal error occurred while saving the brand")
		if status == http.StatusInternalServerError {
			log.Printf("[HUpdateBrand] Failed: status=%d error=%v", status, err)
		}
		handlertracking.Record(r, "UpdateBrandFailed", handlertracking.Details{"status": status, "brandId": brandID})
		return
	}
	handlertracking.Record(r, "UpdateBrand", handlertracking.Details{"brandId": brand.BrandID, "active": brand.Active, "ownActivity": brand.ActivityCode != nil}) // #46
	writeResponse(w, http.StatusOK, "Brand saved.", brand)
}
