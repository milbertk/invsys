package blinvoiceissued

import (
	"encoding/json"
	"strings"
	"time"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
	"github.com/milbertk/invsys/dataBasesLedger/invoiceissued"
)

// The reference to another document (InformacionReferencia) (invsys #21).
// It is required for credit and debit notes and for the purchase invoice,
// and it is how a document cancels or replaces another one:
//
//	cancel (Cancellations)       credit note, code 01 (or 13 = material error),
//	                             for the full amount of the document
//	replace (material error)     new document, code 15
//	replace (rejected by Hacienda) new document, code 16, TipoDocIR 10
//
// The reason (Razon) is ALWAYS required: it explains why the document points
// to the other one.
//
// Since #23: a note has the customer and the currency of its document; a
// cancelled document, or one rejected by Hacienda, gets no more notes; a
// credit note is cancelled with a debit note (code 01 / 13); TipoDocIR 16 is
// only for a purchase invoice to a non-domiciled supplier (type 05).

// resolveReference checks the reference of a new document. annulment = the
// Cancellations screen (codes 01 / 13 allowed).
func (p *prepared) resolveReference(in *ReferenceInput, rule typeRule) error {
	return p.resolveReferenceFor(in, rule, false)
}

func (p *prepared) resolveReferenceFor(in *ReferenceInput, rule typeRule, annulment bool) error {
	if in == nil || (in.IssuedID == nil && strings.TrimSpace(in.Number) == "" && strings.TrimSpace(in.Reason) == "") {
		if rule.ReferenceNeeded {
			if p.Type == TypePurchase {
				return invalid("add the reference: the document of the supplier that supports this purchase")
			}
			return invalid("choose the document this note refers to")
		}
		return nil
	}

	code := strings.TrimSpace(in.Code)
	switch {
	case code == "":
		return invalid("choose the reference code")
	case (code == codeAnnul || code == codeAnnulMaterialError) && !annulment:
		return invalid("to cancel a whole document use Cancellations")
	case !annulment && !listHas(rule.ReferenceCodes, code):
		return invalid("reference code %s is not valid for this document", code)
	}
	ref := &referenceData{Code: code, Reason: strings.Join(strings.Fields(in.Reason), " ")}
	if n := len([]rune(ref.Reason)); n < 3 || n > 180 {
		return invalid("write the reason of the reference (3 to 180 characters)")
	}
	if code == "99" {
		ref.CodeOther = strings.Join(strings.Fields(in.CodeOther), " ")
		if n := len([]rune(ref.CodeOther)); n < 5 || n > 100 {
			return invalid("describe the reference code (5 to 100 characters)")
		}
	}

	if in.IssuedID != nil {
		if err := p.referenceToDocument(*in.IssuedID, ref); err != nil {
			return err
		}
	} else if err := p.typedReference(in, ref); err != nil {
		return err
	}
	p.Reference = ref
	p.Purpose = purposeOf(p.Type, code)
	return nil
}

// referenceToDocument points to a document of invsys.
func (p *prepared) referenceToDocument(issuedID int64, ref *referenceData) error {
	db, err := dbmanager.GetPostgresDB()
	if err != nil {
		return err
	}
	original, err := invoiceissued.SelectDocument(db, p.CompanyID, issuedID, false)
	if err != nil {
		return err
	}
	if original == nil {
		return invalid("the referenced document does not exist")
	}
	if original.Electronic != p.Electronic {
		return invalid("the referenced document is from another billing mode")
	}
	notes := p.Type == TypeCreditNote || p.Type == TypeDebitNote
	annul := ref.Code == codeAnnul || ref.Code == codeAnnulMaterialError
	originalName := documentName(original.DocumentType, original.Electronic) + " " + original.Consecutive
	switch {
	case notes && original.DocumentType == p.Type:
		return invalid("a note cannot point to another note of the same type")
	// A document rejected by Hacienda has no legal effect: it is replaced
	// (code 16), never corrected or cancelled with a note (#23).
	case notes && original.HaciendaStatus == invoiceissued.HaciendaRejected:
		return invalid("%s was rejected by Hacienda: it has no legal effect and cannot get notes (replace it with code 16)", originalName)
	case notes && !annul && original.CancelledByID != nil:
		return invalid("%s is cancelled: it cannot get more notes", originalName)
	case ref.Code == codeReplaceMaterial || ref.Code == codeReplaceRejected:
		if !sameFamily(original.DocumentType, p.Type) {
			return invalid("a %s cannot replace a %s", documentName(p.Type, p.Electronic), documentName(original.DocumentType, original.Electronic))
		}
		if original.ReplacedByID != nil {
			return ErrAlreadyReplaced
		}
		if ref.Code == codeReplaceRejected && original.HaciendaStatus != invoiceissued.HaciendaRejected {
			return invalid("code 16 is only for a document rejected by Hacienda; for a material error use code 15")
		}
	case ref.Code == codeAnnul || ref.Code == codeAnnulMaterialError:
		if original.CancelledByID != nil {
			return ErrAlreadyCancelled
		}
	}

	ref.Type = referenceTypeFor(original.DocumentType, p.Type, ref.Code, original.Category)
	ref.Number = original.Consecutive
	if original.DocumentKey != nil {
		ref.Number = *original.DocumentKey
	}
	ref.Date = original.IssuedAt
	if notes {
		p.Category = original.Category
	} else {
		p.Category = categoryFor(p.Type, nil, "")
	}

	// A note or a replacement without a chosen customer keeps the customer of
	// the original document.
	if p.Counterpart == nil {
		var parties partiesView
		if err := json.Unmarshal(original.Parties, &parties); err == nil && parties.Counterpart != nil {
			p.Counterpart = parties.Counterpart
			p.CustomerID = original.CustomerID
		}
	}
	p.Referenced = original
	return nil
}

// typedReference points to a document typed by the user (not in invsys).
func (p *prepared) typedReference(in *ReferenceInput, ref *referenceData) error {
	ref.Type = strings.TrimSpace(in.DocumentType)
	if ref.Code == codeReplaceRejected {
		ref.Type = referenceTypeRejected
	}
	if !listHas(referenceTypes, ref.Type) {
		return invalid("choose the type of the referenced document")
	}
	// v4.4: TipoDocIR 16 "Comprobante de Proveedor No Domiciliado" is only the
	// support of a purchase invoice to a supplier with identification type 05
	// (Extranjero No Domiciliado) (#23).
	if ref.Type == referenceTypeNonDomiciled &&
		(p.Type != TypePurchase || p.Counterpart == nil || p.Counterpart.IDType != "05") {
		return invalid("reference type 16 (document of a non-domiciled supplier) is only for a purchase invoice of a supplier with identification type 05")
	}
	if ref.Type == "99" {
		ref.TypeOther = strings.Join(strings.Fields(in.DocumentTypeOther), " ")
		if n := len([]rune(ref.TypeOther)); n < 5 || n > 100 {
			return invalid("describe the type of the referenced document (5 to 100 characters)")
		}
	}
	ref.Number = strings.TrimSpace(in.Number)
	if ref.Number == "" || len(ref.Number) > 50 {
		return invalid("write the number or key of the referenced document (up to 50 characters)")
	}
	date, err := parseReferenceDate(in.IssueDate)
	if err != nil {
		return err
	}
	if date.After(p.Now) {
		return invalid("the date of the referenced document cannot be in the future")
	}
	ref.Date = date
	p.Category = categoryFor(p.Type, nil, ref.Type)
	return nil
}

// parseReferenceDate reads YYYY-MM-DD (Costa Rica) or a full date and time.
func parseReferenceDate(value string) (time.Time, error) {
	value = strings.TrimSpace(value)
	if datePattern.MatchString(value) {
		if t, err := time.ParseInLocation("2006-01-02", value, costaRica); err == nil {
			return t, nil
		}
	}
	if t, err := time.Parse(time.RFC3339, value); err == nil {
		return t, nil
	}
	return time.Time{}, invalid("write the date of the referenced document")
}

// sameCustomerAsReferenced: a note has the customer of the document it
// points to (#23). A replacement may change it (the error may be the customer).
func (p *prepared) sameCustomerAsReferenced() error {
	original := p.Referenced
	if original == nil || (p.Type != TypeCreditNote && p.Type != TypeDebitNote) {
		return nil
	}
	if original.ReceiverID == nil || strings.TrimSpace(*original.ReceiverID) == "" || p.Counterpart == nil {
		return nil
	}
	if strings.TrimSpace(p.Counterpart.ID) != strings.TrimSpace(*original.ReceiverID) {
		return invalid("a note has the customer of its document (%s)", trimPtr(original.ReceiverName))
	}
	return nil
}

// sameFamily: a document can replace one of the same family (pure, tested):
// sale (FE 01 / TE 04), export (09), purchase (08), internal invoice (IN).
func sameFamily(original, replacement string) bool {
	family := func(t string) string {
		if t == TypeInvoice || t == TypeTicket {
			return "SALE"
		}
		return t
	}
	return family(original) == family(replacement)
}
