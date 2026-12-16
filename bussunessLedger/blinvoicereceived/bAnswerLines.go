package blinvoicereceived

import (
	"math"
	"strings"

	"github.com/milbertk/invsys/dataBasesLedger/invoicereceived"
)

// Items of a received document for the partial acceptance window
// (invsys #20, 2026-12-02):
//
//	GET /companies/{companyId}/invoicing/received-documents/{receivedId}/lines
//
// The items come from the saved document XML; "accepted" are the items of
// the saved answer (to open the window with the last choice).

// DocumentLinesView is the answer of the lines endpoint.
type DocumentLinesView struct {
	ReceivedID        int64                         `json:"receivedId"`
	Currency          string                        `json:"currency"`
	DocumentTotal     *float64                      `json:"documentTotal"`
	DocumentTax       *float64                      `json:"documentTax"`
	Lines             []DocumentLine                `json:"lines"`
	LinesTotal        float64                       `json:"linesTotal"`
	MatchesTotal      bool                          `json:"matchesTotal"` // items = document total (difference up to 1)
	AnswerMessageType *string                       `json:"answerMessageType"`
	Accepted          []invoicereceived.AnswerLineS `json:"accepted"`
}

// documentLines reads the items of the document XML of a received document.
func documentLines(companyID string, receivedID int64) ([]DocumentLine, error) {
	content, err := invoicereceived.SelectDocumentXMLContent(companyID, receivedID)
	if err != nil {
		return nil, err
	}
	if len(content) == 0 {
		return nil, invalid("the document XML is not available, so its items can not be chosen")
	}
	lines, err := ParseDocumentLines(content)
	if err != nil {
		return nil, invalid("%s", err.Error())
	}
	return lines, nil
}

// BGetDocumentLines returns the items of a received document of the company.
func BGetDocumentLines(companyID string, receivedID int64) (*DocumentLinesView, error) {
	doc, err := invoicereceived.SelectDocument(companyID, receivedID)
	if err != nil {
		return nil, err
	}
	if doc == nil {
		return nil, ErrNotFound
	}
	if !canAnswer(doc) {
		return nil, invalid("this document has no items to choose (only invoices and notes with their XML)")
	}
	lines, err := documentLines(companyID, receivedID)
	if err != nil {
		return nil, err
	}
	accepted, err := invoicereceived.SelectAnswerLines(companyID, receivedID)
	if err != nil {
		return nil, err
	}
	currency := ""
	if doc.Currency != nil {
		currency = *doc.Currency
	}
	view := &DocumentLinesView{
		ReceivedID:        receivedID,
		Currency:          strings.ToUpper(strings.TrimSpace(currency)),
		DocumentTotal:     doc.Total,
		DocumentTax:       doc.TotalTax,
		Lines:             lines,
		AnswerMessageType: doc.AnswerMessageType,
		Accepted:          accepted,
	}
	if view.Currency == "" {
		view.Currency = "CRC"
	}
	var units int64
	for _, l := range lines {
		units += toUnits(l.Total)
	}
	view.LinesTotal = float64(units) / amountScale
	view.MatchesTotal = doc.Total == nil || math.Abs(view.LinesTotal-*doc.Total) <= 1
	return view, nil
}

// toAnswerLines turns the accepted items into database rows.
func toAnswerLines(receivedID int64, accepted []AcceptedLine) []invoicereceived.AnswerLineS {
	rows := make([]invoicereceived.AnswerLineS, 0, len(accepted))
	for _, a := range accepted {
		rows = append(rows, invoicereceived.AnswerLineS{
			ReceivedID:       receivedID,
			Kind:             a.Kind,
			Number:           a.Number,
			Code:             optional(a.Code),
			Description:      a.Description,
			Unit:             optional(a.Unit),
			Quantity:         a.Quantity,
			LineAmount:       a.Amount,
			TaxCode:          optional(a.TaxCode),
			TaxRateCode:      optional(a.TaxRateCode),
			TaxRate:          a.TaxRate,
			LineTax:          a.Tax,
			AcceptedPercent:  a.AcceptedPercent,
			AcceptedQuantity: a.AcceptedQuantity,
			AcceptedAmount:   a.AcceptedAmount,
			AcceptedTax:      a.AcceptedTax,
		})
	}
	return rows
}
