package blinvoicereport

import (
	"sort"
	"time"

	"github.com/milbertk/invsys/dataBasesLedger/invoicereport"
)

// Fiscal credits (invsys #40, 2026-12-07): the purchases side of the VAT.
// Every received invoice or note the company accepted (05) or partially
// accepted (06) in its answer to Hacienda (invsys #39), by the date of the
// supplier document, in the local currency:
//
//	ACCEPTED                       summed (Hacienda accepted the answer)
//	NOT_SENT / SENT / PROCESSING   summed apart as "pending"
//	saved and not sent, REJECTED,
//	ERROR                          listed, never summed
//
// The VAT summary uses the accepted credit to show the VAT to pay of the
// period (sales VAT - purchases credit). It is a help for the D-104: the
// accountant decides.

// Statuses of a fiscal credit row.
const (
	CreditCounted = "COUNTED" // accepted by Hacienda
	CreditPending = "PENDING" // sent or waiting to be sent
	CreditNot     = "NOT_COUNTED"
)

// FiscalCreditRow is one answered purchase (amounts in the local currency).
type FiscalCreditRow struct {
	ReceivedID     int64      `json:"receivedId"`
	IssueDate      *time.Time `json:"issueDate"`
	Key            string     `json:"key"`
	Consecutive    string     `json:"consecutive"`
	DocumentType   string     `json:"documentType"`
	Supplier       string     `json:"supplier"`
	SupplierID     string     `json:"supplierId"`
	DocCurrency    string     `json:"documentCurrency"`
	MessageType    string     `json:"messageType"`
	Condition      string     `json:"condition"`
	CreditPercent  string     `json:"creditPercent"`
	AcceptedAmount string     `json:"acceptedAmount"`
	AcceptedTax    string     `json:"acceptedTax"`
	CreditTax      string     `json:"creditTax"`
	Expense        string     `json:"expense"`
	AnswerStatus   string     `json:"answerStatus"` // SAVED (not sent) | NOT_SENT | SENT | PROCESSING | ACCEPTED | REJECTED | ERROR
	Counted        string     `json:"counted"`      // COUNTED | PENDING | NOT_COUNTED
}

// FiscalConditionRow sums the accepted answers of one condition.
type FiscalConditionRow struct {
	Condition      string `json:"condition"`
	Documents      int    `json:"documents"`
	AcceptedAmount string `json:"acceptedAmount"`
	AcceptedTax    string `json:"acceptedTax"`
	CreditTax      string `json:"creditTax"`
	Expense        string `json:"expense"`
}

// FiscalCreditsReport is the fiscal credits report.
type FiscalCreditsReport struct {
	Header
	Currency      string               `json:"currency"`
	Rows          []FiscalCreditRow    `json:"rows"`
	Count         int                  `json:"count"`
	ByCondition   []FiscalConditionRow `json:"byCondition"`
	Credit        string               `json:"credit"`        // accepted by Hacienda
	PendingCredit string               `json:"pendingCredit"` // sent / waiting
	Expense       string               `json:"expense"`       // accepted
	NotCounted    int                  `json:"notCounted"`
}

// fiscalTotals are the sums of a fiscal credits list (units of the local currency).
type fiscalTotals struct {
	credit, pending, expense int64
}

// countedOf: how a row counts by the status of its answer.
func countedOf(r invoicereport.FiscalCreditRowS) string {
	if !r.AnswerSent {
		return CreditNot
	}
	switch r.AnswerStatus {
	case "ACCEPTED":
		return CreditCounted
	case "NOT_SENT", "SENT", "PROCESSING":
		return CreditPending
	}
	return CreditNot
}

// buildFiscalCredits converts and sums the answered purchases (pure, tested).
func buildFiscalCredits(header Header, rows []invoicereport.FiscalCreditRowS, conv converter) (*FiscalCreditsReport, fiscalTotals, error) {
	conv.view = ViewLocal
	report := &FiscalCreditsReport{Header: header, Currency: conv.local, Rows: []FiscalCreditRow{}, ByCondition: []FiscalConditionRow{}}
	type acc struct {
		documents                    int
		amount, tax, credit, expense int64
	}
	byCondition := map[string]*acc{}
	var totals fiscalTotals
	for _, r := range rows {
		rate, err := units(r.ExchangeRate)
		if err != nil {
			return nil, totals, err
		}
		values := [4]int64{}
		skip := false
		for i, text := range []string{r.AcceptedAmount, r.AcceptedTax, r.CreditTax, r.Expense} {
			value, err := units(text)
			if err != nil {
				return nil, totals, err
			}
			converted, currency, err := conv.convert(value, r.Currency, rate)
			if err != nil {
				return nil, totals, err
			}
			if currency != conv.local {
				report.note("NOT_CONVERTED")
				skip = true
				break
			}
			values[i] = converted
		}
		if skip {
			continue
		}
		status := r.AnswerStatus
		if !r.AnswerSent {
			status = "SAVED"
		}
		counted := countedOf(r)
		report.Rows = append(report.Rows, FiscalCreditRow{
			ReceivedID: r.ReceivedID, IssueDate: r.IssueDate, Key: r.DocumentKey, Consecutive: r.Consecutive,
			DocumentType: r.DocumentType, Supplier: r.IssuerName, SupplierID: r.IssuerID, DocCurrency: r.Currency,
			MessageType: r.MessageType, Condition: r.Condition, CreditPercent: r.CreditPercent,
			AcceptedAmount: money(values[0]), AcceptedTax: money(values[1]), CreditTax: money(values[2]), Expense: money(values[3]),
			AnswerStatus: status, Counted: counted,
		})
		switch counted {
		case CreditCounted:
			totals.credit += values[2]
			totals.expense += values[3]
			a := byCondition[r.Condition]
			if a == nil {
				a = &acc{}
				byCondition[r.Condition] = a
			}
			a.documents++
			a.amount += values[0]
			a.tax += values[1]
			a.credit += values[2]
			a.expense += values[3]
		case CreditPending:
			totals.pending += values[2]
		default:
			report.NotCounted++
		}
	}
	if report.NotCounted > 0 {
		report.note("CREDITS_NOT_COUNTED")
	}
	conditions := make([]string, 0, len(byCondition))
	for c := range byCondition {
		conditions = append(conditions, c)
	}
	sort.Strings(conditions)
	for _, c := range conditions {
		a := byCondition[c]
		report.ByCondition = append(report.ByCondition, FiscalConditionRow{
			Condition: c, Documents: a.documents, AcceptedAmount: money(a.amount), AcceptedTax: money(a.tax),
			CreditTax: money(a.credit), Expense: money(a.expense),
		})
	}
	report.Count = len(report.Rows)
	report.Credit, report.PendingCredit, report.Expense = money(totals.credit), money(totals.pending), money(totals.expense)
	return report, totals, nil
}

// VatPurchases is the purchases side of the VAT summary (invsys #40).
type VatPurchases struct {
	Credit        string `json:"credit"`        // VAT credit of the answers accepted by Hacienda
	PendingCredit string `json:"pendingCredit"` // answers sent and not accepted yet
	Payable       string `json:"payable"`       // net VAT of the sales - credit (negative = credit balance)
	Documents     int    `json:"documents"`
}
