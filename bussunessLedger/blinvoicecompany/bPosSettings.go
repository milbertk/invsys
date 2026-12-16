package blinvoicecompany

import (
	"fmt"
	"strings"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
	"github.com/milbertk/invsys/dataBasesLedger/invoicecompany"
)

// Point of sale settings of the company (invsys #28, 2026-12-05):
// what the point of sale does after a sale.
//   PRINT_80MM  print the ticket on an 80 mm printer (the browser prints it)
//   PDF_EMAIL   no printer: the screen shows the PDF; the customer gets the
//               e-mail when Hacienda accepts an electronic document
// Read by any member (the point of sale needs it); saved by OWNER / MANAGER.

// PosSettingsView is the answer of GET / PUT .../invoicing/pos-settings.
type PosSettingsView struct {
	TicketOutput string `json:"ticketOutput"` // PRINT_80MM | PDF_EMAIL
}

// PosSettingsInput is the body of PUT .../invoicing/pos-settings.
type PosSettingsInput struct {
	TicketOutput string `json:"ticketOutput"`
}

// NormalizeTicketOutput checks the ticket output (pure, tested).
func NormalizeTicketOutput(value string) (string, error) {
	output := strings.ToUpper(strings.TrimSpace(value))
	switch output {
	case invoicecompany.PosTicketPrint80mm, invoicecompany.PosTicketPDFEmail:
		return output, nil
	}
	return "", fmt.Errorf("invalid ticketOutput: use %s or %s", invoicecompany.PosTicketPrint80mm, invoicecompany.PosTicketPDFEmail)
}

// BGetPosSettings returns the point of sale settings of the company.
func BGetPosSettings(companyID string) (*PosSettingsView, error) {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, fmt.Errorf("database connection error: %w", err)
	}
	output, found, err := invoicecompany.SelectPosTicketOutput(db, companyID)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, ErrNoInvoicingSetup
	}
	return &PosSettingsView{TicketOutput: output}, nil
}

// BSavePosSettings saves the point of sale settings of the company.
func BSavePosSettings(companyID string, input PosSettingsInput) (*PosSettingsView, error) {
	output, err := NormalizeTicketOutput(input.TicketOutput)
	if err != nil {
		return nil, err
	}
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return nil, fmt.Errorf("database connection error: %w", err)
	}
	saved, err := invoicecompany.UpdatePosTicketOutput(db, companyID, output)
	if err != nil {
		return nil, err
	}
	if !saved {
		return nil, ErrNoInvoicingSetup
	}
	return &PosSettingsView{TicketOutput: output}, nil
}
