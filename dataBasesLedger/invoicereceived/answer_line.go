package invoicereceived

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
)

// Accepted items of the answer to a received document (invsys #20, sql/12):
// table public.tbl_inv_received_answer_line. 05 = every item at 100 %,
// 06 = the items the company chose, 07 = none. A copy of each item (amount,
// tax, rate) is kept, so later reports (fiscal credits by tax rate) do not
// need to read the XML again.

// AnswerLineS is one accepted item.
type AnswerLineS struct {
	ReceivedID       int64     `json:"receivedId"`
	Kind             string    `json:"kind"` // LINE | CHARGE
	Number           int       `json:"number"`
	Code             *string   `json:"code"`
	Description      string    `json:"description"`
	Unit             *string   `json:"unit"`
	Quantity         *float64  `json:"quantity"`
	LineAmount       float64   `json:"lineAmount"` // without tax, after discounts
	TaxCode          *string   `json:"taxCode"`
	TaxRateCode      *string   `json:"taxRateCode"`
	TaxRate          *float64  `json:"taxRate"`
	LineTax          float64   `json:"lineTax"`
	AcceptedPercent  float64   `json:"acceptedPercent"`
	AcceptedQuantity *float64  `json:"acceptedQuantity"`
	AcceptedAmount   float64   `json:"acceptedAmount"`
	AcceptedTax      float64   `json:"acceptedTax"`
	CreatedAt        time.Time `json:"createdAt"`
}

// decimal writes a money / quantity value with 5 decimals for NUMERIC(18,5).
func decimal(v float64) string {
	return strconv.FormatFloat(v, 'f', 5, 64)
}

func decimalPtr(v *float64) *string {
	if v == nil {
		return nil
	}
	s := decimal(*v)
	return &s
}

// ReplaceAnswerLines replaces the accepted items of a received document
// (none = only delete). exec is the transaction of the answer.
func ReplaceAnswerLines(exec dbmanager.Executor, receivedID int64, lines []AnswerLineS) error {
	if _, err := exec.Exec(`DELETE FROM public.tbl_inv_received_answer_line WHERE received_id = $1`, receivedID); err != nil {
		return fmt.Errorf("failed to delete the accepted items: %w", err)
	}
	for _, l := range lines {
		_, err := exec.Exec(`
			INSERT INTO public.tbl_inv_received_answer_line (
				received_id, line_kind, line_number, code, description, unit, quantity, line_amount,
				tax_code, tax_rate_code, tax_rate, line_tax,
				accepted_percent, accepted_quantity, accepted_amount, accepted_tax
			) VALUES ($1, $2, $3, $4, $5, $6, $7::numeric, $8::numeric, $9, $10, $11::numeric, $12::numeric,
				$13::numeric, $14::numeric, $15::numeric, $16::numeric)`,
			receivedID, l.Kind, l.Number, cutPtr(l.Code, 60), cut(l.Description, 400), cutPtr(l.Unit, 20),
			decimalPtr(l.Quantity), decimal(l.LineAmount), cutPtr(l.TaxCode, 4), cutPtr(l.TaxRateCode, 4),
			decimalPtr(l.TaxRate), decimal(l.LineTax),
			decimal(l.AcceptedPercent), decimalPtr(l.AcceptedQuantity), decimal(l.AcceptedAmount), decimal(l.AcceptedTax))
		if err != nil {
			return fmt.Errorf("failed to save the accepted item %s %d: %w", l.Kind, l.Number, err)
		}
	}
	return nil
}

// SelectAnswerLines returns the accepted items of a received document of the company.
func SelectAnswerLines(companyID string, receivedID int64) ([]AnswerLineS, error) {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, fmt.Errorf("database connection error: %w", err)
	}
	rows, err := db.Query(`
		SELECT l.received_id, l.line_kind, l.line_number, l.code, l.description, l.unit, l.quantity, l.line_amount,
		       l.tax_code, l.tax_rate_code, l.tax_rate, l.line_tax,
		       l.accepted_percent, l.accepted_quantity, l.accepted_amount, l.accepted_tax, l.created_at
		FROM public.tbl_inv_received_answer_line l
		JOIN public.tbl_inv_received_document d ON d.received_id = l.received_id
		WHERE d.company_id = $1 AND l.received_id = $2
		ORDER BY CASE l.line_kind WHEN 'LINE' THEN 1 ELSE 2 END, l.line_number`,
		strings.TrimSpace(companyID), receivedID)
	if err != nil {
		return nil, fmt.Errorf("failed to select the accepted items: %w", err)
	}
	defer rows.Close()
	lines := []AnswerLineS{}
	for rows.Next() {
		var l AnswerLineS
		if err := rows.Scan(&l.ReceivedID, &l.Kind, &l.Number, &l.Code, &l.Description, &l.Unit, &l.Quantity, &l.LineAmount,
			&l.TaxCode, &l.TaxRateCode, &l.TaxRate, &l.LineTax,
			&l.AcceptedPercent, &l.AcceptedQuantity, &l.AcceptedAmount, &l.AcceptedTax, &l.CreatedAt); err != nil {
			return nil, fmt.Errorf("failed to read an accepted item: %w", err)
		}
		lines = append(lines, l)
	}
	return lines, rows.Err()
}
