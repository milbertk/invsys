package blinvoicereceived

import (
	"fmt"
	"math"
	"strings"

	"github.com/milbertk/invsys/dataBasesLedger/invoicereceived"
)

// Accepted amounts of the answer, by items (invsys #19 + #20, 2026-12-02).
//
// A partial acceptance (06) chooses the items of the document it accepts:
// each chosen item with a quantity or a percent (more than 0, at most 100).
// The server calculates the accepted amount and tax of every item from the
// document XML (never from amounts sent by the browser), with the item's own
// tax (rate, exemption). The totals are saved in the document (sql/11) and
// the items in tbl_inv_received_answer_line (sql/12).
//
//	05 accepted  -> every item at 100 % (the totals are the document totals)
//	06 partial   -> the chosen items; total > 0 and less than the document
//	07 rejected  -> no items, no amounts
//
// The amounts are in the currency of the document.

const (
	amountScale  = 100000          // 5 decimals, like NUMERIC(18,5)
	amountLimit  = 9999999999999.0 // 13 integer digits of NUMERIC(18,5)
	percentScale = 100000          // percent with 5 decimals
	fullPercent  = 100 * percentScale
)

// LineChoice is one chosen item of a partial acceptance (from the screen).
type LineChoice struct {
	Kind     string   `json:"kind"`     // LINE | CHARGE
	Number   int      `json:"number"`   // number of the item
	Percent  *float64 `json:"percent"`  // 0 < percent <= 100
	Quantity *float64 `json:"quantity"` // optional: 0 < quantity <= quantity of the line (wins over percent)
}

// AcceptedLine is an accepted item with its calculated amounts.
type AcceptedLine struct {
	DocumentLine
	AcceptedPercent  float64  `json:"acceptedPercent"`
	AcceptedQuantity *float64 `json:"acceptedQuantity"`
	AcceptedAmount   float64  `json:"acceptedAmount"`
	AcceptedTax      float64  `json:"acceptedTax"`
}

// toUnits rounds a money value to 5 decimals and returns it in 1/100000.
func toUnits(value float64) int64 {
	return int64(math.Round(value * amountScale))
}

// unitsText writes 1/100000 units as a decimal text for PostgreSQL ("1234.50000").
func unitsText(units int64) string {
	return fmt.Sprintf("%d.%05d", units/amountScale, units%amountScale)
}

// money writes a value for the messages (2 decimals).
func money(units int64) string {
	return fmt.Sprintf("%.2f", float64(units)/amountScale)
}

// part returns the units of a line amount for a percent (in 1/100000 %).
func part(lineUnits, percentUnits int64) int64 {
	if percentUnits == fullPercent {
		return lineUnits
	}
	return int64(math.Round(float64(lineUnits) * float64(percentUnits) / float64(fullPercent)))
}

func itemName(kind string, number int) string {
	if kind == LineKindCharge {
		return fmt.Sprintf("other charge %d", number)
	}
	return fmt.Sprintf("line %d", number)
}

// fullLines returns every item at 100 % (answer 05).
func fullLines(lines []DocumentLine) []AcceptedLine {
	accepted := make([]AcceptedLine, 0, len(lines))
	for _, l := range lines {
		a := AcceptedLine{DocumentLine: l, AcceptedPercent: 100, AcceptedAmount: l.Amount, AcceptedTax: l.Tax}
		if l.Quantity != nil {
			q := *l.Quantity
			a.AcceptedQuantity = &q
		}
		accepted = append(accepted, a)
	}
	return accepted
}

// acceptLines validates the chosen items of a partial acceptance (06) and
// returns them with their amounts and the totals as decimal texts (pure,
// tested).
func acceptLines(doc *invoicereceived.ReceivedDocumentS, lines []DocumentLine, choices []LineChoice) ([]AcceptedLine, *string, *string, error) {
	if len(choices) == 0 {
		return nil, nil, nil, invalid("choose at least one item of the document to accept it partially")
	}
	byKey := map[string]DocumentLine{}
	for _, l := range lines {
		byKey[fmt.Sprintf("%s|%d", l.Kind, l.Number)] = l
	}
	chosen := map[string]bool{}
	accepted := make([]AcceptedLine, 0, len(choices))
	var amountUnits, taxUnits int64
	allFull := len(choices) == len(lines)

	for _, c := range choices {
		kind := strings.ToUpper(strings.TrimSpace(c.Kind))
		if kind == "" {
			kind = LineKindLine
		}
		key := fmt.Sprintf("%s|%d", kind, c.Number)
		line, ok := byKey[key]
		if !ok {
			return nil, nil, nil, invalid("the %s does not exist in the document", itemName(kind, c.Number))
		}
		if chosen[key] {
			return nil, nil, nil, invalid("the %s is chosen twice", itemName(kind, c.Number))
		}
		chosen[key] = true

		var percentUnits int64
		var quantity *float64
		switch {
		case c.Quantity != nil && line.Quantity != nil && *line.Quantity > 0:
			q := *c.Quantity
			if math.IsNaN(q) || math.IsInf(q, 0) || q <= 0 || q > *line.Quantity+1e-9 {
				return nil, nil, nil, invalid("%s: the accepted quantity must be more than 0 and at most %s", itemName(kind, c.Number), trimNumber(*line.Quantity))
			}
			q = math.Min(math.Round(q*amountScale)/amountScale, *line.Quantity)
			quantity = &q
			percentUnits = int64(math.Round(q / *line.Quantity * fullPercent))
		case c.Percent != nil:
			p := *c.Percent
			if math.IsNaN(p) || math.IsInf(p, 0) || p <= 0 || p > 100 {
				return nil, nil, nil, invalid("%s: the accepted percent must be more than 0 and at most 100", itemName(kind, c.Number))
			}
			percentUnits = int64(math.Round(p * percentScale))
			if line.Quantity != nil && *line.Quantity > 0 {
				q := math.Round(*line.Quantity*float64(percentUnits)/fullPercent*amountScale) / amountScale
				quantity = &q
			}
		default:
			return nil, nil, nil, invalid("%s: write the accepted quantity or percent", itemName(kind, c.Number))
		}
		if percentUnits <= 0 {
			return nil, nil, nil, invalid("%s: the accepted part is too small", itemName(kind, c.Number))
		}
		if percentUnits > fullPercent {
			percentUnits = fullPercent
		}
		if percentUnits != fullPercent {
			allFull = false
		}
		a, t := part(toUnits(line.Amount), percentUnits), part(toUnits(line.Tax), percentUnits)
		amountUnits += a
		taxUnits += t
		accepted = append(accepted, AcceptedLine{
			DocumentLine:     line,
			AcceptedPercent:  float64(percentUnits) / percentScale,
			AcceptedQuantity: quantity,
			AcceptedAmount:   float64(a) / amountScale,
			AcceptedTax:      float64(t) / amountScale,
		})
	}

	totalUnits := amountUnits + taxUnits
	if allFull {
		return nil, nil, nil, invalid("every item is accepted at 100 %%: use accepted (05)")
	}
	if totalUnits <= 0 {
		return nil, nil, nil, invalid("the chosen items add 0; to accept nothing, reject the document (07)")
	}
	if float64(totalUnits)/amountScale > amountLimit {
		return nil, nil, nil, invalid("the accepted total is too big")
	}
	if doc != nil && doc.Total != nil && totalUnits >= toUnits(*doc.Total) {
		return nil, nil, nil, invalid("the accepted total (%s) must be less than the total of the document (%s); to accept everything, use accepted (05)", money(totalUnits), money(toUnits(*doc.Total)))
	}
	amountText, taxText := unitsText(amountUnits), unitsText(taxUnits)
	return accepted, &amountText, &taxText, nil
}

// trimNumber writes a quantity without useless zeros (3, 2.5).
func trimNumber(v float64) string {
	s := fmt.Sprintf("%.5f", v)
	s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	return s
}
