package blinvoiceissued

import "strings"

// Document types and their rules (invsys #21). Checked against the official
// Hacienda v4.4 XSD files (revision of April 2026).

// Document types (tbl_inv_issued_document.document_type).
const (
	TypeInvoice    = "01" // Factura electrónica
	TypeDebitNote  = "02" // Nota de débito electrónica (also internal)
	TypeCreditNote = "03" // Nota de crédito electrónica (also internal)
	TypeTicket     = "04" // Tiquete electrónico
	TypePurchase   = "08" // Factura electrónica de compra
	TypeExport     = "09" // Factura electrónica de exportación
	TypeInternal   = "IN" // internal invoice (company without electronic invoice)
)

// Categories (tbl_inv_issued_document.category): the base of a note.
const (
	CategorySale     = "SALE"
	CategoryExport   = "EXPORT"
	CategoryPurchase = "PURCHASE"
)

// Billing modes (same values as blinvoicecompany).
const (
	modeHacienda     = "HACIENDA"
	modeNoElectronic = "NO_ELECTRONIC"
)

// typeRule describes one document type.
type typeRule struct {
	NameEs          string // name on the PDF
	Option          string // invsys option (permission) to issue it
	Root            string // XML root element (electronic)
	Namespace       string // XML namespace (electronic)
	ReceiverNeeded  bool   // a customer (or supplier) is required
	ReferenceNeeded bool   // InformacionReferencia required
	ReferenceCodes  string // codes the form can use (01 / 13 only through Cancellations)
	SaleConditions  string // CondicionVenta of its XSD
}

const namespaceBase = "https://cdn.comprobanteselectronicos.go.cr/xml-schemas/v4.4/"

const (
	conditionsInvoice = "01 02 03 04 05 06 07 08 10 12 13 14 15 99"
	conditionsOther   = "01 02 03 04 05 06 07 08 10 13 14 15 99"
	conditionsNotes   = "01 02 03 04 05 06 07 08 09 10 11 12 13 14 15 99"
)

var typeRules = map[string]typeRule{
	TypeInvoice: {
		NameEs: "Factura electrónica", Option: "INV_INVOICES_ACCESS",
		Root: "FacturaElectronica", Namespace: namespaceBase + "facturaElectronica",
		ReceiverNeeded: true, ReferenceCodes: "04 05 15 16 99", SaleConditions: conditionsInvoice,
	},
	TypeTicket: {
		NameEs: "Tiquete electrónico", Option: "INV_INVOICES_ACCESS",
		Root: "TiqueteElectronico", Namespace: namespaceBase + "tiqueteElectronico",
		ReferenceCodes: "04 05 15 16 99", SaleConditions: conditionsOther,
	},
	TypeCreditNote: {
		NameEs: "Nota de crédito electrónica", Option: "INV_CREDIT_NOTES_ACCESS",
		Root: "NotaCreditoElectronica", Namespace: namespaceBase + "notaCreditoElectronica",
		// 12 (credit for a later exoneration) comes back with the exonerations (#23).
		ReferenceNeeded: true, ReferenceCodes: "02 04 06 09 14 99", SaleConditions: conditionsNotes,
	},
	TypeDebitNote: {
		NameEs: "Nota de débito electrónica", Option: "INV_DEBIT_NOTES_ACCESS",
		Root: "NotaDebitoElectronica", Namespace: namespaceBase + "notaDebitoElectronica",
		ReferenceNeeded: true, ReferenceCodes: "02 04 10 14 99", SaleConditions: conditionsNotes,
	},
	TypePurchase: {
		NameEs: "Factura electrónica de compra", Option: "INV_PURCHASE_INVOICES_ACCESS",
		Root: "FacturaElectronicaCompra", Namespace: namespaceBase + "facturaElectronicaCompra",
		ReceiverNeeded: true, ReferenceNeeded: true, ReferenceCodes: "04 15 16 99", SaleConditions: conditionsOther,
	},
	TypeExport: {
		NameEs: "Factura electrónica de exportación", Option: "INV_EXPORT_INVOICES_ACCESS",
		Root: "FacturaElectronicaExportacion", Namespace: namespaceBase + "facturaElectronicaExportacion",
		ReceiverNeeded: true, ReferenceCodes: "04 05 15 16 99", SaleConditions: conditionsOther,
	},
	TypeInternal: {
		NameEs: "Factura", Option: "INV_INVOICES_ACCESS",
		ReferenceCodes: "04 15 99", SaleConditions: conditionsInvoice,
	},
}

// internal notes: the same rules, without XML.
var internalNoteNames = map[string]string{
	TypeCreditNote: "Nota de crédito",
	TypeDebitNote:  "Nota de débito",
}

// CancelOption: option of the Cancellations screen.
const CancelOption = "INV_CANCELLATIONS_ACCESS"

// IssueOptions: the options that issue documents (any of them can search the
// documents to reference).
var IssueOptions = []string{
	"INV_INVOICES_ACCESS", "INV_CREDIT_NOTES_ACCESS", "INV_DEBIT_NOTES_ACCESS",
	"INV_PURCHASE_INVOICES_ACCESS", "INV_EXPORT_INVOICES_ACCESS", CancelOption,
}

// OptionFor returns the option that issues that type ("" = unknown type).
func OptionFor(documentType string) string {
	return typeRules[NormalizeType(documentType)].Option
}

// NormalizeType: upper case, no spaces.
func NormalizeType(documentType string) string {
	return strings.ToUpper(strings.TrimSpace(documentType))
}

// typeAllowed: the types of each billing mode (pure, tested).
//
//	HACIENDA       01 02 03 04 08 09 (electronic)
//	NO_ELECTRONIC  IN 02 03          (internal, never sent to Hacienda)
func typeAllowed(mode, documentType string) bool {
	switch mode {
	case modeHacienda:
		return strings.Contains(" 01 02 03 04 08 09 ", " "+documentType+" ")
	case modeNoElectronic:
		return strings.Contains(" IN 02 03 ", " "+documentType+" ")
	}
	return false
}

// documentName: the name of a document for the PDF and the history.
func documentName(documentType string, electronic bool) string {
	if !electronic {
		if name, ok := internalNoteNames[documentType]; ok {
			return name
		}
	}
	if rule, ok := typeRules[documentType]; ok {
		return rule.NameEs
	}
	return documentType
}

// consecutiveType: the 2 digits of the type inside the consecutive number
// (internal invoice = 00) and the sequence used (internal notes have their
// own sequences: IN02 / IN03).
func consecutiveType(documentType string, electronic bool) (digits, sequence string) {
	switch {
	case documentType == TypeInternal:
		return "00", "IN"
	case !electronic:
		return documentType, "IN" + documentType
	}
	return documentType, documentType
}

// listHas: the code is in a list of codes separated by spaces.
func listHas(list, code string) bool {
	code = strings.TrimSpace(code)
	return code != "" && strings.Contains(" "+list+" ", " "+code+" ")
}

// creditConditions need PlazoCredito (02 Crédito, 10 Venta a crédito hasta 90 días).
func creditCondition(code string) bool {
	return code == "02" || code == "10"
}

// Payment methods (TipoMedioPago v4.4): 01 efectivo, 02 tarjeta, 03 cheque,
// 04 transferencia, 05 recaudado por terceros, 06 SINPE Móvil, 07 plataforma
// digital, 99 otros.
const paymentMethods = "01 02 03 04 05 06 07 99"

// Reference document types (TipoDocIR v4.4).
const referenceTypes = "01 02 03 04 05 06 07 08 09 10 11 12 13 14 15 16 17 18 19 20 99"

// Reference codes (Codigo v4.4): 01 anula, 02 corrige texto, 04 referencia a
// otro documento, 05 sustituye provisional por contingencia, 06 devolución de
// mercancía, 07 sustituye comprobante electrónico, 08 endosada, 09 NC
// financiera, 10 ND financiera, 11 proveedor no domiciliado, 12 crédito por
// exoneración posterior, 13 anula por error material, 14 corrige monto por
// error material, 15 sustituye por error material, 16 sustituye comprobante
// rechazado, 99 otros.
const (
	codeAnnul              = "01"
	codeAnnulMaterialError = "13"
	codeReplaceMaterial    = "15"
	codeReplaceRejected    = "16"
	referenceTypeRejected  = "10" // TipoDocIR: comprobante rechazado por Hacienda
	// TipoDocIR 16: comprobante de proveedor no domiciliado (only purchase
	// invoices to a supplier of identification type 05, #23).
	referenceTypeNonDomiciled = "16"
)

// purposeOf: what a reference code means for the new document (pure, tested).
func purposeOf(documentType, code string) string {
	switch {
	// A credit note cancels a document; a debit note cancels a credit note (#23).
	case (documentType == TypeCreditNote || documentType == TypeDebitNote) && (code == codeAnnul || code == codeAnnulMaterialError):
		return "ANNULMENT"
	case (code == codeReplaceMaterial || code == codeReplaceRejected) && documentType != TypeCreditNote && documentType != TypeDebitNote:
		return "REPLACEMENT"
	}
	return "NORMAL"
}

// referenceTypeFor returns the TipoDocIR of a document of invsys referenced by
// a new document (pure, tested):
//
//	code 16 (replaces a rejected document)  -> 10
//	FE 01 / ND 02 / NC 03 / TE 04            -> the same code
//	(notes of a purchase invoice: 17 NC, 18 ND)
//	FEC 08: NC -> 17, ND -> 18, replacement -> 15
//	FEE 09: replacement -> 12, others -> 19
//	internal invoice                          -> 99 (not written in an XML)
func referenceTypeFor(original, newType, code, originalCategory string) string {
	if code == codeReplaceRejected {
		return referenceTypeRejected
	}
	switch original {
	case TypePurchase:
		switch {
		case code == codeReplaceMaterial:
			return "15"
		case newType == TypeDebitNote:
			return "18"
		}
		return "17"
	case TypeExport:
		if code == codeReplaceMaterial {
			return "12"
		}
		return "19"
	case TypeCreditNote:
		if originalCategory == CategoryPurchase {
			return "17"
		}
		return TypeCreditNote
	case TypeDebitNote:
		if originalCategory == CategoryPurchase {
			return "18"
		}
		return TypeDebitNote
	case TypeInvoice, TypeTicket:
		return original
	}
	return "99"
}

// categoryFor: the category of a new document. Notes take the category of
// the document they point to; a typed reference decides by its TipoDocIR.
func categoryFor(documentType string, referenced *string, typedReference string) string {
	switch documentType {
	case TypeExport:
		return CategoryExport
	case TypePurchase:
		return CategoryPurchase
	case TypeCreditNote, TypeDebitNote:
		if referenced != nil {
			return *referenced
		}
		switch typedReference {
		case "15", "17", "18":
			return CategoryPurchase
		case "12", "19":
			return CategoryExport
		}
	}
	return CategorySale
}

// serviceUnits: units of measure of services (lines without a product of the
// catalog). Sp servicios profesionales, Spe personales, St técnicos, Os otro
// tipo de servicio, Al / Alc alquiler, Cm comisiones, I intereses, h hora.
var serviceUnits = map[string]bool{"Sp": true, "Spe": true, "St": true, "Os": true, "Al": true, "Alc": true, "Cm": true, "I": true, "h": true}
