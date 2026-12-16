package invoicecompanyininvsys

import (
	"log"
	"net/http"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicecompany"
)

// maxP12Form: one P12 file (a few KB) + the PIN + multipart overhead.
const maxP12Form = blinvoicecompany.MaxP12Bytes + 16*1024

// HSaveP12 adds or replaces the P12 key of a Costa Rica company, or changes
// only its PIN (invsys #5). The key is not needed the first time the company
// is configured; it is added here later, without sending the whole form.
//
//	PUT /companies/{companyId}/invoicing/setup/hacienda/p12
//	multipart/form-data:
//	  p12    = the .p12 file (optional when only the PIN changes)
//	  p12Pin = the PIN of the file (required)
func HSaveP12(w http.ResponseWriter, r *http.Request) {
	if !methodAllowed(w, r, http.MethodPut) {
		return
	}
	companyID := companyFromRequest(w, r)
	if companyID == "" {
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxP12Form)
	if err := r.ParseMultipartForm(maxP12Form); err != nil {
		writeResponse(w, http.StatusBadRequest, "invalid form: send multipart/form-data with 'p12' (file, max 64 KB) and 'p12Pin'", nil)
		return
	}
	defer func() {
		if r.MultipartForm != nil {
			_ = r.MultipartForm.RemoveAll()
		}
	}()

	upload, err := readP12Upload(r)
	if err != nil {
		writeResponse(w, http.StatusBadRequest, err.Error(), nil)
		return
	}

	result, err := blinvoicecompany.BSaveP12(companyID, r.FormValue("p12Pin"), upload)
	if err != nil {
		status := writeError(w, err, "An internal error occurred while saving the P12 key")
		log.Printf("[HSaveP12] Failed: status=%d error=%v", status, err)
		return
	}
	// Tracking: what changed and the expiry date, NEVER the file or the PIN.
	details := handlertracking.Details{
		"p12Replaced": result.P12Replaced,
		"pinChanged":  result.PinChanged,
	}
	if result.Setup != nil {
		details["ready"] = result.Setup.Ready
		details["p12Status"] = p12StatusOf(result.Setup) // invsys #9
		if h := result.Setup.Hacienda; h != nil && h.P12ValidUntil != nil {
			details["validUntil"] = h.P12ValidUntil.Format("2006-01-02")
		}
	}
	handlertracking.Record(r, "SaveP12", details)
	writeResponse(w, http.StatusOK, "P12 key saved.", result)
}
