package invoicecashregisterininvsys

import (
	"net/http"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicecashregister"
)

// HGetCashMovements lists the pickups and cash added (invsys #33) with the
// totals of the active ones: owners and managers all of them, a cashier
// only those of his shifts.
//
//	GET /companies/{companyId}/invoicing/cash-movements?registerId=&shiftId=&movementType=PICKUP|ADD|ALL&status=ACTIVE|CANCELLED|ALL&dateFrom=YYYY-MM-DD&dateTo=YYYY-MM-DD
func HGetCashMovements(w http.ResponseWriter, r *http.Request) {
	companyID, user, ok := requesterFromRequest(w, r)
	if !ok || !requireOption(w, r, companyID, user, "GetCashMovements") {
		return
	}
	query := r.URL.Query()
	view, err := blinvoicecashregister.BGetMovements(companyID, user, blinvoicecashregister.MovementFilterInput{
		RegisterID: query.Get("registerId"), ShiftID: query.Get("shiftId"), MovementType: query.Get("movementType"),
		Status: query.Get("status"), DateFrom: query.Get("dateFrom"), DateTo: query.Get("dateTo"),
	})
	if err != nil {
		failed(w, r, err, "GetCashMovements", "An internal error occurred while reading the cash movements",
			handlertracking.Details{"filters": handlertracking.SearchFilters(r)})
		return
	}
	handlertracking.Record(r, "GetCashMovements", handlertracking.Details{
		"filters": handlertracking.SearchFilters(r), "count": view.Count, "onlyMine": view.OnlyMine,
	})
	writeResponse(w, http.StatusOK, "Cash movements retrieved.", view)
}
