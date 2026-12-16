package invoicereportininvsys

import (
	"net/http"
	"strings"

	"github.com/gorilla/mux"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicereport"
)

// HGetReport builds one report (invsys #34): documents, movements, summary,
// products, VAT, cash shifts or top customers. See the list of reports and
// filters in invoiceReportHandlerCommon.go.
//
//	GET /companies/{companyId}/invoicing/reports/{report}?dateFrom=YYYY-MM-DD&dateTo=YYYY-MM-DD&...
//	invsys #53: RECEIVED (?received=) and BALANCE (?received=&sales=&purchases=).
func HGetReport(w http.ResponseWriter, r *http.Request) {
	user, ok := requesterFromRequest(w, r)
	if !ok || !requireReports(w, r, user, "GetReport") {
		return
	}
	report := strings.ToUpper(strings.TrimSpace(mux.Vars(r)["report"]))
	query := r.URL.Query()
	result, rows, err := blinvoicereport.BGetReport(user.CompanyID, report, blinvoicereport.ReportInput{
		DateFrom: query.Get("dateFrom"), DateTo: query.Get("dateTo"), UserID: query.Get("userId"),
		BranchCode: query.Get("branch"), RegisterID: query.Get("registerId"), DocumentType: query.Get("documentType"),
		Hacienda: query.Get("hacienda"), Currency: query.Get("currency"), Origin: query.Get("origin"), Brand: query.Get("brand"), View: query.Get("view"),
		GroupBy: query.Get("groupBy"), Top: query.Get("top"), RankBy: query.Get("rankBy"), Status: query.Get("status"),
		Received: query.Get("received"), Sales: query.Get("sales"), Purchases: query.Get("purchases"), // #53
	})
	if err != nil {
		failed(w, r, err, "GetReport", "An internal error occurred while building the report",
			handlertracking.Details{"report": report, "filters": handlertracking.SearchFilters(r)})
		return
	}
	handlertracking.Record(r, "GetReport", handlertracking.Details{
		"report": report, "filters": handlertracking.SearchFilters(r), "rows": rows,
	})
	writeResponse(w, http.StatusOK, "Report retrieved.", result)
}
