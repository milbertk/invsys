package blinvoiceissued

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"

	"github.com/milbertk/invsys/bussunessLedger/blinvoicecompany"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicecustomer"
	"github.com/milbertk/invsys/bussunessLedger/blinvoiceproduct"
	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
	"github.com/milbertk/invsys/dataBasesLedger/invoiceissued"
)

// Documents from other systems (invsys #29, 2026-12-06).
//
// A document does not need a customer or a product saved in invsys: other
// systems (the public API, Service Hub, the restaurants) send the customer
// with the document ("receiver") and lines without productId. The document
// keeps its own copy of both. Instead of the catalog, the data is checked by
// its content:
//   - receiver: the same rules as Customers (ID by type, name, e-mail,
//     phone, address, activity); "saveCustomer" also saves it in Customers;
//   - lines of an electronic document: the CABYS code must exist in
//     Hacienda's catalog (blinvoiceproduct.CheckCabysCodes); goods or service
//     comes from the CABYS (sections 0-4 goods, 5-9 services); a VAT rate
//     different from the catalog's is a warning, not an error;
//   - "source" + "externalId": the system and its ID of the sale; the same
//     sale is invoiced only once (409 with the first document).

// sourcePattern: the system that sends the document (INVSYS = the screens).
var sourcePattern = regexp.MustCompile(`^[A-Z][A-Z0-9_]{1,29}$`)

const maxExternalID = 100

// DuplicateExternalError: the company already has a document of that system
// with that external ID (the handler answers 409 with this document).
type DuplicateExternalError struct {
	IssuedID       int64   `json:"issuedId"`
	InternalNumber int64   `json:"internalNumber"`
	DocumentType   string  `json:"documentType"`
	Consecutive    string  `json:"consecutive"`
	DocumentKey    *string `json:"key"`
	HaciendaStatus string  `json:"haciendaStatus"`
	SourceSystem   string  `json:"sourceSystem"`
	ExternalID     string  `json:"externalId"`
}

func (e *DuplicateExternalError) Error() string {
	return fmt.Sprintf("this sale of %s (%s) was already invoiced: document %s", e.SourceSystem, e.ExternalID, e.Consecutive)
}

func (e *DuplicateExternalError) Unwrap() error { return ErrDuplicateExternal }

func duplicateOf(doc *invoiceissued.IssuedDocumentS) *DuplicateExternalError {
	external := ""
	if doc.ExternalID != nil {
		external = *doc.ExternalID
	}
	return &DuplicateExternalError{
		IssuedID: doc.IssuedID, InternalNumber: doc.InternalNumber, DocumentType: doc.DocumentType,
		Consecutive: doc.Consecutive, DocumentKey: doc.DocumentKey, HaciendaStatus: doc.HaciendaStatus,
		SourceSystem: doc.SourceSystem, ExternalID: external,
	}
}

// FromOtherSystem: the source is another system, not the screens of Aleph
// Invoicing nor its import (pure, tested; #43).
func FromOtherSystem(source string) bool {
	source = strings.ToUpper(strings.TrimSpace(source))
	return invoiceissued.ChannelOf(source, "") == invoiceissued.ChannelExternal && sourcePattern.MatchString(source)
}

// normalizeSource checks source + externalId (pure, tested).
func normalizeSource(source, externalID string) (string, string, error) {
	source = strings.ToUpper(strings.TrimSpace(source))
	externalID = strings.TrimSpace(externalID)
	if source == "" {
		source = invoiceissued.SourceInvsys
	}
	if !sourcePattern.MatchString(source) {
		return "", "", invalid("source: 2 to 30 capital letters, digits or _ (for example API or SERVICE_HUB)")
	}
	if externalID == "" {
		return source, "", nil
	}
	if source == invoiceissued.SourceInvsys {
		return "", "", invalid("externalId needs the source: the system that sends the document (for example API or SERVICE_HUB)")
	}
	if n := len([]rune(externalID)); n > maxExternalID || hasControl(externalID) {
		return "", "", invalid("externalId: up to %d characters", maxExternalID)
	}
	return source, externalID, nil
}

func hasControl(value string) bool {
	for _, r := range value {
		if r < 32 || r == 127 {
			return true
		}
	}
	return false
}

// setSource checks the source and stops a sale already invoiced.
func (p *prepared) setSource(input IssueInput) error {
	source, external, err := normalizeSource(input.Source, input.ExternalID)
	if err != nil {
		return err
	}
	p.SourceSystem, p.ExternalID = source, external
	if external == "" {
		return nil
	}
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return fmt.Errorf("database connection error: %w", err)
	}
	doc, err := invoiceissued.SelectByExternalID(db, p.CompanyID, source, external)
	if err != nil {
		return err
	}
	if doc != nil {
		return duplicateOf(doc)
	}
	return nil
}

// duplicateAfterSave: a document with the same external ID was saved at the
// same moment (the unique index stopped this one).
func (p *prepared) duplicateAfterSave() error {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return ErrDuplicateExternal
	}
	doc, err := invoiceissued.SelectByExternalID(db, p.CompanyID, p.SourceSystem, p.ExternalID)
	if err != nil || doc == nil {
		return ErrDuplicateExternal
	}
	return duplicateOf(doc)
}

// setInlineReceiver uses the customer sent with the document ("receiver").
func (p *prepared) setInlineReceiver(input IssueInput) error {
	if input.Receiver == nil {
		if input.SaveCustomer {
			return invalid("saveCustomer needs the receiver")
		}
		return nil
	}
	if input.CustomerID != nil {
		return invalid("send customerId (a saved customer) or receiver (the customer data), not both")
	}
	mode := blinvoicecompany.BillingModeNoElectronic
	if p.Electronic {
		mode = blinvoicecompany.BillingModeHacienda
	}
	receiver, err := blinvoicecustomer.NormalizeCustomer(*input.Receiver, mode)
	if err != nil {
		return invalid("receiver: %s", strings.TrimPrefix(err.Error(), "invalid customer: "))
	}
	p.Counterpart = partyFromCustomer(receiver)
	p.InlineReceiver = true
	if input.SaveCustomer {
		if receiver.IdentificationNumber == nil {
			return invalid("receiver: saving the customer needs its ID")
		}
		p.receiverToSave = receiver
	}
	return nil
}

// warn adds a warning for the answer (the document is saved anyway).
func (p *prepared) warn(format string, args ...any) {
	p.Warnings = append(p.Warnings, fmt.Sprintf(format, args...))
}

// checkCabys checks the CABYS codes of the lines of an electronic document
// with Hacienda's catalog and takes goods / services from them.
func (p *prepared) checkCabys() error {
	if !p.Electronic {
		return nil
	}
	codes := make([]string, 0, len(p.Lines))
	for _, line := range p.Lines {
		if line.SourceLine == nil { // a credited line keeps the data of its document
			codes = append(codes, line.Cabys)
		}
	}
	checks, err := blinvoiceproduct.CheckCabysCodes(codes)
	if err != nil {
		return err
	}
	var unverified []string
	for i := range p.Lines {
		line := &p.Lines[i]
		if line.SourceLine != nil {
			continue
		}
		label := lineLabel(i)
		check, ok := checks[line.Cabys]
		if !ok {
			continue
		}
		if check.Status == blinvoiceproduct.CabysNotFound {
			return invalid("%s: the CABYS code %s is not in Hacienda's catalog (search it with \"Search CABYS\")", label, line.Cabys)
		}
		service := blinvoiceproduct.IsServiceCabys(line.Cabys)
		if line.ProductID != nil && line.IsService != service {
			p.warn("%s: the product %s is saved as %s, but its CABYS code is %s; the document uses the CABYS code",
				label, line.Code, goodsOrService(line.IsService), goodsOrService(service))
		} else if line.ProductID == nil && !service && serviceUnits[line.Unit] {
			p.warn("%s: the unit %s is for services, but the CABYS code %s is for goods", label, line.Unit, line.Cabys)
		}
		line.IsService = service
		if check.Status == blinvoiceproduct.CabysUnverified {
			unverified = append(unverified, line.Cabys)
			continue
		}
		if check.TaxRate != nil {
			catalog := int64(math.Round(*check.TaxRate * 100))
			if typed, ok := ivaRates[line.RateCode]; ok && typed != catalog {
				p.warn("%s: VAT %s %%, but Hacienda's catalog has %s %% for the CABYS code %s; check the rate",
					label, rateText(typed), rateText(catalog), line.Cabys)
			}
		}
	}
	if len(unverified) > 0 {
		sort.Strings(unverified)
		p.warn("the CABYS codes %s could not be checked now (Hacienda's catalog did not answer); Hacienda checks them when the document is sent",
			strings.Join(dedupe(unverified), ", "))
	}
	return nil
}

func goodsOrService(service bool) string {
	if service {
		return "a service"
	}
	return "goods"
}

func dedupe(values []string) []string {
	out := values[:0]
	for i, v := range values {
		if i == 0 || v != values[i-1] {
			out = append(out, v)
		}
	}
	return out
}
