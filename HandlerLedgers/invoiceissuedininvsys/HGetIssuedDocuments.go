package invoiceissuedininvsys

import (
	"log"
	"net/http"
	"strconv"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoiceissued"
)

// HGetIssuedDocuments returns one page of the documents the company issued
// (the "Issued documents" window, invsys #22), newest first.
//
//	GET /companies/{companyId}/invoicing/issued-documents
//	    ?kind=INVOICE,CREDIT_NOTE   INVOICE | TICKET | EXPORT | PURCHASE | CREDIT_NOTE | DEBIT_NOTE | ANNULMENT | REPLACEMENT
//	    &category=SALE              SALE | EXPORT | PURCHASE
//	    &customerId=12 &receiver=109990999 &q=text   customer (autocomplete) or text
//	    &number=...                 internal number, consecutive or key
//	    &hacienda=NOT_SENT          NOT_SENT | SENT | PROCESSING | ACCEPTED | REJECTED | ERROR | NA
//	    &origin=POS                 FORM | POS | VOICE | IMPORT | EXTERNAL | the code of one other system (#43)
//	    &brand=3                    a brand id, or COMPANY = without brand (#44)
//	    &dateFrom=2026-12-01&dateTo=2026-12-31&page=1&pageSize=50 (25 | 50)
//	-> { items, total, page, pageSize, pages, systems }   systems: the other systems that sent documents (#43)
func HGetIssuedDocuments(w http.ResponseWriter, r *http.Request) {
	user, ok := requesterFromRequest(w, r)
	if !ok || !requireAnyOption(w, r, user, "GetIssuedDocuments", blinvoiceissued.QueryOption) {
		return
	}
	query := r.URL.Query()
	page, _ := strconv.Atoi(query.Get("page"))
	pageSize, _ := strconv.Atoi(query.Get("pageSize"))
	result, err := blinvoiceissued.BListIssuedDocuments(user.CompanyID, blinvoiceissued.ListQuery{
		Kinds: query.Get("kind"), Category: query.Get("category"), CustomerID: query.Get("customerId"),
		ReceiverID: query.Get("receiver"), Search: query.Get("q"), Number: query.Get("number"),
		Hacienda: query.Get("hacienda"), Origin: query.Get("origin"), Brand: query.Get("brand"), DateFrom: query.Get("dateFrom"), DateTo: query.Get("dateTo"),
		Page: page, PageSize: pageSize,
	})
	if err != nil {
		status := writeError(w, err, "An internal error occurred while loading the documents")
		if status == http.StatusInternalServerError {
			log.Printf("[HGetIssuedDocuments] Failed: status=%d companyId=%s error=%v", status, user.CompanyID, err)
		}
		handlertracking.Record(r, "GetIssuedDocumentsFailed", handlertracking.Details{"status": status, "filters": handlertracking.SearchFilters(r)})
		return
	}
	handlertracking.Record(r, "GetIssuedDocuments", handlertracking.Details{
		"filters": handlertracking.SearchFilters(r), "total": result.Total, "page": result.Page, "count": len(result.Items),
	})
	writeResponse(w, http.StatusOK, "Documents loaded.", result)
}
