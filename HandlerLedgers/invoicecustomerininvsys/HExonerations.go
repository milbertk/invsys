package invoicecustomerininvsys

import (
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"

	"github.com/gorilla/mux"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicecustomer"
)

// Exoneration documents of a customer (invsys #41, 2026-12-07).
//
//	GET  /companies/{companyId}/invoicing/customers/{customerId}/exonerations                    list (any member: the invoice offers them)
//	POST /companies/{companyId}/invoicing/customers/{customerId}/exonerations                    create (OWNER / MANAGER)
//	PUT  /companies/{companyId}/invoicing/customers/{customerId}/exonerations/{exonerationId}    update (OWNER / MANAGER)
//
// No delete: an exoneration used by invoices is set INACTIVE (the invoices
// keep their own copy).

// exonerationStatus adds the errors of the exonerations to errorStatus.
func exonerationError(w http.ResponseWriter, err error, internalMessage string) int {
	switch {
	case errors.Is(err, blinvoicecustomer.ErrExonerationNotFound):
		writeResponse(w, http.StatusNotFound, err.Error(), nil)
		return http.StatusNotFound
	case errors.Is(err, blinvoicecustomer.ErrDuplicateExoneration):
		writeResponse(w, http.StatusConflict, strings.TrimPrefix(err.Error(), "invalid exoneration: "), nil)
		return http.StatusConflict
	}
	return writeError(w, err, internalMessage)
}

// HGetExonerations lists the exoneration documents of a customer.
func HGetExonerations(w http.ResponseWriter, r *http.Request) {
	companyID, _, ok := requesterFromRequest(w, r)
	if !ok {
		return
	}
	customerID, ok := customerIDFromPath(w, r)
	if !ok {
		return
	}
	view, err := blinvoicecustomer.BListExonerations(companyID, customerID)
	if err != nil {
		status := exonerationError(w, err, "An internal error occurred while loading the exonerations")
		if status == http.StatusInternalServerError {
			log.Printf("[HGetExonerations] Failed: status=%d customerId=%d error=%v", status, customerID, err)
		}
		handlertracking.Record(r, "GetCustomerExonerationsFailed", handlertracking.Details{"customerId": customerID, "status": status})
		return
	}
	usable := 0
	for _, e := range view.Exonerations {
		if e.Usable {
			usable++
		}
	}
	handlertracking.Record(r, "GetCustomerExonerations", handlertracking.Details{"customerId": customerID, "count": len(view.Exonerations), "usable": usable})
	writeResponse(w, http.StatusOK, "Exonerations of the customer.", view)
}

// HSaveExoneration creates or updates an exoneration document of a customer.
func HSaveExoneration(w http.ResponseWriter, r *http.Request) {
	companyID, user, ok := requesterFromRequest(w, r)
	if !ok {
		return
	}
	customerID, ok := customerIDFromPath(w, r)
	if !ok {
		return
	}
	var exonerationID int64
	action := "CreateCustomerExoneration"
	if raw := strings.TrimSpace(mux.Vars(r)["exonerationId"]); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id <= 0 {
			writeResponse(w, http.StatusBadRequest, "invalid exonerationId", nil)
			handlertracking.Record(r, "UpdateCustomerExonerationFailed", handlertracking.Details{"customerId": customerID, "status": http.StatusBadRequest})
			return
		}
		exonerationID, action = id, "UpdateCustomerExoneration"
	}
	var body blinvoicecustomer.ExonerationInput
	if err := decodeBody(r, &body); err != nil {
		writeResponse(w, http.StatusBadRequest, err.Error(), nil)
		handlertracking.Record(r, action+"Failed", handlertracking.Details{"customerId": customerID, "status": http.StatusBadRequest})
		return
	}
	view, err := blinvoicecustomer.BSaveExoneration(companyID, customerID, exonerationID, user, body)
	if err != nil {
		status := exonerationError(w, err, "An internal error occurred while saving the exoneration")
		if status == http.StatusInternalServerError {
			log.Printf("[HSaveExoneration] Failed: status=%d customerId=%d error=%v", status, customerID, err)
		}
		handlertracking.Record(r, action+"Failed", handlertracking.Details{"customerId": customerID, "exonerationId": exonerationID, "status": status})
		return
	}
	handlertracking.Record(r, action, handlertracking.Details{
		"customerId": customerID, "exonerationId": view.ExonerationID, "documentType": view.DocumentType,
		"institution": view.Institution, "exoneratedRate": view.ExoneratedRate, "status": view.Status, "usable": view.Usable,
	})
	message := "Exoneration saved."
	if exonerationID == 0 {
		writeResponse(w, http.StatusCreated, message, view)
		return
	}
	writeResponse(w, http.StatusOK, message, view)
}
