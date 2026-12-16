package invoicecashregisterininvsys

import (
	"net/http"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicecashregister"
)

// HGetShifts lists the shifts, newest first: owners and managers all of
// them, a cashier only his own.
//
//	GET /companies/{companyId}/invoicing/shifts?registerId=&status=OPEN|CLOSED|ALL&dateFrom=YYYY-MM-DD&dateTo=YYYY-MM-DD
func HGetShifts(w http.ResponseWriter, r *http.Request) {
	companyID, user, ok := requesterFromRequest(w, r)
	if !ok || !requireOption(w, r, companyID, user, "GetShifts") {
		return
	}
	query := r.URL.Query()
	view, err := blinvoicecashregister.BGetShifts(companyID, user, blinvoicecashregister.ShiftFilterInput{
		RegisterID: query.Get("registerId"), Status: query.Get("status"),
		DateFrom: query.Get("dateFrom"), DateTo: query.Get("dateTo"),
	})
	if err != nil {
		failed(w, r, err, "GetShifts", "An internal error occurred while reading the shifts",
			handlertracking.Details{"filters": handlertracking.SearchFilters(r)})
		return
	}
	handlertracking.Record(r, "GetShifts", handlertracking.Details{
		"filters": handlertracking.SearchFilters(r), "count": view.Count, "onlyMine": view.OnlyMine,
	})
	writeResponse(w, http.StatusOK, "Shifts retrieved.", view)
}
