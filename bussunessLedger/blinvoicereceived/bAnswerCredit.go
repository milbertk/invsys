package blinvoicereceived

import (
	"math"
	"strings"

	"github.com/milbertk/invsys/dataBasesLedger/invoicereceived"
)

// VAT credit of an answer (invsys #39, 2026-12-07).
//
// The MensajeReceptor tells Hacienda how much of the VAT of the purchase the
// company takes as a credit (MontoTotalImpuestoAcreditar) and how much of it
// is an expense (MontoTotalDeGastoAplicable). The condition (CondicionImpuesto)
// is chosen in the answer:
//
//	01 general VAT credit            credit = the whole accepted tax
//	02 partial VAT credit            credit = accepted tax x percent (typed)
//	03 capital goods                 credit = the whole accepted tax
//	04 current expense, no credit    credit = 0
//	05 proportionality (prorrata)    credit = accepted tax x proportionality %
//	                                 (typed, or the company % of #40)
//
//	expense = accepted amount + (accepted tax - credit)
//
// The accepted amounts are the ones of the answer (05 the whole document, 06
// the chosen items); 07 (rejected) has no credit and no expense. The amounts
// are in the currency of the document, with 5 decimals.

// conditionNeedsPercent: the conditions with a percent of the tax.
func conditionNeedsPercent(condition string) bool {
	return condition == "02" || condition == "05"
}

// CreditAmounts is the VAT credit of an answer, in 1/100000 units.
type CreditAmounts struct {
	PercentUnits *int64 // 02 / 05 only, percent with 5 decimals
	CreditUnits  int64
	ExpenseUnits int64
}

// creditOf calculates the VAT credit of an accepted amount and tax (pure,
// tested). percent: 02 / 05 only (0..100).
func creditOf(condition string, amountUnits, taxUnits int64, percent *float64) (*CreditAmounts, error) {
	if amountUnits < 0 || taxUnits < 0 {
		return nil, invalid("the accepted amounts can not be negative")
	}
	c := &CreditAmounts{}
	switch condition {
	case "01", "03":
		c.CreditUnits = taxUnits
	case "04":
		c.CreditUnits = 0
	case "02", "05":
		if percent == nil {
			if condition == "05" {
				return nil, invalid("write the proportionality percent of the VAT credit (condition 05), or save it in Company configuration -> Fiscal credits")
			}
			return nil, invalid("write the percent of the VAT you take as credit (condition 02)")
		}
		p := *percent
		if math.IsNaN(p) || math.IsInf(p, 0) || p < 0 || p > 100 {
			return nil, invalid("the credit percent must be from 0 to 100")
		}
		units := int64(math.Round(p * percentScale))
		c.PercentUnits = &units
		c.CreditUnits = part(taxUnits, units)
	default:
		return nil, invalid("taxCreditCondition must be 01 to 05")
	}
	if c.CreditUnits > taxUnits {
		c.CreditUnits = taxUnits
	}
	c.ExpenseUnits = amountUnits + taxUnits - c.CreditUnits
	return c, nil
}

// acceptedUnits returns the accepted amount and tax of an answer in units:
// 05 = the whole document, 06 = the chosen items (their texts). known =
// false when a 05 document has no total in its XML.
func acceptedUnits(messageType string, doc *invoicereceived.ReceivedDocumentS, amountText, taxText *string) (amount, tax int64, known bool) {
	switch messageType {
	case "05":
		if doc == nil || doc.Total == nil {
			return 0, 0, false
		}
		total := toUnits(*doc.Total)
		if doc.TotalTax != nil {
			tax = toUnits(*doc.TotalTax)
		}
		return total - tax, tax, true
	case "06":
		if amountText == nil || taxText == nil {
			return 0, 0, false
		}
		return parseUnits(*amountText), parseUnits(*taxText), true
	}
	return 0, 0, false
}

// parseUnits reads a decimal text of unitsText ("1234.50000").
func parseUnits(text string) int64 {
	text = strings.TrimSpace(text)
	negative := strings.HasPrefix(text, "-")
	text = strings.TrimPrefix(text, "-")
	whole, frac, _ := strings.Cut(text, ".")
	var units int64
	for _, r := range whole {
		units = units*10 + int64(r-'0')
	}
	frac = (frac + "00000")[:5]
	var f int64
	for _, r := range frac {
		f = f*10 + int64(r-'0')
	}
	units = units*amountScale + f
	if negative {
		return -units
	}
	return units
}

// percentText writes a percent in 1/100000 units for PostgreSQL ("12.50000").
func percentText(units int64) string {
	return unitsText(units)
}
