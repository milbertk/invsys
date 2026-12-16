package blinvoiceissued

import "testing"

// Parts of a line (invsys #23): the parts of a line always add up to the
// line, and the cancellation codes of the notes.
func TestPartOfLine(t *testing.T) {
	// 5 x 1000.00 with a discount of 500: credit 2, then 2, then the rest (1).
	line := lineData{Quantity: 5000, UnitPrice: 1000 * moneyScale, Discount: 500 * moneyScale, RateCode: "02"}
	first := partOfLine(line, 2000, lineCredit{})
	if first.Quantity != 2000 || first.Discount != 200*moneyScale {
		t.Fatalf("first part = %d / %d", first.Quantity, first.Discount)
	}
	second := partOfLine(line, 2000, lineCredit{Quantity: 2000, Discount: first.Discount})
	rest := partOfLine(line, 1000, lineCredit{Quantity: 4000, Discount: first.Discount + second.Discount})
	if first.Discount+second.Discount+rest.Discount != line.Discount {
		t.Errorf("discounts %d + %d + %d != %d", first.Discount, second.Discount, rest.Discount, line.Discount)
	}

	// A discount that does not divide exactly: 3 parts of 1 of a line of 3
	// with a discount of 1.00001 -> 0.33334 + 0.33334 + rest 0.33333.
	odd := lineData{Quantity: 3000, UnitPrice: 10 * moneyScale, Discount: 100001}
	a := partOfLine(odd, 1000, lineCredit{})
	b := partOfLine(odd, 1000, lineCredit{Quantity: 1000, Discount: a.Discount})
	c := partOfLine(odd, 1000, lineCredit{Quantity: 2000, Discount: a.Discount + b.Discount})
	if a.Discount+b.Discount+c.Discount != odd.Discount || c.Discount < 0 {
		t.Errorf("odd discounts %d + %d + %d != %d", a.Discount, b.Discount, c.Discount, odd.Discount)
	}

	// The discount never passes the amount of the part.
	big := lineData{Quantity: 1000, UnitPrice: 1, Discount: 1}
	if got := partOfLine(big, 1, lineCredit{}); got.Discount > mulDiv(1, 1, quantityScale) {
		t.Errorf("discount %d over the amount", got.Discount)
	}
}

func TestNoteCodes(t *testing.T) {
	if purposeOf("02", "01") != "ANNULMENT" || purposeOf("02", "13") != "ANNULMENT" || purposeOf("02", "04") != "NORMAL" {
		t.Error("a debit note with 01 / 13 cancels a credit note")
	}
	if listHas(typeRules[TypeCreditNote].ReferenceCodes, "12") {
		t.Error("code 12 waits for the exonerations")
	}
	if !listHas(cancellableTypes, TypeCreditNote) {
		t.Error("a credit note can be cancelled (with a debit note)")
	}
	if referenceTypeFor("03", "02", "01", "SALE") != "03" || referenceTypeFor("03", "02", "01", "PURCHASE") != "17" {
		t.Error("TipoDocIR of a debit note that cancels a credit note")
	}
}
