package invoicecompanyininvsys

import (
	"log"
	"net/http"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicecompany"
)

type saveActivitiesBody struct {
	Activities []blinvoicecompany.ActivityInput `json:"activities"`
}

// HSaveActivities replaces the economic activities of a Costa Rica company
// (invsys #3). The list is the full set of active activities; exactly one is
// the default. Activities left out become inactive (history).
//
//	PUT /companies/{companyId}/invoicing/setup/hacienda/activities
//	body: { "activities": [ { "code": "561001", "description": "Restaurant", "isDefault": true },
//	                        { "code": "562100", "description": "Catering",   "isDefault": false } ] }
func HSaveActivities(w http.ResponseWriter, r *http.Request) {
	if !methodAllowed(w, r, http.MethodPut) {
		return
	}
	companyID := companyFromRequest(w, r)
	if companyID == "" {
		return
	}
	var body saveActivitiesBody
	if err := decodeBody(r, &body); err != nil {
		writeResponse(w, http.StatusBadRequest, err.Error(), nil)
		return
	}

	setup, err := blinvoicecompany.BSaveActivities(companyID, body.Activities)
	if err != nil {
		status := writeError(w, err, "An internal error occurred while saving the economic activities")
		log.Printf("[HSaveActivities] Failed: status=%d error=%v", status, err)
		// invsys #47: status and count only (the message can name a brand).
		handlertracking.Record(r, "SaveEconomicActivitiesFailed", handlertracking.Details{"status": status, "activities": len(body.Activities)})
		return
	}
	codes := []string{}
	defaultCode := ""
	for _, a := range setup.Activities {
		codes = append(codes, a.ActivityCode)
		if a.IsDefault {
			defaultCode = a.ActivityCode
		}
	}
	handlertracking.Record(r, "SaveEconomicActivities", handlertracking.Details{
		"activities":  codes,
		"defaultCode": defaultCode,
		"ready":       setup.Ready,
	})
	writeResponse(w, http.StatusOK, "Economic activities saved.", setup)
}
