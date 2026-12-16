package invoicereport

import (
	"fmt"
	"strings"
	"time"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
)

// DocumentRowS is one document of a report with what the reports show
// (amounts are exact texts, NUMERIC::text, in the document currency).
type DocumentRowS struct {
	IssuedID          int64
	InternalNumber    int64
	DocumentType      string
	Electronic        bool
	Category          string
	Purpose           string
	BranchCode        string
	BranchName        *string // from the branch
	TerminalCode      string
	Consecutive       string
	IssuedAt          time.Time
	CustomerID        *int64
	ReceiverID        *string
	ReceiverName      *string
	SaleCondition     string
	PaymentMethod     *string
	Currency          string
	ExchangeRate      string
	TotalDiscount     string
	TotalNet          string
	TotalTax          string
	TotalOtherCharges string
	Total             string
	HaciendaStatus    string
	Cancelled         bool    // cancelled by an annulment
	Replaced          bool    // replaced by another document
	Reference         *string // consecutive of the document it points to (notes)
	CreatedBy         string
	UserLabel         *string // name or e-mail of who issued it (tbl_inv_company_user)
	CashRegisterID    *int64
	RegisterName      *string
	Sign              int    // +1 adds to the sales, -1 subtracts
	Channel           string // origin: where it was made (#43)
	SourceSystem      string // origin: the system that sent it (#43)
	BrandID           *int64 // brand of the company (#44); nil = the company itself
	BrandName         string // its name when the document was made (#44)
}

const documentRowColumns = `
	d.issued_id, d.internal_number, d.document_type, d.electronic, d.category, d.purpose,
	d.branch_code, b.name, d.terminal_code, d.consecutive, d.issued_at, d.customer_id,
	d.receiver_id, d.receiver_name, d.sale_condition, d.payment_method, d.currency, d.exchange_rate::text,
	d.total_discount::text, d.total_net::text, d.total_tax::text, d.total_other_charges::text, d.total::text,
	d.hacienda_status, d.cancelled_by_id IS NOT NULL, d.replaced_by_id IS NOT NULL, ref.consecutive,
	d.created_by, NULLIF(btrim(COALESCE(NULLIF(btrim(u.display_name), ''), u.email, '')), ''),
	d.cash_register_id, r.name, ` + signSQL + `, d.channel, d.source_system,
	d.brand_id, COALESCE(d.parties->'brand'->>'name', '')`

const documentRowFrom = `
	FROM public.tbl_inv_issued_document d
	LEFT JOIN public.tbl_inv_branch b ON b.company_id = d.company_id AND b.branch_code = d.branch_code
	LEFT JOIN public.tbl_inv_cash_register r ON r.cash_register_id = d.cash_register_id
	LEFT JOIN public.tbl_inv_company_user u ON u.company_id = d.company_id AND u.user_id = d.created_by
	LEFT JOIN public.tbl_inv_issued_document ref ON ref.issued_id = d.reference_issued_id`

// SelectDocumentRows returns the documents of the filter (oldest first), at
// most limit + 1 rows so the caller can tell that there are more.
func SelectDocumentRows(exec dbmanager.Executor, companyID string, f ReportFilter, limit int) ([]DocumentRowS, error) {
	where, args := f.where(companyID)
	rows, err := exec.Query(`SELECT `+documentRowColumns+documentRowFrom+where+`
		ORDER BY d.issued_at, d.issued_id
		LIMIT `+fmt.Sprint(limit+1), args...)
	if err != nil {
		return nil, fmt.Errorf("failed to select the documents of the report: %w", err)
	}
	defer rows.Close()
	list := []DocumentRowS{}
	for rows.Next() {
		var d DocumentRowS
		if err := rows.Scan(&d.IssuedID, &d.InternalNumber, &d.DocumentType, &d.Electronic, &d.Category, &d.Purpose,
			&d.BranchCode, &d.BranchName, &d.TerminalCode, &d.Consecutive, &d.IssuedAt, &d.CustomerID,
			&d.ReceiverID, &d.ReceiverName, &d.SaleCondition, &d.PaymentMethod, &d.Currency, &d.ExchangeRate,
			&d.TotalDiscount, &d.TotalNet, &d.TotalTax, &d.TotalOtherCharges, &d.Total,
			&d.HaciendaStatus, &d.Cancelled, &d.Replaced, &d.Reference,
			&d.CreatedBy, &d.UserLabel, &d.CashRegisterID, &d.RegisterName, &d.Sign, &d.Channel, &d.SourceSystem,
			&d.BrandID, &d.BrandName); err != nil {
			return nil, fmt.Errorf("failed to read a document of the report: %w", err)
		}
		list = append(list, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read the documents of the report: %w", err)
	}
	return list, nil
}

// CountDocuments counts the documents of the filter.
func CountDocuments(exec dbmanager.Executor, companyID string, f ReportFilter) (int, error) {
	where, args := f.where(companyID)
	var count int
	if err := exec.QueryRow(`SELECT count(*) FROM public.tbl_inv_issued_document d`+where, args...).Scan(&count); err != nil {
		return 0, fmt.Errorf("failed to count the documents of the report: %w", err)
	}
	return count, nil
}

// PaymentRowS is one payment of a document of the report (document currency).
type PaymentRowS struct {
	IssuedID      int64
	PaymentMethod string
	Amount        string
}

// SelectPaymentRows returns the payments of the documents of the filter.
func SelectPaymentRows(exec dbmanager.Executor, companyID string, f ReportFilter) ([]PaymentRowS, error) {
	where, args := f.where(companyID)
	rows, err := exec.Query(`
		SELECT p.issued_id, p.payment_method, p.amount::text
		FROM public.tbl_inv_issued_payment p
		JOIN public.tbl_inv_issued_document d ON d.issued_id = p.issued_id`+where+`
		ORDER BY p.issued_id, p.payment_number`, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to select the payments of the report: %w", err)
	}
	defer rows.Close()
	list := []PaymentRowS{}
	for rows.Next() {
		var p PaymentRowS
		if err := rows.Scan(&p.IssuedID, &p.PaymentMethod, &p.Amount); err != nil {
			return nil, fmt.Errorf("failed to read a payment of the report: %w", err)
		}
		list = append(list, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read the payments of the report: %w", err)
	}
	return list, nil
}

// UserLabelS is a user of the company for the filters of the reports.
type UserLabelS struct {
	UserID string
	Label  string // name, else e-mail
	Active bool
}

// SelectUserLabels returns the users of the company (the local copy of
// invsys, also the inactive ones) and anyone else that issued documents.
func SelectUserLabels(exec dbmanager.Executor, companyID string) ([]UserLabelS, error) {
	rows, err := exec.Query(`
		SELECT u.user_id, COALESCE(NULLIF(btrim(u.display_name), ''), NULLIF(btrim(u.email), ''), ''), u.active
		FROM public.tbl_inv_company_user u
		WHERE u.company_id = $1
		UNION ALL
		SELECT DISTINCT d.created_by, '', false
		FROM public.tbl_inv_issued_document d
		WHERE d.company_id = $1
		  AND NOT EXISTS (SELECT 1 FROM public.tbl_inv_company_user u
		                  WHERE u.company_id = d.company_id AND u.user_id = d.created_by)
		LIMIT 2000`, strings.TrimSpace(companyID))
	if err != nil {
		return nil, fmt.Errorf("failed to select the users of the reports: %w", err)
	}
	defer rows.Close()
	list := []UserLabelS{}
	for rows.Next() {
		var u UserLabelS
		if err := rows.Scan(&u.UserID, &u.Label, &u.Active); err != nil {
			return nil, fmt.Errorf("failed to read a user of the reports: %w", err)
		}
		list = append(list, u)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read the users of the reports: %w", err)
	}
	return list, nil
}
