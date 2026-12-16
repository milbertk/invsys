package invoicecompanyininvsys

import (
	"log"
	"net/http"
	"strconv"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicecompany"
)

// HGetCompanyLogo returns the logo image of the company (invsys #5).
// The frontend reads it with fetch (it needs the login) and shows it as a blob.
//
//	GET /companies/{companyId}/invoicing/setup/logo
//	200 = the image (image/png or image/jpeg), 404 = no logo
func HGetCompanyLogo(w http.ResponseWriter, r *http.Request) {
	if !methodAllowed(w, r, http.MethodGet) {
		return
	}
	companyID := companyFromRequest(w, r)
	if companyID == "" {
		return
	}

	logo, err := blinvoicecompany.BGetCompanyLogo(companyID)
	if err != nil {
		status := writeError(w, err, "An internal error occurred while loading the logo")
		if status != http.StatusNotFound {
			log.Printf("[HGetCompanyLogo] Failed: status=%d error=%v", status, err)
		}
		return
	}
	handlertracking.Record(r, "GetCompanyLogo", handlertracking.Details{
		"contentType": logo.ContentType,
		"sizeBytes":   logo.SizeBytes,
	})

	w.Header().Set("Content-Type", logo.ContentType)
	w.Header().Set("Content-Length", strconv.Itoa(len(logo.Data)))
	w.Header().Set("Cache-Control", "private, no-cache")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Last-Modified", logo.UpdatedAt.UTC().Format(http.TimeFormat))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(logo.Data)
}
