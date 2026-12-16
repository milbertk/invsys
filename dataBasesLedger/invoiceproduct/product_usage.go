package invoiceproduct

import (
	"fmt"
	"strings"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
)

// CountIssuedUses returns how many issued documents of the company have a
// line with this product (invsys #25, 2026-12-04). A product used in a
// document is not deleted: it is set as Inactive (the documents keep their
// own copy of each line, but the link to the catalog stays meaningful).
// Runs only when a product is deleted, so no extra index is needed.
func CountIssuedUses(companyID string, productID int64) (int, error) {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return 0, fmt.Errorf("database connection error: %w", err)
	}
	var n int
	if err := db.QueryRow(`
		SELECT count(DISTINCT l.issued_id)
		FROM public.tbl_inv_issued_line l
		JOIN public.tbl_inv_issued_document d ON d.issued_id = l.issued_id
		WHERE d.company_id = $1 AND l.product_id = $2
	`, strings.TrimSpace(companyID), productID).Scan(&n); err != nil {
		return 0, fmt.Errorf("failed to count the documents of the product: %w", err)
	}
	return n, nil
}
