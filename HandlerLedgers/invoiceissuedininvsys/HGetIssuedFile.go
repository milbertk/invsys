package invoiceissuedininvsys

import (
	"log"
	"net/http"
	"strconv"
	"strings"

	"github.com/gorilla/mux"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoiceissued"
)

// HGetIssuedFile returns the XML (as saved), the PDF (made now) or the answer
// of Hacienda (#23; 404 until it exists) of a document, always as a download.
//
//	GET /companies/{companyId}/invoicing/issued-documents/{issuedId}/files/xml
//	GET /companies/{companyId}/invoicing/issued-documents/{issuedId}/files/pdf
//	GET /companies/{companyId}/invoicing/issued-documents/{issuedId}/files/hacienda
func HGetIssuedFile(w http.ResponseWriter, r *http.Request) {
	user, ok := requesterFromRequest(w, r)
	if !ok || !requireAnyOption(w, r, user, "GetIssuedDocumentFile", blinvoiceissued.ViewOptions...) {
		return
	}
	kind := strings.ToUpper(strings.TrimSpace(mux.Vars(r)["kind"]))
	issuedID, err := pathID(r, "issuedId")
	var file *blinvoiceissued.FileView
	if err == nil {
		file, err = blinvoiceissued.BGetIssuedFile(user.CompanyID, issuedID, kind)
	}
	if err != nil {
		status := writeError(w, err, "An internal error occurred while loading the file")
		if status == http.StatusInternalServerError {
			log.Printf("[HGetIssuedFile] Failed: status=%d companyId=%s issuedId=%d kind=%s error=%v", status, user.CompanyID, issuedID, kind, err)
		}
		handlertracking.Record(r, "GetIssuedDocumentFileFailed", handlertracking.Details{"status": status, "issuedId": issuedID, "kind": kind})
		return
	}
	handlertracking.Record(r, "GetIssuedDocumentFile", handlertracking.Details{
		"issuedId": issuedID, "kind": kind, "sizeBytes": len(file.Content),
	})
	w.Header().Set("Content-Type", file.ContentType)
	w.Header().Set("Content-Length", strconv.Itoa(len(file.Content)))
	w.Header().Set("Content-Disposition", attachmentHeader(file.FileName))
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(file.Content)
}
