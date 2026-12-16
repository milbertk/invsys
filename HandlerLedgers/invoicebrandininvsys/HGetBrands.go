package invoicebrandininvsys

import (
	"log"
	"net/http"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicebrand"
)

// HGetBrands returns the Multi-brand switch, the brands of the company and
// the default brand of each branch (any member: the document form offers
// the brands).
//
//	GET /companies/{companyId}/invoicing/brands
func HGetBrands(w http.ResponseWriter, r *http.Request) {
	companyID := companyFromRequest(w, r)
	if companyID == "" {
		return
	}
	view, err := blinvoicebrand.BGetBrands(companyID)
	if err != nil {
		status := writeError(w, err, "An internal error occurred while reading the brands")
		if status == http.StatusInternalServerError {
			log.Printf("[HGetBrands] Failed: status=%d error=%v", status, err)
		}
		handlertracking.Record(r, "GetBrandsFailed", handlertracking.Details{"status": status})
		return
	}
	handlertracking.Record(r, "GetBrands", handlertracking.Details{"multiBrand": view.MultiBrand, "brands": len(view.Brands)})
	writeResponse(w, http.StatusOK, "Brands loaded.", view)
}
