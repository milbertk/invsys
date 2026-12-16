package blinvoicereport

import (
	"time"

	"github.com/milbertk/invsys/dataBasesLedger/invoicereport"
)

// Balance: sales vs purchases (invsys #53, 2026-12-14), in the local
// currency, each part with its own status filter:
//
//	Sales             invoices, tickets and exports of the company, minus its
//	                  credit notes, plus its debit notes (Hacienda status).
//	Received          the invoices of the suppliers (Receiver messages), by the
//	                  answer of the company; accepted ones with the accepted
//	                  amount; supplier credit notes subtract.
//	Purchase invoices the purchase invoices (08) of the company, minus their
//	                  credit notes (Hacienda status).
//	Balance           sales - received - purchase invoices.
//
// Every part sums exactly the documents of its filter.

// BalanceRow is one document of a part of the balance.
type BalanceRow struct {
	ID           int64     `json:"id"` // issuedId, or receivedId (received)
	Date         time.Time `json:"date"`
	DocumentType string    `json:"documentType"`
	Purpose      string    `json:"purpose"`
	Number       string    `json:"number"`
	Party        string    `json:"party"` // customer or supplier
	DocCurrency  string    `json:"documentCurrency"`
	Sign         int       `json:"sign"` // +1 adds to the part, -1 subtracts
	Net          string    `json:"net"`
	Tax          string    `json:"tax"`
	Total        string    `json:"total"`
	Status       string    `json:"status"` // Hacienda status, or the answer of the company (received)
}

// BalancePart is one part of the balance.
type BalancePart struct {
	Filter string       `json:"filter"`
	Count  int          `json:"count"`
	Net    string       `json:"net"` // signed sum
	Tax    string       `json:"tax"`
	Total  string       `json:"total"`
	Rows   []BalanceRow `json:"rows"`
}

// BalanceAmounts are three amounts.
type BalanceAmounts struct {
	Net   string `json:"net"`
	Tax   string `json:"tax"`
	Total string `json:"total"`
}

// BalanceReport is the balance report.
type BalanceReport struct {
	Header
	Currency  string         `json:"currency"`
	Sales     BalancePart    `json:"sales"`
	Received  BalancePart    `json:"received"`
	Purchases BalancePart    `json:"purchases"`
	Spending  BalanceAmounts `json:"spending"` // received + purchase invoices
	Balance   BalanceAmounts `json:"balance"`  // sales - spending
	Count     int            `json:"count"`    // documents of the three parts
}

// issuedPart sums issued documents; sign = +1 keeps the sign of the document
// (sales), -1 turns it (purchases: a purchase invoice adds to the spending).
func issuedPart(report *BalanceReport, filter string, rows []invoicereport.DocumentRowS, conv converter, turn int) (BalancePart, receivedSums, error) {
	part := BalancePart{Filter: filter, Rows: []BalanceRow{}}
	var sums receivedSums
	for _, d := range rows {
		a, err := docAmounts(d, conv)
		if err != nil {
			return part, sums, err
		}
		if a.currency != conv.local {
			report.note("NOT_CONVERTED")
			continue
		}
		sign := d.Sign * turn
		party := ""
		if d.ReceiverName != nil {
			party = *d.ReceiverName
		}
		part.Rows = append(part.Rows, BalanceRow{
			ID: d.IssuedID, Date: d.IssuedAt, DocumentType: d.DocumentType, Purpose: d.Purpose, Number: d.Consecutive,
			Party: party, DocCurrency: d.Currency, Sign: sign, Net: money(a.net), Tax: money(a.tax), Total: money(a.total),
			Status: d.HaciendaStatus,
		})
		sums.add(sign, a.net, a.tax, a.total)
	}
	part.Count = sums.count
	part.Net, part.Tax, part.Total = money(sums.net), money(sums.tax), money(sums.total)
	return part, sums, nil
}

// buildBalance builds the three parts and the balance (pure, tested).
func buildBalance(header Header, o options, sales, purchases []invoicereport.DocumentRowS, received []invoicereport.ReceivedRowS, conv converter) (*BalanceReport, error) {
	conv.view = ViewLocal
	report := &BalanceReport{Header: header, Currency: conv.local}
	var salesSums, purchaseSums receivedSums
	var err error
	if report.Sales, salesSums, err = issuedPart(report, o.Sales, sales, conv, 1); err != nil {
		return nil, err
	}
	if report.Purchases, purchaseSums, err = issuedPart(report, o.Purchases, purchases, conv, -1); err != nil {
		return nil, err
	}
	rec, recSums, err := buildReceived(Header{}, o.Received, received, conv)
	if err != nil {
		return nil, err
	}
	for _, note := range rec.Notes {
		report.note(note)
	}
	report.Received = BalancePart{Filter: o.Received, Count: recSums.count, Net: rec.Net, Tax: rec.Tax, Total: rec.Total, Rows: []BalanceRow{}}
	for _, r := range rec.Rows {
		date := time.Time{}
		if r.IssueDate != nil {
			date = *r.IssueDate
		}
		report.Received.Rows = append(report.Received.Rows, BalanceRow{
			ID: r.ReceivedID, Date: date, DocumentType: r.DocumentType, Number: r.Consecutive, Party: r.Supplier,
			DocCurrency: r.DocCurrency, Sign: r.Sign, Net: r.Net, Tax: r.Tax, Total: r.Total, Status: r.Status,
		})
	}
	spending := receivedSums{net: recSums.net + purchaseSums.net, tax: recSums.tax + purchaseSums.tax, total: recSums.total + purchaseSums.total}
	report.Spending = BalanceAmounts{Net: money(spending.net), Tax: money(spending.tax), Total: money(spending.total)}
	report.Balance = BalanceAmounts{
		Net: money(salesSums.net - spending.net), Tax: money(salesSums.tax - spending.tax), Total: money(salesSums.total - spending.total),
	}
	report.Count = report.Sales.Count + report.Received.Count + report.Purchases.Count
	return report, nil
}
