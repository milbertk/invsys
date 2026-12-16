package invoiceissuedininvsys

import (
	"log"
	"net/http"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoiceissued"
)

// HGetIssuedReferences returns up to 20 documents a new document can point
// to (notes, cancellations, replacements), newest first; up to 50 with the
// advanced search (number, customer, range of dates).
//
//	GET /companies/{companyId}/invoicing/issued-documents/references?types=01,04&q=text
//	    &number=&customer=&dateFrom=YYYY-MM-DD&dateTo=YYYY-MM-DD
func HGetIssuedReferences(w http.ResponseWriter, r *http.Request) {
	user, ok := requesterFromRequest(w, r)
	if !ok || !requireAnyOption(w, r, user, "GetIssuedReferences", blinvoiceissued.IssueOptions...) {
		return
	}
	query := r.URL.Query()
	list, err := blinvoiceissued.BReferenceCandidates(user.CompanyID, blinvoiceissued.ReferenceQuery{
		Types:    query.Get("types"),
		Search:   query.Get("q"),
		Number:   query.Get("number"),
		Customer: query.Get("customer"),
		DateFrom: query.Get("dateFrom"),
		DateTo:   query.Get("dateTo"),
	})
	if err != nil {
		status := writeError(w, err, "An internal error occurred while loading the documents")
		if status == http.StatusInternalServerError {
			log.Printf("[HGetIssuedReferences] Failed: status=%d companyId=%s error=%v", status, user.CompanyID, err)
		}
		handlertracking.Record(r, "GetIssuedReferencesFailed", handlertracking.Details{"status": status})
		return
	}
	handlertracking.Record(r, "GetIssuedReferences", handlertracking.Details{
		"filters": handlertracking.SearchFilters(r), "count": len(list),
	})
	writeResponse(w, http.StatusOK, "Documents loaded.", list)
}
