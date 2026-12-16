package blinvoiceissued

import (
	"strings"

	"github.com/milbertk/invsys/dataBasesLedger/invoiceissued"
)

// More than one payment method per document (invsys #27, 2026-12-05).
//
// Hacienda v4.4 allows up to 4 MedioPago, each with TipoMedioPago,
// MedioPagoOtros (99, 3 to 100 characters) and TotalMedioPago (required
// when there is more than one). invsys rules:
//   - payments, when given, add up to the total of the document (a
//     difference of up to 0.01, the rounding of the screens, goes to the last
//     payment typed, so the XML adds up exactly);
//   - one payment may be without amount: it is the rest of the total (one
//     payment alone = the whole total);
//   - the amounts typed must be more than 0;
//   - cash (01) may keep what the customer gave: the change is calculated
//     (received must be at least the amount);
//   - no payments: cash for the whole total, except on credit (02 / 10),
//     where the document has no payment (as before #27);
//   - the old single paymentMethod field still works (one payment).
// The first payment is also saved in tbl_inv_issued_document.payment_method.

// PaymentInput is one payment of POST .../issued-documents (payments).
type PaymentInput struct {
	Method       string `json:"method"`       // TipoMedioPago: 01..07, 99
	MethodOther  string `json:"methodOther"`  // 99: the description
	Amount       Number `json:"amount"`       // empty with one payment = the total
	CashReceived Number `json:"cashReceived"` // cash only: what the customer gave
}

// paymentData is one checked payment (amounts in units of 0.00001).
type paymentData struct {
	Method       string
	Other        string
	Amount       int64 // 0 with one payment = not typed (the total)
	AmountTyped  bool
	CashReceived int64 // 0 = not typed
	Change       int64
}

const maxPayments = 4

// readPayments checks the payments typed (or the single payment method of
// before #27). The amounts are checked against the total by resolvePayments.
func readPayments(inputs []PaymentInput, singleMethod, singleOther, condition string) ([]paymentData, error) {
	if len(inputs) == 0 {
		method := strings.TrimSpace(singleMethod)
		if method == "" {
			if creditCondition(condition) {
				return nil, nil
			}
			method = "01"
		}
		inputs = []PaymentInput{{Method: method, MethodOther: singleOther}}
	}
	if len(inputs) > maxPayments {
		return nil, invalid("up to %d payment methods per document", maxPayments)
	}
	payments := make([]paymentData, 0, len(inputs))
	for i, in := range inputs {
		p := paymentData{Method: strings.TrimSpace(in.Method)}
		if !listHas(paymentMethods, p.Method) {
			return nil, invalid("payment %d: payment method %s is not valid", i+1, p.Method)
		}
		if p.Method == "99" {
			p.Other = strings.Join(strings.Fields(in.MethodOther), " ")
			if n := len([]rune(p.Other)); n < 3 || n > 100 {
				return nil, invalid("payment %d: describe the payment method (3 to 100 characters)", i+1)
			}
		}
		if !in.Amount.isEmpty() {
			amount, err := in.Amount.units(moneyDecimals)
			if err != nil || amount < 0 || amount > maxMoney {
				return nil, invalid("payment %d: the amount is not valid", i+1)
			}
			p.Amount, p.AmountTyped = amount, true
		}
		if !in.CashReceived.isEmpty() {
			if p.Method != "01" {
				return nil, invalid("payment %d: the amount received is only for cash (01)", i+1)
			}
			received, err := in.CashReceived.units(moneyDecimals)
			if err != nil || received < 0 || received > maxMoney {
				return nil, invalid("payment %d: the cash received is not valid", i+1)
			}
			p.CashReceived = received
		}
		payments = append(payments, p)
	}
	return payments, nil
}

// paymentMargin: the payments may differ from the total by up to 0.01 (the
// screens round to 2 decimals, the total has 5); the last payment typed takes
// the difference, so the XML always adds up exactly.
const paymentMargin = int64(1000)

// resolvePayments fills the amount of the payment without amount (the rest
// of the total; only one may be empty) and checks that the payments add up
// to the total; calculates the change of cash (pure, tested).
func resolvePayments(payments []paymentData, total int64) ([]paymentData, error) {
	if len(payments) == 0 {
		return nil, nil
	}
	result := make([]paymentData, len(payments))
	copy(result, payments)
	typedSum, rest, lastTyped := int64(0), -1, -1
	for i, p := range result {
		if !p.AmountTyped {
			if rest >= 0 {
				return nil, invalid("payment %d: with several payment methods write the amount of each one (one can be empty: the rest)", i+1)
			}
			rest = i
			continue
		}
		if len(result) > 1 && p.Amount <= 0 {
			return nil, invalid("payment %d: the amount must be more than 0", i+1)
		}
		typedSum += p.Amount
		lastTyped = i
	}
	switch {
	case rest >= 0:
		left := total - typedSum
		if left < 0 || (left == 0 && len(result) > 1) {
			return nil, invalid("the payments typed (%s) already cover the total of the document (%s): remove the empty one", money(typedSum), money(total))
		}
		result[rest].Amount, result[rest].AmountTyped = left, true
	case typedSum != total:
		diff := total - typedSum
		if diff < -paymentMargin || diff > paymentMargin || result[lastTyped].Amount+diff < 0 {
			if len(result) == 1 {
				return nil, invalid("the payment (%s) must be the total of the document (%s)", money(typedSum), money(total))
			}
			return nil, invalid("the payments add up to %s and the total of the document is %s", money(typedSum), money(total))
		}
		result[lastTyped].Amount += diff // rounding of the screen (up to 0.01)
	}
	for i := range result {
		p := &result[i]
		if p.CashReceived == 0 {
			continue
		}
		if p.CashReceived < p.Amount {
			return nil, invalid("payment %d: the cash received (%s) is less than the amount (%s)", i+1, money(p.CashReceived), money(p.Amount))
		}
		p.Change = p.CashReceived - p.Amount
	}
	return result, nil
}

// scalePayments gives a note the payments of the document it cancels: the
// same methods, each one in proportion to the total of the note (the last
// one takes the rounding) (pure, tested).
func scalePayments(original []invoiceissued.IssuedPaymentS, originalTotal, total int64) ([]paymentData, error) {
	if len(original) == 0 {
		return nil, nil
	}
	result := make([]paymentData, 0, len(original))
	left := total
	for i, p := range original {
		amount, err := unitsOf(p.Amount, moneyDecimals)
		if err != nil {
			return nil, err
		}
		share := left // the last one takes what is left
		if i < len(original)-1 {
			share = 0
			if originalTotal > 0 {
				share = min(mulDiv(amount, total, originalTotal), left)
			}
		}
		left -= share
		if share == 0 && len(original) > 1 {
			continue // nothing of this method is left
		}
		other := ""
		if p.PaymentMethodOther != nil {
			other = *p.PaymentMethodOther
		}
		result = append(result, paymentData{Method: p.PaymentMethod, Other: other, Amount: share, AmountTyped: true})
	}
	return result, nil
}

// dbPayments: the rows of tbl_inv_issued_payment.
func dbPayments(payments []paymentData) []invoiceissued.IssuedPaymentS {
	rows := make([]invoiceissued.IssuedPaymentS, 0, len(payments))
	for i, p := range payments {
		row := invoiceissued.IssuedPaymentS{
			PaymentNumber: i + 1,
			PaymentMethod: p.Method,
			Amount:        invoiceissued.Decimal(money(p.Amount)),
		}
		if p.Method == "99" {
			row.PaymentMethodOther = optional(p.Other)
		}
		if p.CashReceived > 0 {
			received := invoiceissued.Decimal(money(p.CashReceived))
			change := invoiceissued.Decimal(money(p.Change))
			row.CashReceived, row.ChangeGiven = &received, &change
		}
		rows = append(rows, row)
	}
	return rows
}

// paymentsOfDocument: the payments and the total of a cancelled document.
type paymentsOfDocument struct {
	Payments []invoiceissued.IssuedPaymentS
	Total    int64
}

// finalPayments: the payments of the document being saved, checked against
// its total.
func (p *prepared) finalPayments(total int64) ([]paymentData, error) {
	payments := p.Payments
	if p.paymentsOf != nil {
		scaled, err := scalePayments(p.paymentsOf.Payments, p.paymentsOf.Total, total)
		if err != nil {
			return nil, err
		}
		payments = scaled
	}
	return resolvePayments(payments, total)
}
