package invoiceproductininvsys

import (
	"log"
	"net/http"
	"strconv"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoiceproduct"
)

// HSearchCabys searches Hacienda's CABYS catalog (text or 13-digit code).
//
//	GET /companies/{companyId}/invoicing/cabys?q=<text or code>&top=<1..50>
func HSearchCabys(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := requesterFromRequest(w, r); !ok {
		return
	}
	query := r.URL.Query()
	top, _ := strconv.Atoi(query.Get("top"))

	result, err := blinvoiceproduct.SearchCabys(query.Get("q"), top)
	if err != nil {
		status := writeError(w, err, "An internal error occurred while searching CABYS")
		log.Printf("[HSearchCabys] Failed: status=%d error=%v", status, err)
		handlertracking.Record(r, "SearchCabysFailed", handlertracking.Details{
			"query":  query.Get("q"),
			"status": status,
		})
		return
	}
	handlertracking.Record(r, "SearchCabys", handlertracking.Details{
		"query":  result.Query,
		"count":  result.Count,
		"cached": result.Cached,
	})
	writeResponse(w, http.StatusOK, "CABYS search done.", result)
}
