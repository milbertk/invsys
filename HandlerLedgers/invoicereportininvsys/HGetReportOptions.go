package invoicereportininvsys

import (
	"net/http"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicereport"
)

// HGetReportOptions returns the reports and what their filters offer: the
// users that issue documents, the branches and the cash registers (invsys #34).
//
//	GET /companies/{companyId}/invoicing/reports/options
func HGetReportOptions(w http.ResponseWriter, r *http.Request) {
	user, ok := requesterFromRequest(w, r)
	if !ok || !requireReports(w, r, user, "GetReportOptions") {
		return
	}
	view, err := blinvoicereport.BGetReportOptions(user.CompanyID, user.Role)
	if err != nil {
		failed(w, r, err, "GetReportOptions", "An internal error occurred while reading the options of the reports", nil)
		return
	}
	handlertracking.Record(r, "GetReportOptions", handlertracking.Details{
		"users": len(view.Users), "branches": len(view.Branches), "registers": len(view.Registers),
		"localCurrency": view.LocalCurrency, "fullAccess": view.FullAccess,
	})
	writeResponse(w, http.StatusOK, "Report options retrieved.", view)
}
