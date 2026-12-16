package invoiceissued

import (
	"fmt"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
)

// Payments of an issued document (sql/17, invsys #27): up to 4 MedioPago of
// Hacienda v4.4, each with its amount; cash may keep what the customer gave
// and the change. tbl_inv_issued_document.payment_method is the first one.

// IssuedPaymentS represents one row of public.tbl_inv_issued_payment.
type IssuedPaymentS struct {
	IssuedID           int64    `json:"-"`
	PaymentNumber      int      `json:"paymentNumber"`
	PaymentMethod      string   `json:"paymentMethod"`
	PaymentMethodOther *string  `json:"paymentMethodOther"`
	Amount             Decimal  `json:"amount"`
	CashReceived       *Decimal `json:"cashReceived"`
	ChangeGiven        *Decimal `json:"changeGiven"`
}

func decimalText(value *Decimal) *string {
	if value == nil {
		return nil
	}
	text := string(*value)
	return &text
}

// InsertPayments saves the payments of a document (inside its transaction).
func InsertPayments(exec dbmanager.Executor, issuedID int64, payments []IssuedPaymentS) error {
	for _, p := range payments {
		if _, err := exec.Exec(`
			INSERT INTO public.tbl_inv_issued_payment (
				issued_id, payment_number, payment_method, payment_method_other, amount, cash_received, change_given
			) VALUES ($1, $2, $3, $4, $5::numeric(18,5), $6::numeric(18,5), $7::numeric(18,5))
		`, issuedID, p.PaymentNumber, p.PaymentMethod, p.PaymentMethodOther, string(p.Amount),
			decimalText(p.CashReceived), decimalText(p.ChangeGiven)); err != nil {
			return fmt.Errorf("failed to insert payment %d: %w", p.PaymentNumber, err)
		}
	}
	return nil
}

// SelectPayments returns the payments of a document in order.
func SelectPayments(exec dbmanager.Executor, issuedID int64) ([]IssuedPaymentS, error) {
	rows, err := exec.Query(`
		SELECT issued_id, payment_number, payment_method, payment_method_other, amount::text,
		       cash_received::text, change_given::text
		FROM public.tbl_inv_issued_payment
		WHERE issued_id = $1
		ORDER BY payment_number
	`, issuedID)
	if err != nil {
		return nil, fmt.Errorf("failed to select payments: %w", err)
	}
	defer rows.Close()
	list := []IssuedPaymentS{}
	for rows.Next() {
		var p IssuedPaymentS
		var received, change *string
		if err := rows.Scan(&p.IssuedID, &p.PaymentNumber, &p.PaymentMethod, &p.PaymentMethodOther, &p.Amount, &received, &change); err != nil {
			return nil, fmt.Errorf("failed to read payment: %w", err)
		}
		if received != nil {
			value := Decimal(*received)
			p.CashReceived = &value
		}
		if change != nil {
			value := Decimal(*change)
			p.ChangeGiven = &value
		}
		list = append(list, p)
	}
	return list, rows.Err()
}
