package invoicereceivedininvsys

import (
	"log"
	"net/http"
	"strconv"
	"strings"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicereceived"
)

// HGetReceivedDocuments returns one page of the received documents with
// their files (without content) (filters + pages: invsys #17).
//
//	GET /companies/{companyId}/invoicing/received-documents
//	    ?status=PENDING|ACCEPTED|PARTIAL|REJECTED   answer of the company
//	    &hacienda=NONE|ACCEPTED|REJECTED            answer of Hacienda
//	    &q=text                                     issuer name / ID / e-mail, sender, subject
//	    &issuer=3101123456                          exact issuer (autocomplete)
//	    &number=0000000123                          consecutive or key
//	    &dateFrom=2026-11-01&dateTo=2026-11-30      document date (Costa Rica), both included
//	    &page=1&pageSize=50                         25 | 50 | 100 (default 50)
//
// result: { items: [...], total, page, pageSize, pages }
func HGetReceivedDocuments(w http.ResponseWriter, r *http.Request) {
	user, ok := requesterFromRequest(w, r)
	if !ok || !requireOption(w, r, user, "GetReceivedDocuments") {
		return
	}
	query := r.URL.Query()
	number := func(name string) int {
		n, _ := strconv.Atoi(strings.TrimSpace(query.Get(name)))
		return n
	}
	result, err := blinvoicereceived.BListReceivedDocuments(user.CompanyID, blinvoicereceived.ListQuery{
		Status:   query.Get("status"),
		Hacienda: query.Get("hacienda"),
		Search:   query.Get("q"),
		IssuerID: query.Get("issuer"),
		Number:   query.Get("number"),
		DateFrom: query.Get("dateFrom"),
		DateTo:   query.Get("dateTo"),
		Page:     number("page"),
		PageSize: number("pageSize"),
	})
	if err != nil {
		status := writeError(w, err, "An internal error occurred while loading the received documents")
		if status == http.StatusInternalServerError {
			log.Printf("[HGetReceivedDocuments] Failed: status=%d companyId=%s error=%v", status, user.CompanyID, err)
		}
		handlertracking.Record(r, "GetReceivedDocumentsFailed", handlertracking.Details{"status": status})
		return
	}
	handlertracking.Record(r, "GetReceivedDocuments", handlertracking.Details{
		"filters":  handlertracking.SearchFilters(r),
		"count":    len(result.Items),
		"total":    result.Total,
		"page":     result.Page,
		"pageSize": result.PageSize,
	})
	writeResponse(w, http.StatusOK, "Received documents loaded.", result)
}
