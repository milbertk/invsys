package blinvoiceissued

import (
	"encoding/json"
	"fmt"
	"math/big"
	"strings"
)

// Exact amounts (invsys #21). Hacienda v4.4 uses up to 5 decimals for money
// and 3 for quantities, rounded HALF UP (Anexos v4.4). Amounts are whole
// numbers of the smallest unit (int64), never float:
//
//	money:      1 unit = 0.00001   (12.5 -> 1250000)
//	quantity:   1 unit = 0.001     (2.5  -> 2500)
//	tax rate:   1 unit = 0.01 %    (13 % -> 1300)
//	percentage: 1 unit = 0.00001 % (10 % -> 1000000; PorcentajeOC has 5 decimals)
const (
	moneyDecimals    = 5
	quantityDecimals = 3
	rateDecimals     = 2
	percentDecimals  = 5

	moneyScale    = 100000
	quantityScale = 1000
	rateScale     = 100
	percentScale  = 100000

	maxMoney = int64(999999999999999999) // 9999999999999.99999 (XSD maximum)
)

// Number is a number typed by the user: a JSON number or a text ("12.5").
// Empty = 0. It is converted to exact units with units().
type Number string

// UnmarshalJSON accepts 12.5, "12.5", "" and null.
func (n *Number) UnmarshalJSON(data []byte) error {
	text := strings.TrimSpace(string(data))
	if text == "null" {
		*n = ""
		return nil
	}
	if strings.HasPrefix(text, `"`) {
		var s string
		if err := json.Unmarshal(data, &s); err != nil {
			return err
		}
		text = strings.TrimSpace(s)
	}
	*n = Number(text)
	return nil
}

// units converts the number to whole units of 10^-decimals, rounded HALF UP
// (away from zero for negatives). "" = 0.
func (n Number) units(decimals int) (int64, error) {
	text := strings.TrimSpace(string(n))
	if text == "" {
		return 0, nil
	}
	r, ok := new(big.Rat).SetString(text)
	if !ok {
		return 0, fmt.Errorf("%q is not a number", text)
	}
	r.Mul(r, new(big.Rat).SetInt(pow10(decimals)))
	value := roundRat(r)
	if !value.IsInt64() {
		return 0, fmt.Errorf("%q is too big", text)
	}
	return value.Int64(), nil
}

// isEmpty: nothing was typed.
func (n Number) isEmpty() bool {
	return strings.TrimSpace(string(n)) == ""
}

func pow10(n int) *big.Int {
	return new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(n)), nil)
}

// roundRat rounds HALF UP (half away from zero).
func roundRat(r *big.Rat) *big.Int {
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

// mulDiv returns round(a * b / div) HALF UP without overflow.
func mulDiv(a, b, div int64) int64 {
	r := new(big.Rat).SetFrac(new(big.Int).Mul(big.NewInt(a), big.NewInt(b)), big.NewInt(div))
	return roundRat(r).Int64()
}

// text writes units with exactly that number of decimals ("1250000", 5 -> "12.50000").
func text(value int64, decimals int) string {
	negative := value < 0
	if negative {
		value = -value
	}
	digits := fmt.Sprintf("%0*d", decimals+1, value)
	whole, fraction := digits[:len(digits)-decimals], digits[len(digits)-decimals:]
	result := whole
	if decimals > 0 {
		result += "." + fraction
	}
	if negative {
		result = "-" + result
	}
	return result
}

// money writes an amount with the 5 decimals of the XML ("12.50000").
func money(value int64) string { return text(value, moneyDecimals) }

// quantityText writes a quantity with 3 decimals ("2.500").
func quantityText(value int64) string { return text(value, quantityDecimals) }

// rateText writes a tax rate the way Hacienda writes it: 13, 4, 0.5, 0.
func rateText(value int64) string { return trimZeros(text(value, rateDecimals)) }

// percentText writes a percentage with its decimals trimmed ("10", "2.5").
func percentText(value int64) string { return trimZeros(text(value, percentDecimals)) }

func trimZeros(value string) string {
	if !strings.Contains(value, ".") {
		return value
	}
	value = strings.TrimRight(value, "0")
	return strings.TrimSuffix(value, ".")
}

// ivaRates: CodigoTarifaIVA of Hacienda v4.4 -> rate in units of 0.01 %
// (same list as blinvoiceproduct.IvaRates and the frontend VAT_RATES).
var ivaRates = map[string]int64{
	"01": 0,    // Tarifa 0% (Artículo 32, num 1, RLIVA)
	"02": 100,  // Tarifa reducida 1%
	"03": 200,  // Tarifa reducida 2%
	"04": 400,  // Tarifa reducida 4%
	"05": 0,    // Transitorio 0%
	"06": 400,  // Transitorio 4%
	"07": 800,  // Tarifa transitoria 8%
	"08": 1300, // Tarifa general 13%
	"09": 50,   // Tarifa reducida 0.5%
	"10": 0,    // Tarifa Exenta
	"11": 0,    // Tarifa 0% sin derecho a crédito
}
