package blinvoiceissued

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"strings"
	"time"

	"github.com/milbertk/invsys/bussunessLedger/blinvoicebrand"
)

// The v4.4 XML of an electronic document (invsys #21). Element names and
// order follow the official Hacienda XSD files (revision of April 2026,
// mandatory from 2026-11-01). The XML is NOT signed yet: the signature
// (XAdES-EPES with the .p12 of the company) is added when it is sent (#24).
//
// Differences by type that matter here:
//
//	FE 01   Receptor required; CodigoActividadReceptor optional.
//	TE 04   Receptor optional; no CodigoActividadReceptor.
//	NC 03 / ND 02  InformacionReferencia required; Emisor Ubicacion/email optional.
//	FEC 08  Emisor = the SUPPLIER, Receptor = the company (key, consecutive and
//	        signature are the company's); CodigoActividadReceptor required;
//	        InformacionReferencia required; no ImpuestoAsumidoEmisorFabrica.
//	FEE 09  no CodigoActividadReceptor, no Receptor Ubicacion, no
//	        BaseImponible / ImpuestoNeto in the lines, no exonerated / non-subject totals.

// party is the issuer or the receiver as written in the XML.
type party struct {
	Name           string   `json:"name"`
	IDType         string   `json:"identificationType,omitempty"`
	ID             string   `json:"identification,omitempty"`
	CommercialName string   `json:"commercialName,omitempty"`
	Province       string   `json:"province,omitempty"`
	Canton         string   `json:"canton,omitempty"`
	District       string   `json:"district,omitempty"`
	Neighborhood   string   `json:"neighborhood,omitempty"`
	OtherAddress   string   `json:"otherAddress,omitempty"`
	ForeignAddress string   `json:"foreignAddress,omitempty"`
	PhoneCountry   string   `json:"phoneCountryCode,omitempty"`
	Phone          string   `json:"phone,omitempty"`
	Emails         []string `json:"emails,omitempty"`
	Activity       string   `json:"activityCode,omitempty"`
}

// hasAddress: the party has a complete Costa Rica address (Ubicacion).
func (p party) hasAddress() bool {
	return p.Province != "" && p.Canton != "" && p.District != "" && len([]rune(p.OtherAddress)) >= 5
}

// partiesView is saved with the document (column parties): the company and
// the customer / supplier exactly as they were when the document was made.
type partiesView struct {
	Company     party  `json:"company"`
	Counterpart *party `json:"counterpart"` // customer (supplier in a purchase invoice)
	// Brand: the brand of the company (#44): its name is the company's
	// CommercialName above; its e-mail, phone and logo are used by the PDF,
	// the ticket and the e-mail. nil = the company itself.
	Brand *blinvoicebrand.Snapshot `json:"brand,omitempty"`
}

// referenceData is the InformacionReferencia.
type referenceData struct {
	Type      string // TipoDocIR
	TypeOther string // TipoDocRefOTRO (99)
	Number    string // key or consecutive
	Date      time.Time
	Code      string
	CodeOther string // CodigoReferenciaOTRO (99)
	Reason    string
}

// docData is everything the XML needs.
type docData struct {
	Type               string
	Category           string
	Key                string
	Consecutive        string
	IssuedAt           time.Time
	ProviderID         string // ProveedorSistemas
	Parties            partiesView
	SaleCondition      string
	SaleConditionOther string
	CreditDays         *int
	PaymentMethod      string // used only when Payments is empty (one MedioPago for the total)
	PaymentMethodOther string
	Payments           []paymentData // #27: one MedioPago each, with its amount
	Currency           string
	ExchangeRate       int64 // 0.00001
	Lines              []calcLine
	Charges            []chargeData
	Summary            summary
	Reference          *referenceData
	Notes              string
}

// xmlWriter writes elements in order (the XSD order matters).
type xmlWriter struct {
	buf   bytes.Buffer
	depth int
}

func (w *xmlWriter) open(name string) {
	w.indent()
	w.buf.WriteString("<" + name + ">\n")
	w.depth++
}

func (w *xmlWriter) close(name string) {
	w.depth--
	w.indent()
	w.buf.WriteString("</" + name + ">\n")
}

// leaf writes <name>value</name>; empty values are skipped (optional elements).
func (w *xmlWriter) leaf(name, value string) {
	if value == "" {
		return
	}
	w.indent()
	w.buf.WriteString("<" + name + ">")
	_ = xml.EscapeText(&w.buf, []byte(value))
	w.buf.WriteString("</" + name + ">\n")
}

func (w *xmlWriter) indent() {
	w.buf.WriteString(strings.Repeat("  ", w.depth))
}

// buildXML returns the XML of an electronic document (not signed).
func buildXML(d docData) ([]byte, error) {
	rule, ok := typeRules[d.Type]
	if !ok || rule.Root == "" {
		return nil, fmt.Errorf("no XML for document type %q", d.Type)
	}
	purchaseSide := d.Category == CategoryPurchase // Emisor = supplier
	issuer, receiver := d.Parties.Company, d.Parties.Counterpart
	if purchaseSide {
		if receiver == nil {
			return nil, invalid("choose the supplier")
		}
		company := d.Parties.Company
		issuer, receiver = *receiver, &company
	}

	w := &xmlWriter{}
	w.buf.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	w.buf.WriteString(`<` + rule.Root + ` xmlns="` + rule.Namespace + `">` + "\n")
	w.depth = 1

	w.leaf("Clave", d.Key)
	w.leaf("ProveedorSistemas", d.ProviderID)
	issuerActivity, receiverActivity := issuer.Activity, ""
	if receiver != nil {
		receiverActivity = receiver.Activity
	}
	if len(issuerActivity) == 6 {
		w.leaf("CodigoActividadEmisor", issuerActivity)
	}
	if d.Type != TypeTicket && d.Type != TypeExport && len(receiverActivity) == 6 {
		w.leaf("CodigoActividadReceptor", receiverActivity)
	}
	w.leaf("NumeroConsecutivo", d.Consecutive)
	w.leaf("FechaEmision", xmlDateTime(d.IssuedAt))

	writeIssuer(w, d.Type, issuer)
	if receiver != nil {
		writeReceiver(w, d.Type, *receiver)
	}

	w.leaf("CondicionVenta", d.SaleCondition)
	if d.SaleCondition == "99" {
		w.leaf("CondicionVentaOtros", d.SaleConditionOther)
	}
	if d.CreditDays != nil && *d.CreditDays > 0 {
		w.leaf("PlazoCredito", fmt.Sprint(*d.CreditDays))
	}

	w.open("DetalleServicio")
	for _, l := range d.Lines {
		writeLine(w, d.Type, d.Category, l)
	}
	w.close("DetalleServicio")

	for _, c := range d.Charges {
		w.open("OtrosCargos")
		w.leaf("TipoDocumentoOC", c.Type)
		w.leaf("TipoDocumentoOTROS", c.TypeName)
		if c.ThirdID != "" {
			w.open("IdentificacionTercero")
			w.leaf("Tipo", c.ThirdIDType)
			w.leaf("Numero", c.ThirdID)
			w.close("IdentificacionTercero")
			w.leaf("NombreTercero", c.ThirdName)
		}
		w.leaf("Detalle", c.Description)
		if c.Percent != nil {
			w.leaf("PorcentajeOC", percentText(*c.Percent))
		}
		w.leaf("MontoCargo", money(c.Amount))
		w.close("OtrosCargos")
	}

	writeSummary(w, d)

	if r := d.Reference; r != nil {
		w.open("InformacionReferencia")
		w.leaf("TipoDocIR", r.Type)
		if r.Type == "99" {
			w.leaf("TipoDocRefOTRO", r.TypeOther)
		}
		w.leaf("Numero", r.Number)
		w.leaf("FechaEmisionIR", xmlDateTime(r.Date))
		w.leaf("Codigo", r.Code)
		if r.Code == "99" {
			w.leaf("CodigoReferenciaOTRO", r.CodeOther)
		}
		w.leaf("Razon", r.Reason)
		w.close("InformacionReferencia")
	}

	if d.Notes != "" {
		w.open("Otros")
		w.leaf("OtroTexto", d.Notes)
		w.close("Otros")
	}
	w.buf.WriteString("</" + rule.Root + ">\n")
	return w.buf.Bytes(), nil
}

func writeIdentification(w *xmlWriter, p party) {
	if p.ID == "" {
		return
	}
	w.open("Identificacion")
	w.leaf("Tipo", p.IDType)
	w.leaf("Numero", p.ID)
	w.close("Identificacion")
}

func writeAddress(w *xmlWriter, p party) {
	if !p.hasAddress() {
		return
	}
	w.open("Ubicacion")
	w.leaf("Provincia", p.Province)
	w.leaf("Canton", p.Canton)
	w.leaf("Distrito", p.District)
	if n := len([]rune(p.Neighborhood)); n >= 5 && n <= 50 {
		w.leaf("Barrio", p.Neighborhood)
	}
	w.leaf("OtrasSenas", p.OtherAddress)
	w.close("Ubicacion")
}

func writePhone(w *xmlWriter, p party) {
	if p.Phone == "" || p.PhoneCountry == "" {
		return
	}
	w.open("Telefono")
	w.leaf("CodigoPais", p.PhoneCountry)
	w.leaf("NumTelefono", p.Phone)
	w.close("Telefono")
}

func writeIssuer(w *xmlWriter, documentType string, p party) {
	w.open("Emisor")
	w.leaf("Nombre", p.Name)
	writeIdentification(w, p)
	w.leaf("NombreComercial", p.CommercialName)
	writeAddress(w, p)
	if documentType == TypePurchase && !p.hasAddress() {
		w.leaf("OtrasSenasExtranjero", p.ForeignAddress)
	}
	writePhone(w, p)
	for i, email := range p.Emails {
		if i < 4 {
			w.leaf("CorreoElectronico", email)
		}
	}
	w.close("Emisor")
}

func writeReceiver(w *xmlWriter, documentType string, p party) {
	w.open("Receptor")
	w.leaf("Nombre", p.Name)
	writeIdentification(w, p)
	w.leaf("NombreComercial", p.CommercialName)
	if documentType != TypeExport {
		writeAddress(w, p)
	}
	if documentType != TypePurchase && (documentType == TypeExport || !p.hasAddress()) {
		w.leaf("OtrasSenasExtranjero", p.ForeignAddress)
	}
	writePhone(w, p)
	if len(p.Emails) > 0 {
		w.leaf("CorreoElectronico", p.Emails[0])
	}
	w.close("Receptor")
}

func writeLine(w *xmlWriter, documentType, category string, l calcLine) {
	w.open("LineaDetalle")
	w.leaf("NumeroLinea", fmt.Sprint(l.Number))
	// PartidaArancelaria: export invoices and their notes (#23: also typed on
	// the line, and kept for the notes).
	exportNote := category == CategoryExport && (documentType == TypeCreditNote || documentType == TypeDebitNote)
	if (documentType == TypeExport || exportNote) && len(l.Tariff) == 12 {
		w.leaf("PartidaArancelaria", l.Tariff)
	}
	w.leaf("CodigoCABYS", l.Cabys)
	if l.Code != "" {
		w.open("CodigoComercial")
		w.leaf("Tipo", "01") // código del producto del vendedor
		w.leaf("Codigo", l.Code)
		w.close("CodigoComercial")
	}
	w.leaf("Cantidad", quantityText(l.Quantity))
	w.leaf("UnidadMedida", l.Unit)
	w.leaf("UnidadMedidaComercial", l.CommercialUnit)
	w.leaf("Detalle", l.Description)
	w.leaf("PrecioUnitario", money(l.UnitPrice))
	w.leaf("MontoTotal", money(l.Amount))
	if l.Discount > 0 {
		w.open("Descuento")
		w.leaf("MontoDescuento", money(l.Discount))
		w.leaf("CodigoDescuento", discountCode)
		w.close("Descuento")
	}
	w.leaf("SubTotal", money(l.Subtotal))
	if documentType != TypeExport {
		w.leaf("BaseImponible", money(l.TaxBase))
	}
	w.open("Impuesto")
	w.leaf("Codigo", "01") // IVA
	w.leaf("CodigoTarifaIVA", l.RateCode)
	w.leaf("Tarifa", rateText(l.Rate))
	w.leaf("Monto", money(l.Tax))
	if e := l.Exo; e != nil && l.ExoRate > 0 && documentType != TypeExport { // #41
		w.open("Exoneracion")
		w.leaf("TipoDocumentoEX1", e.DocumentType)
		if e.DocumentType == "99" {
			w.leaf("TipoDocumentoOTRO", e.DocumentTypeOther)
		}
		w.leaf("NumeroDocumento", e.Number)
		if e.Article != nil {
			w.leaf("Articulo", fmt.Sprint(*e.Article))
		}
		if e.Clause != nil {
			w.leaf("Inciso", fmt.Sprint(*e.Clause))
		}
		w.leaf("NombreInstitucion", e.Institution)
		if e.Institution == "99" {
			w.leaf("NombreInstitucionOtros", e.InstitutionOther)
		}
		w.leaf("FechaEmisionEX", e.IssuedAt.In(costaRica).Format("2006-01-02T15:04:05-07:00"))
		w.leaf("TarifaExonerada", text(l.ExoRate, rateDecimals))
		w.leaf("MontoExoneracion", money(l.ExoTax))
		w.close("Exoneracion")
	}
	w.close("Impuesto")
	if documentType != TypePurchase && documentType != TypeExport {
		w.leaf("ImpuestoAsumidoEmisorFabrica", money(0))
	}
	if documentType != TypeExport {
		w.leaf("ImpuestoNeto", money(l.NetTax))
	}
	w.leaf("MontoTotalLinea", money(l.Total))
	w.close("LineaDetalle")
}

func writeSummary(w *xmlWriter, d docData) {
	s := d.Summary
	export := d.Type == TypeExport
	w.open("ResumenFactura")
	w.open("CodigoTipoMoneda")
	w.leaf("CodigoMoneda", d.Currency)
	w.leaf("TipoCambio", money(d.ExchangeRate))
	w.close("CodigoTipoMoneda")
	w.leaf("TotalServGravados", money(s.ServTaxed))
	w.leaf("TotalServExentos", money(s.ServExempt))
	if !export {
		w.leaf("TotalServExonerado", money(s.ServExonerated))
		w.leaf("TotalServNoSujeto", money(s.ServNonSubject))
	}
	w.leaf("TotalMercanciasGravadas", money(s.GoodsTaxed))
	w.leaf("TotalMercanciasExentas", money(s.GoodsExempt))
	if !export {
		w.leaf("TotalMercExonerada", money(s.GoodsExonerated))
		w.leaf("TotalMercNoSujeta", money(s.GoodsNonSubject))
	}
	w.leaf("TotalGravado", money(s.Taxed))
	w.leaf("TotalExento", money(s.Exempt))
	if !export {
		w.leaf("TotalExonerado", money(s.Exonerated))
		w.leaf("TotalNoSujeto", money(s.NonSubject))
	}
	w.leaf("TotalVenta", money(s.Sale))
	w.leaf("TotalDescuentos", money(s.Discount))
	w.leaf("TotalVentaNeta", money(s.Net))
	for _, t := range s.Taxes {
		w.open("TotalDesgloseImpuesto")
		w.leaf("Codigo", t.Code)
		w.leaf("CodigoTarifaIVA", t.RateCode)
		w.leaf("TotalMontoImpuesto", money(t.Amount))
		w.close("TotalDesgloseImpuesto")
	}
	w.leaf("TotalImpuesto", money(s.Tax))
	if len(d.Charges) > 0 {
		w.leaf("TotalOtrosCargos", money(s.OtherCharges))
	}
	payments := d.Payments
	if len(payments) == 0 && d.PaymentMethod != "" {
		payments = []paymentData{{Method: d.PaymentMethod, Other: d.PaymentMethodOther, Amount: s.Total}}
	}
	for _, p := range payments { // up to 4 (#27)
		w.open("MedioPago")
		w.leaf("TipoMedioPago", p.Method)
		if p.Method == "99" {
			w.leaf("MedioPagoOtros", p.Other)
		}
		w.leaf("TotalMedioPago", money(p.Amount))
		w.close("MedioPago")
	}
	w.leaf("TotalComprobante", money(s.Total))
	w.close("ResumenFactura")
}

// xmlFileName: the name of the XML file of a document (its key).
func xmlFileName(key string) string {
	return key + ".xml"
}
