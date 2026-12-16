package invoiceissuedininvsys

import (
	"errors"
	"log"
	"net/http"
	"strings"

	"github.com/milbertk/invsys/HandlerLedgers/handlertracking"
	"github.com/milbertk/invsys/bussunessLedger/blinvoiceissued"
)

// HIssueDocument issues a document: the server checks it, calculates the
// amounts and gives the consecutive number, the key and the v4.4 XML. An
// electronic document is then signed and sent to Hacienda in the background
// (#24): the answer has status "Not sent yet" and the screen shows the live
// status.
//
//	POST /companies/{companyId}/invoicing/issued-documents
//	{ "documentType": "01", "cashRegisterId": 2 | null, "customerId": 12, "saleCondition": "01", "creditDays": null,
//	  "paymentMethod": "01", "currency": "CRC", "exchangeRate": null,
//	  "lines": [{ "productId": 5, "cabysCode": "...", "description": "...", "quantity": 1,
//	              "unitOfMeasure": "Unid", "unitPrice": 1000, "discount": 0, "taxRateCode": "08" }],
//	  "otherCharges": [{ "chargeId": 3, "chargeType": "06", "description": "...", "percentage": 10, "amount": 0 }],
//	  "reference": { "issuedId": 7, "code": "15", "reason": "..." } | { "documentType": "01", "number": "...",
//	                 "issueDate": "2026-12-01", "code": "04", "reason": "..." } | null,
//	  "notes": "" }
//
// invsys #29: a document from another system sends the customer with it
// instead of customerId, and lines without productId (the CABYS code is
// checked with Hacienda's catalog):
//
//	{ ..., "receiver": { "identificationType": "02", "identificationNumber": "3101123456", "name": "...",
//	                     "email": "...", "economicActivityCode": "...", ... (the fields of a customer) },
//	  "saveCustomer": true,                  // also save it in Customers (by ID)
//	  "source": "SERVICE_HUB", "externalId": "ORDER-1234" }   // the same sale is invoiced only once
//
// The answer can have "warnings" (the document was saved anyway). A sale
// already invoiced answers 409 with the first document.
//
// invsys #43: a document from another system needs "cashRegisterId" (the
// register of its cashier, copied from GET .../invoicing/cash-registers) and
// never goes into an Aleph Invoicing cash shift; "channel" is only for the
// Aleph Invoicing screens ("POS", "VOICE"). Without an active plan, or with no
// documents left in it, the answer is 409 with { "code": "NO_ACTIVE_PLAN" }
// or { "code": "PLAN_LIMIT" }.
//
// invsys #44: "brandId" (optional) issues the document with a brand of the
// company (Brands; the company must have Multi-brand on). Without it the
// default brand of the branch of the register is used, or the company itself.
func HIssueDocument(w http.ResponseWriter, r *http.Request) {
	user, ok := requesterFromRequest(w, r)
	if !ok {
		return
	}
	var input blinvoiceissued.IssueInput
	if err := decodeBody(r, &input); err != nil {
		status := writeError(w, err, "An internal error occurred while reading the document")
		handlertracking.Record(r, "IssueDocumentFailed", handlertracking.Details{"status": status})
		return
	}
	option := blinvoiceissued.OptionFor(input.DocumentType)
	if option == "" {
		writeResponse(w, http.StatusBadRequest, "unknown document type", nil)
		handlertracking.Record(r, "IssueDocumentFailed", handlertracking.Details{"status": http.StatusBadRequest, "documentType": input.DocumentType})
		return
	}
	options := []string{option}
	if blinvoiceissued.IsPosSale(input) { // #28: the cashier of the point of sale
		options = append(options, OptionPOS)
	}
	if !requireAnyOption(w, r, user, "IssueDocument", options...) {
		return
	}
	view, err := blinvoiceissued.BIssueDocument(user.CompanyID, user.issuer(), input)
	var duplicate *blinvoiceissued.DuplicateExternalError
	if errors.As(err, &duplicate) { // #29: the first document of that sale
		writeResponse(w, http.StatusConflict, duplicate.Error(), duplicate)
		handlertracking.Record(r, "IssueDocumentFailed", handlertracking.Details{"status": http.StatusConflict,
			"documentType": input.DocumentType, "source": duplicate.SourceSystem, "externalId": duplicate.ExternalID,
			"reason": "already invoiced", "issuedId": duplicate.IssuedID})
		return
	}
	if code := planProblem(err); code != "" { // #43: no plan or no documents left, with a code for other systems
		message := err.Error()
		if blinvoiceissued.FromOtherSystem(input.Source) {
			message = "Aleph Invoicing: " + strings.Replace(message, "in Plans", "in Aleph Invoicing → Plans", 1)
		}
		writeResponse(w, http.StatusConflict, message, map[string]string{"code": code})
		handlertracking.Record(r, "IssueDocumentFailed", handlertracking.Details{"status": http.StatusConflict,
			"documentType": input.DocumentType, "source": input.Source, "reason": code})
		return
	}
	if err != nil {
		status := writeError(w, err, "An internal error occurred while saving the document")
		if status == http.StatusInternalServerError {
			log.Printf("[HIssueDocument] Failed: status=%d companyId=%s type=%s error=%v", status, user.CompanyID, input.DocumentType, err)
		}
		details := handlertracking.Details{"status": status, "documentType": input.DocumentType, "lines": len(input.Lines),
			"cashRegisterId": input.CashRegisterID, "channel": input.Channel, "payments": len(input.Payments),
			"source": input.Source, "externalId": input.ExternalID, "inlineReceiver": input.Receiver != nil, // #29
			"brandId": input.BrandID} // #44
		if status != http.StatusInternalServerError {
			details["reason"] = err.Error()
		}
		handlertracking.Record(r, "IssueDocumentFailed", details)
		return
	}
	handlertracking.Record(r, "IssueDocument", handlertracking.Details{
		"issuedId": view.IssuedID, "internalNumber": view.InternalNumber, "documentType": view.DocumentType,
		"purpose": view.Purpose, "consecutive": view.Consecutive, "key": keyOf(view.DocumentKey),
		"currency": view.Currency, "total": view.Total, "lines": len(view.Lines), "otherCharges": len(view.OtherCharges),
		"referenceIssuedId": view.ReferenceIssuedID, "referenceCode": view.ReferenceCode,
		"cashRegisterId": view.CashRegisterID, "shiftId": view.ShiftID,
		"channel": input.Channel, "payments": len(view.Payments), // #28, #27
		"source": view.SourceSystem, "externalId": view.ExternalID, "inlineReceiver": input.Receiver != nil,
		"saveCustomer": input.SaveCustomer, "customerId": view.CustomerID, "warnings": len(view.Warnings), // #29
		"brandId": view.BrandID, // #44
	})
	message := "Document saved."
	if view.Electronic {
		message = "Document saved; it is being sent to Hacienda."
	}
	if len(view.Warnings) > 0 { // #29
		message += " Check the warnings."
	}
	writeResponse(w, http.StatusCreated, message, view)
}
