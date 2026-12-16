package blinvoicereport

import (
	"fmt"
	"math/big"
	"strings"
)

// Exact money of the reports: whole units of 0.00001 (int64), never float,
// the same scale as the documents. Quantities use the same scale (they have
// 3 decimals in the lines).
const moneyDecimals = 5

const scale = int64(100000)

// units converts an exact decimal text (also NUMERIC::text) to units,
// rounded half away from zero.
func units(text string) (int64, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return 0, nil
	}
	r, ok := new(big.Rat).SetString(text)
	if !ok {
		return 0, fmt.Errorf("%q is not a number", text)
	}
	r.Mul(r, new(big.Rat).SetInt64(scale))
	value := roundHalfUp(r)
	if !value.IsInt64() {
		return 0, fmt.Errorf("%q is too big", text)
	}
	return value.Int64(), nil
}

// roundHalfUp rounds half away from zero.
func roundHalfUp(r *big.Rat) *big.Int {
	num := new(big.Int).Set(r.Num())
	den := r.Denom()
	negative := num.Sign() < 0
	num.Abs(num)
	quotient, remainder := new(big.Int).QuoRem(num, den, new(big.Int))
	if new(big.Int).Mul(remainder, big.NewInt(2)).Cmp(den) >= 0 {
		quotient.Add(quotient, big.NewInt(1))
	}
	if negative {
		quotient.Neg(quotient)
	}
	return quotient
}

// money writes units with 5 decimals ("1250000" -> "12.50000").
func money(value int64) string {
	negative := value < 0
	if negative {
		value = -value
	}
	digits := fmt.Sprintf("%0*d", moneyDecimals+1, value)
	result := digits[:len(digits)-moneyDecimals] + "." + digits[len(digits)-moneyDecimals:]
	if negative {
		result = "-" + result
	}
	return result
}

// converter turns amounts of a document into the currency of the view.
type converter struct {
	view  string // BY_CURRENCY | LOCAL
	local string // CRC | USD
}

// target is the currency an amount of the document is shown in. In the
// LOCAL view a document in dollars of a Costa Rica company goes to colones;
// a document that can not be converted (colones in a US company: its
// exchange rate is always 1) keeps its own currency.
func (c converter) target(currency string) string {
	if c.view == ViewLocal && c.canConvert(currency) {
		return c.local
	}
	return currency
}

func (c converter) canConvert(currency string) bool {
	return currency == c.local || (c.local == "CRC" && currency == "USD")
}

// convert returns the amount in the currency of the view (pure, tested):
// dollars x exchange rate (colones per dollar), rounded to 5 decimals.
func (c converter) convert(amount int64, currency string, rate int64) (int64, string, error) {
	target := c.target(currency)
	if target == currency {
		return amount, currency, nil
	}
	if rate <= 0 {
		return 0, "", fmt.Errorf("the exchange rate of a document in %s is missing", currency)
	}
	value := roundHalfUp(new(big.Rat).SetFrac(
		new(big.Int).Mul(big.NewInt(amount), big.NewInt(rate)), big.NewInt(scale)))
	if !value.IsInt64() {
		return 0, "", fmt.Errorf("an amount is too big to convert")
	}
	return value.Int64(), target, nil
}

// localCurrency: colones for a Costa Rica company, dollars for a US company.
func localCurrency(country string) string {
	if strings.EqualFold(strings.TrimSpace(country), "US") {
		return "USD"
	}
	return "CRC"
}

// currencyOrder: colones first, then dollars, then any other.
func currencyOrder(currency string) int {
	switch currency {
	case "CRC":
		return 0
	case "USD":
		return 1
	}
	return 2
}
