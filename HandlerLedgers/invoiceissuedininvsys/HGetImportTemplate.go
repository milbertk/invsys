package invoiceissuedininvsys

import (
	"log"
	"net/http"
	"strconv"
	"strings"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoiceimport"
)

// HGetImportTemplate downloads the template of the import of invoices
// (invsys #30): an Excel file (sheet 1 to fill, sheet 2 = help of every
// column) or a CSV with the header.
//
//	GET /companies/{companyId}/invoicing/issued-documents/import/template?format=xlsx|csv&lang=en|es
//	GET /companies/{companyId}/invoicing/issued-documents/import/template?format=json   the columns and their help (JSON)
//
// Option INV_IMPORT_DOCUMENTS_ACCESS (OWNER / MANAGER always).
func HGetImportTemplate(w http.ResponseWriter, r *http.Request) {
	user, ok := requesterFromRequest(w, r)
	if !ok || !requireAnyOption(w, r, user, "GetImportTemplate", blinvoiceimport.ImportOption) {
		return
	}
	format := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("format")))
	lang := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("lang")))
	if format == "JSON" { // the help of the columns for the screen (the same text as sheet 2)
		handlertracking.Record(r, "GetImportTemplate", handlertracking.Details{"format": format, "columns": len(blinvoiceimport.Columns)})
		writeResponse(w, http.StatusOK, "Columns of the import.", map[string]any{
			"columns": blinvoiceimport.Columns, "maxRows": blinvoiceimport.MaxRows, "maxFileBytes": blinvoiceimport.MaxFileBytes,
		})
		return
	}
	file, err := blinvoiceimport.BImportTemplate(format, lang)
	if err != nil {
		status := writeError(w, err, "An internal error occurred while making the template")
		if status == http.StatusInternalServerError {
			log.Printf("[HGetImportTemplate] Failed: status=%d companyId=%s format=%s error=%v", status, user.CompanyID, format, err)
		}
		handlertracking.Record(r, "GetImportTemplateFailed", handlertracking.Details{"status": status, "format": format, "lang": lang})
		return
	}
	handlertracking.Record(r, "GetImportTemplate", handlertracking.Details{
		"format": format, "lang": lang, "fileName": file.FileName, "sizeBytes": len(file.Content),
	})
	w.Header().Set("Content-Type", file.ContentType)
	w.Header().Set("Content-Length", strconv.Itoa(len(file.Content)))
	w.Header().Set("Content-Disposition", attachmentHeader(file.FileName))
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(file.Content)
}
