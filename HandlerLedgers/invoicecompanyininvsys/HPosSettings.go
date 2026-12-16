package invoicecompanyininvsys

import (
	"log"
	"net/http"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicecompany"
)

// Point of sale settings (invsys #28, 2026-12-05).
//
//	GET /companies/{companyId}/invoicing/pos-settings   (any member: the point of sale reads it)
//	PUT /companies/{companyId}/invoicing/pos-settings   { "ticketOutput": "PRINT_80MM" | "PDF_EMAIL" }   (OWNER / MANAGER)

// HGetPosSettings returns what the point of sale does after a sale.
func HGetPosSettings(w http.ResponseWriter, r *http.Request) {
	companyID := companyFromRequest(w, r)
	if companyID == "" {
		return
	}
	view, err := blinvoicecompany.BGetPosSettings(companyID)
	if err != nil {
		status := writeError(w, err, "An internal error occurred while reading the point of sale settings")
		if status == http.StatusInternalServerError {
			log.Printf("[HGetPosSettings] Failed: status=%d error=%v", status, err)
		}
		handlertracking.Record(r, "GetPosSettingsFailed", handlertracking.Details{"status": status})
		return
	}
	handlertracking.Record(r, "GetPosSettings", handlertracking.Details{"ticketOutput": view.TicketOutput})
	writeResponse(w, http.StatusOK, "Point of sale settings loaded.", view)
}

// HSavePosSettings saves what the point of sale does after a sale.
func HSavePosSettings(w http.ResponseWriter, r *http.Request) {
	companyID := companyFromRequest(w, r)
	if companyID == "" {
		return
	}
	var input blinvoicecompany.PosSettingsInput
	if err := decodeBody(r, &input); err != nil {
		writeResponse(w, http.StatusBadRequest, err.Error(), nil)
		handlertracking.Record(r, "SavePosSettingsFailed", handlertracking.Details{"status": http.StatusBadRequest})
		return
	}
	view, err := blinvoicecompany.BSavePosSettings(companyID, input)
	if err != nil {
		status := writeError(w, err, "An internal error occurred while saving the point of sale settings")
		if status == http.StatusInternalServerError {
			log.Printf("[HSavePosSettings] Failed: status=%d error=%v", status, err)
		}
		handlertracking.Record(r, "SavePosSettingsFailed", handlertracking.Details{"status": status, "ticketOutput": input.TicketOutput})
		return
	}
	handlertracking.Record(r, "SavePosSettings", handlertracking.Details{"ticketOutput": view.TicketOutput})
	writeResponse(w, http.StatusOK, "Point of sale settings saved.", view)
}
