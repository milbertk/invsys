package invoicereceivedininvsys

import (
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicereceived"
)

// HGetReceivedFile returns one file of a received document. It is always
// sent as a download (never shown by the browser on this address): the
// screen shows the XML as text and opens the PDF itself.
//
//	GET /companies/{companyId}/invoicing/received-documents/{receivedId}/files/{fileId}
func HGetReceivedFile(w http.ResponseWriter, r *http.Request) {
	user, ok := requesterFromRequest(w, r)
	if !ok || !requireOption(w, r, user, "GetReceivedDocumentFile") {
		return
	}
	receivedID, err := pathID(r, "receivedId")
	if err == nil {
		var fileID int64
		fileID, err = pathID(r, "fileId")
		if err == nil {
			file, fileErr := blinvoicereceived.BGetReceivedFile(user.CompanyID, receivedID, fileID)
			if fileErr == nil {
				handlertracking.Record(r, "GetReceivedDocumentFile", handlertracking.Details{
					"receivedId": receivedID, "fileId": fileID, "kind": file.Kind, "sizeBytes": len(file.Content),
				})
				contentType := "application/pdf"
				if file.Kind != "PDF" {
					contentType = "application/xml; charset=utf-8"
				}
				w.Header().Set("Content-Type", contentType)
				w.Header().Set("Content-Length", strconv.Itoa(len(file.Content)))
				w.Header().Set("Content-Disposition", attachmentHeader(file.FileName))
				w.Header().Set("Cache-Control", "private, no-store")
				w.Header().Set("X-Content-Type-Options", "nosniff")
				w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write(file.Content)
				return
			}
			err = fileErr
		}
	}
	status := writeError(w, err, "An internal error occurred while loading the file")
	if status == http.StatusInternalServerError {
		log.Printf("[HGetReceivedFile] Failed: status=%d companyId=%s error=%v", status, user.CompanyID, err)
	}
	handlertracking.Record(r, "GetReceivedDocumentFileFailed", handlertracking.Details{"status": status})
}

// attachmentHeader builds a safe Content-Disposition with the file name.
func attachmentHeader(name string) string {
	ascii := strings.Map(func(r rune) rune {
		if r < 32 || r > 126 || r == '"' || r == '\\' || r == ';' {
			return '_'
		}
		return r
	}, name)
	if ascii == "" {
		ascii = "file"
	}
	return fmt.Sprintf(`attachment; filename="%s"; filename*=UTF-8''%s`, ascii, url.PathEscape(name))
}
