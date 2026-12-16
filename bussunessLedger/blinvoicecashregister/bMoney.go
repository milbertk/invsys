package blinvoicecashregister

import (
	"encoding/json"
	"fmt"
	"math/big"
	"strings"
)

// Exact money of the shifts: whole units of 0.00001 (int64), never float, the
// same scale as the documents (blinvoiceissued/bAmounts.go).
const (
	moneyDecimals = 5
	maxCash       = int64(99999999999900000) // 999 999 999 999.00000
)

// Number is an amount typed by the user: a JSON number or a text ("12.5").
// Empty = not typed.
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

// isEmpty: nothing was typed.
func (n Number) isEmpty() bool {
	return strings.TrimSpace(string(n)) == ""
}

// cash converts a typed amount of cash (0 or more, up to 999 999 999 999)
// to units, rounded HALF UP. "" = 0.
func (n Number) cash(field string) (int64, error) {
	value, err := units(strings.ReplaceAll(strings.TrimSpace(string(n)), ",", ""))
	if err != nil {
		return 0, fmt.Errorf("invalid %s: write an amount, for example 25000 or 25000.50", field)
	}
	if value < 0 || value > maxCash {
		return 0, fmt.Errorf("invalid %s: from 0 to 999999999999", field)
	}
	return value, nil
}

// units converts an exact decimal text (also NUMERIC::text) to units.
func units(text string) (int64, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return 0, nil
	}
	r, ok := new(big.Rat).SetString(text)
	if !ok {
		return 0, fmt.Errorf("%q is not a number", text)
	}
	r.Mul(r, new(big.Rat).SetInt64(100000))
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

func moneyPtr(value int64) *string {
	text := money(value)
	return &text
}
