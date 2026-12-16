package blinvoiceissued

import (
	"fmt"
	"strings"

	"github.com/milbertk/invsys/bussunessLedger/blinvoicecustomer"
	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
	"github.com/milbertk/invsys/dataBasesLedger/invoicecustomer"
)

// Exonerations on a document (invsys #41, 2026-12-07).
//
// The invoice chooses one exoneration document of its customer
// (exonerationId, Customers -> Exonerations). Every line with VAT (rate > 0)
// then carries the Exoneracion of Hacienda v4.4: its TarifaExonerada is the
// rate of the document, at most the rate of the line, and
//
//	MontoExoneracion = BaseImponible x TarifaExonerada / 100
//	ImpuestoNeto     = Impuesto - MontoExoneracion
//
// Lines without VAT are not touched. The exoneration must be active, already
// issued and not expired on the day of the document. A credit note linked to
// the lines of a document keeps the exoneration of each line (bBalance.go);
// a cancellation copies the lines with their exoneration.
//
// Electronic invoices (01), tickets (04) and notes (02, 03) with a customer.
// Not for purchase invoices (08) nor export invoices (09).

var exonerationTypes = map[string]bool{TypeInvoice: true, TypeTicket: true, TypeDebitNote: true, TypeCreditNote: true}

// exonerationOf turns a customer exoneration into the data of a line (pure).
func exonerationOf(e invoicecustomer.CustomerExonerationS) (*exonerationData, error) {
	rate, err := Number(e.ExoneratedRate).units(rateDecimals)
	if err != nil || rate <= 0 {
		return nil, fmt.Errorf("the exonerated rate %q is not valid", e.ExoneratedRate)
	}
	return &exonerationData{
		DocumentType: e.DocumentType, DocumentTypeOther: trimPtr(e.DocumentTypeOther), Number: e.DocumentNumber,
		Article: e.Article, Clause: e.Clause, Institution: e.Institution, InstitutionOther: trimPtr(e.InstitutionOther),
		IssuedAt: e.IssuedAt, Rate: rate,
	}, nil
}

// applyExoneration gives the exoneration to the lines with VAT that do not
// have one (pure, tested). It returns how many lines got it.
func applyExoneration(lines []lineData, exo *exonerationData) int {
	applied := 0
	for i := range lines {
		if lines[i].Exo != nil || ivaRates[lines[i].RateCode] <= 0 {
			continue
		}
		copy := *exo
		lines[i].Exo = &copy
		applied++
	}
	return applied
}

// setExoneration checks the exoneration chosen on the document and applies
// it to the lines (after setLines).
func (p *prepared) setExoneration(exonerationID *int64) error {
	if exonerationID == nil || *exonerationID <= 0 {
		if p.Referenced != nil && p.Referenced.ExonerationID != nil {
			for _, line := range p.Lines {
				if line.Exo != nil { // a credit note of exonerated lines
					id := *p.Referenced.ExonerationID
					p.ExonerationID = &id
					break
				}
			}
		}
		return nil
	}
	if !p.Electronic || !exonerationTypes[p.Type] {
		return invalid("an exoneration can only be used on electronic invoices, tickets and notes")
	}
	if p.CustomerID == nil {
		return invalid("choose the customer of the exoneration first")
	}
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return err
	}
	e, err := invoicecustomer.SelectExoneration(db, p.CompanyID, *exonerationID)
	if err != nil {
		return err
	}
	if e == nil || e.CustomerID != *p.CustomerID {
		return invalid("the exoneration does not belong to the customer of the document")
	}
	if !blinvoicecustomer.ExonerationUsable(*e, p.Now) {
		return invalid("the exoneration %s is inactive, expired or not issued yet (Customers -> Exonerations)", strings.TrimSpace(e.DocumentNumber))
	}
	exo, err := exonerationOf(*e)
	if err != nil {
		return err
	}
	if applyExoneration(p.Lines, exo) == 0 {
		p.Warnings = append(p.Warnings, "No line has VAT: the exoneration was not used.")
		return nil
	}
	id := e.ExonerationID
	p.ExonerationID = &id
	return nil
}
