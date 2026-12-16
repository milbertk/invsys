package blinvoicereport

import (
	"time"

	"github.com/milbertk/invsys/dataBasesLedger/invoicereport"
)

// Received invoices (invsys #53, 2026-12-14): every invoice or note received
// from a supplier (Receiver messages) with the answer of the company, by the
// date of the supplier document, in the local currency. The amount of a
// document accepted (05) or partially accepted (06) is the accepted one; the
// others show the amounts of the document. A credit note of the supplier
// subtracts (sign -1). Tickets and documents without XML are left out (the
// company does not answer them).

// ReceivedRow is one received document.
type ReceivedRow struct {
	ReceivedID    int64      `json:"receivedId"`
	IssueDate     *time.Time `json:"issueDate"`
	Key           string     `json:"key"`
	Consecutive   string     `json:"consecutive"`
	DocumentType  string     `json:"documentType"`
	Supplier      string     `json:"supplier"`
	SupplierID    string     `json:"supplierId"`
	DocCurrency   string     `json:"documentCurrency"`
	DocumentTotal string     `json:"documentTotal"` // the total of the supplier document
	Status        string     `json:"status"`        // PENDING | ACCEPTED | PARTIAL | REJECTED
	Net           string     `json:"net"`           // accepted (05 / 06) or of the document, without VAT
	Tax           string     `json:"tax"`
	Total         string     `json:"total"`
	CreditTax     string     `json:"creditTax"`
	AnswerStatus  string     `json:"answerStatus"` // "" not answered | SAVED | NOT_SENT | SENT | PROCESSING | ACCEPTED | REJECTED | ERROR
	Sign          int        `json:"sign"`         // +1, -1 for a credit note of the supplier
}

// ReceivedStatusTotal sums the documents of one answer status (signed).
type ReceivedStatusTotal struct {
	Status string `json:"status"`
	Count  int    `json:"count"`
	Net    string `json:"net"`
	Tax    string `json:"tax"`
	Total  string `json:"total"`
}

// ReceivedReport is the report of the received invoices.
type ReceivedReport struct {
	Header
	Currency string                `json:"currency"`
	Filter   string                `json:"filter"` // ALL | PENDING | ACCEPTED_ANY | ACCEPTED | PARTIAL | REJECTED
	Rows     []ReceivedRow         `json:"rows"`
	Count    int                   `json:"count"`
	ByStatus []ReceivedStatusTotal `json:"byStatus"`
	Net      string                `json:"net"` // every row (signed)
	Tax      string                `json:"tax"`
	Total    string                `json:"total"`
}

// receivedSums are the signed sums of a list (units of the local currency).
type receivedSums struct {
	count           int
	net, tax, total int64
}

func (s *receivedSums) add(sign int, net, tax, total int64) {
	s.count++
	s.net += int64(sign) * net
	s.tax += int64(sign) * tax
	s.total += int64(sign) * total
}

// receivedAmounts: the amounts a received document counts with, converted
// (ok=false when it can not be converted to the local currency) (pure).
func receivedAmounts(r invoicereport.ReceivedRowS, conv converter) (net, tax, total, documentTotal, credit int64, ok bool, err error) {
	rate, err := units(r.ExchangeRate)
	if err != nil {
		return
	}
	value := func(text string) (int64, bool, error) {
		v, err := units(text)
		if err != nil {
			return 0, false, err
		}
		converted, currency, err := conv.convert(v, r.Currency, rate)
		if err != nil {
			return 0, false, err
		}
		return converted, currency == conv.local, nil
	}
	if documentTotal, ok, err = value(r.Total); err != nil || !ok {
		return
	}
	accepted := (r.MessageType == "05" || r.MessageType == "06") && r.AcceptedAmount != ""
	if accepted {
		if net, _, err = value(r.AcceptedAmount); err != nil {
			return
		}
		if tax, _, err = value(r.AcceptedTax); err != nil {
			return
		}
		if r.AcceptedTotal != "" {
			if total, _, err = value(r.AcceptedTotal); err != nil {
				return
			}
		} else {
			total = net + tax
		}
	} else {
		if tax, _, err = value(r.TotalTax); err != nil {
			return
		}
		total = documentTotal
		net = total - tax
	}
	if r.CreditTax != "" {
		if credit, _, err = value(r.CreditTax); err != nil {
			return
		}
	}
	return net, tax, total, documentTotal, credit, true, nil
}

// receivedSign: a credit note of the supplier lowers the purchases.
func receivedSign(documentType string) int {
	if documentType == "03" {
		return -1
	}
	return 1
}

// answerStatusOf: the status of the answer of the company to Hacienda.
func answerStatusOf(r invoicereport.ReceivedRowS) string {
	switch {
	case r.MessageType == "":
		return ""
	case !r.AnswerSent:
		return "SAVED"
	}
	return r.AnswerStatus
}

var receivedStatusOrder = []string{"ACCEPTED", "PARTIAL", "PENDING", "REJECTED"}

// buildReceived converts and sums the received documents (pure, tested).
func buildReceived(header Header, filter string, rows []invoicereport.ReceivedRowS, conv converter) (*ReceivedReport, receivedSums, error) {
	conv.view = ViewLocal
	report := &ReceivedReport{Header: header, Currency: conv.local, Filter: filter, Rows: []ReceivedRow{}, ByStatus: []ReceivedStatusTotal{}}
	var all receivedSums
	byStatus := map[string]*receivedSums{}
	for _, r := range rows {
		net, tax, total, documentTotal, credit, ok, err := receivedAmounts(r, conv)
		if err != nil {
			return nil, all, err
		}
		if !ok {
			report.note("NOT_CONVERTED")
			continue
		}
		sign := receivedSign(r.DocumentType)
		report.Rows = append(report.Rows, ReceivedRow{
			ReceivedID: r.ReceivedID, IssueDate: r.IssueDate, Key: r.DocumentKey, Consecutive: r.Consecutive,
			DocumentType: r.DocumentType, Supplier: r.IssuerName, SupplierID: r.IssuerID, DocCurrency: r.Currency,
			DocumentTotal: money(documentTotal), Status: r.Status, Net: money(net), Tax: money(tax), Total: money(total),
			CreditTax: money(credit), AnswerStatus: answerStatusOf(r), Sign: sign,
		})
		all.add(sign, net, tax, total)
		s := byStatus[r.Status]
		if s == nil {
			s = &receivedSums{}
			byStatus[r.Status] = s
		}
		s.add(sign, net, tax, total)
	}
	for _, status := range receivedStatusOrder {
		if s := byStatus[status]; s != nil {
			report.ByStatus = append(report.ByStatus, ReceivedStatusTotal{Status: status, Count: s.count, Net: money(s.net), Tax: money(s.tax), Total: money(s.total)})
		}
	}
	report.Count = len(report.Rows)
	report.Net, report.Tax, report.Total = money(all.net), money(all.tax), money(all.total)
	return report, all, nil
}
