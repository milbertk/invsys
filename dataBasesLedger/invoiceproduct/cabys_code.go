package invoiceproduct

import (
	"fmt"
	"strings"
	"time"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
)

// CABYS codes already checked with Hacienda's catalog (invsys #29,
// 2026-12-06). Table in sql/19_migration_external_documents.sql; one copy for
// every company, so a document does not ask Hacienda again for a code it
// already knows.

// CabysCodeS represents one row of public.tbl_inv_cabys_code.
type CabysCodeS struct {
	CabysCode   string    `json:"cabysCode"`
	Found       bool      `json:"found"` // false: Hacienda's catalog does not have it
	Description *string   `json:"description,omitempty"`
	TaxRate     *float64  `json:"taxRate,omitempty"` // VAT % of the code in the catalog
	CheckedAt   time.Time `json:"checkedAt"`
}

// SelectCabysCodes returns the saved rows of those codes (code -> row).
func SelectCabysCodes(codes []string) (map[string]CabysCodeS, error) {
	found := map[string]CabysCodeS{}
	if len(codes) == 0 {
		return found, nil
	}
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, fmt.Errorf("database connection error: %w", err)
	}
	marks := make([]string, len(codes))
	args := make([]any, len(codes))
	for i, code := range codes {
		marks[i] = fmt.Sprintf("$%d", i+1)
		args[i] = code
	}
	rows, err := db.Query(`
		SELECT cabys_code, found, description, tax_rate::float8, checked_at
		FROM public.tbl_inv_cabys_code
		WHERE cabys_code IN (`+strings.Join(marks, ", ")+`)
	`, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to select cabys codes: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var c CabysCodeS
		if err := rows.Scan(&c.CabysCode, &c.Found, &c.Description, &c.TaxRate, &c.CheckedAt); err != nil {
			return nil, fmt.Errorf("failed to read cabys code: %w", err)
		}
		found[strings.TrimSpace(c.CabysCode)] = c
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read cabys codes: %w", err)
	}
	return found, nil
}

// Upsert saves what Hacienda answered for the code (checked now).
func (c *CabysCodeS) Upsert() error {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return fmt.Errorf("database connection error: %w", err)
	}
	description := c.Description
	if description != nil && len([]rune(*description)) > 500 {
		cut := string([]rune(*description)[:500])
		description = &cut
	}
	if err := db.QueryRow(`
		INSERT INTO public.tbl_inv_cabys_code (cabys_code, found, description, tax_rate, checked_at)
		VALUES ($1, $2, $3, $4, now())
		ON CONFLICT (cabys_code) DO UPDATE
		SET found = EXCLUDED.found, description = EXCLUDED.description,
		    tax_rate = EXCLUDED.tax_rate, checked_at = now()
		RETURNING checked_at
	`, c.CabysCode, c.Found, description, c.TaxRate).Scan(&c.CheckedAt); err != nil {
		return fmt.Errorf("failed to save cabys code: %w", err)
	}
	return nil
}
