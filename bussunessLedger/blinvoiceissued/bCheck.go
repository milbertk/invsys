package blinvoiceissued

import (
	"time"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
	"github.com/milbertk/invsys/dataBasesLedger/invoiceissued"
)

// Check a document without saving it (invsys #30, 2026-12-06): the import of
// invoices from Excel / CSV checks every row with the same rules as a save
// (customer, lines, CABYS, VAT, conditions, payments) and shows the total and
// the warnings before anything is issued. The plan limit is not checked per
// document: BCheckImport asks DocumentsLeft once.

// CheckView is the answer for one document checked without saving it.
type CheckView struct {
	DocumentType   string                `json:"documentType"`
	Electronic     bool                  `json:"electronic"`
	CustomerID     *int64                `json:"customerId"`     // the saved customer it uses
	InlineReceiver bool                  `json:"inlineReceiver"` // the customer data of the file
	SaveCustomer   bool                  `json:"saveCustomer"`   // the customer will be saved in Customers
	ReceiverName   string                `json:"receiverName,omitempty"`
	ReceiverIDType string                `json:"receiverIdType,omitempty"`
	ReceiverID     string                `json:"receiverId,omitempty"`
	Currency       string                `json:"currency"`
	TotalNet       invoiceissued.Decimal `json:"totalNet"`
	TotalTax       invoiceissued.Decimal `json:"totalTax"`
	Total          invoiceissued.Decimal `json:"total"`
	Lines          int                   `json:"lines"`
	Warnings       []string              `json:"warnings"`
}

// BValidateDocument checks a new document exactly like BIssueDocument, without
// numbers, XML or save. A sale already invoiced returns DuplicateExternalError.
func BValidateDocument(companyID string, user Issuer, input IssueInput) (*CheckView, error) {
	p, err := prepareDocument(companyID, user, input)
	if err != nil {
		return nil, err
	}
	_, _, totals, err := calculate(p.Lines, p.Charges)
	if err != nil {
		return nil, err
	}
	if _, err := p.finalPayments(totals.Total); err != nil {
		return nil, err
	}
	view := &CheckView{
		DocumentType:   p.Type,
		Electronic:     p.Electronic,
		CustomerID:     p.CustomerID,
		InlineReceiver: p.InlineReceiver,
		SaveCustomer:   p.receiverToSave != nil,
		Currency:       p.Currency,
		TotalNet:       invoiceissued.Decimal(money(totals.Net)),
		TotalTax:       invoiceissued.Decimal(money(totals.Tax)),
		Total:          invoiceissued.Decimal(money(totals.Total)),
		Lines:          len(p.Lines),
		Warnings:       append([]string{}, p.Warnings...),
	}
	if c := p.Counterpart; c != nil {
		view.ReceiverName, view.ReceiverIDType, view.ReceiverID = c.Name, c.IDType, c.ID
	}
	return view, nil
}

// DocumentsLeft returns how many documents the company can still issue in
// this period of its plan (nil = no limit), or ErrNoActivePlan (#30).
func DocumentsLeft(companyID string) (*int64, error) {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, err
	}
	return documentsLeft(db, companyID, time.Now())
}
