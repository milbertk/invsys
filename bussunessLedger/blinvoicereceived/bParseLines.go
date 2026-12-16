package blinvoicereceived

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"math"
	"strings"
	"unicode/utf8"

	"github.com/emersion/go-message/charset"
)

// Items of a supplier document (invsys #20, 2026-12-02): the lines
// (DetalleServicio / LineaDetalle) and the other charges (OtrosCargos) of the
// document XML, v4.4 and older 4.3 files. They are read from the saved XML
// when the company answers "partially accepted" (06), so it chooses which
// items it accepts.
//
// Amount of a line = SubTotal (after discounts, without tax). Tax of a line =
// ImpuestoNeto (after exemptions and the tax the issuer assumes); without
// ImpuestoNeto, the taxes minus the exemptions. Other charges have no tax.

// Kinds of items.
const (
	LineKindLine   = "LINE"   // LineaDetalle
	LineKindCharge = "CHARGE" // OtrosCargos
)

// DocumentLine is one item of the document.
type DocumentLine struct {
	Kind        string   `json:"kind"`   // LINE | CHARGE
	Number      int      `json:"number"` // NumeroLinea (charges: 1, 2... in order)
	Code        string   `json:"code"`   // CABYS / Codigo (charges: TipoDocumento)
	Description string   `json:"description"`
	Unit        string   `json:"unit"`
	Quantity    *float64 `json:"quantity"`
	UnitPrice   *float64 `json:"unitPrice"`
	Discount    float64  `json:"discount"`
	Amount      float64  `json:"amount"`      // without tax, after discounts
	TaxCode     string   `json:"taxCode"`     // 01 = IVA
	TaxRateCode string   `json:"taxRateCode"` // CodigoTarifa / CodigoTarifaIVA
	TaxRate     *float64 `json:"taxRate"`     // percent (13, 4, 2, 1, 0...)
	Tax         float64  `json:"tax"`         // net tax of the line
	Total       float64  `json:"total"`       // amount + tax
}

type xmlLineTax struct {
	Codigo          string `xml:"Codigo"`
	CodigoTarifa    string `xml:"CodigoTarifa"`    // 4.3
	CodigoTarifaIVA string `xml:"CodigoTarifaIVA"` // 4.4
	Tarifa          string `xml:"Tarifa"`
	Monto           string `xml:"Monto"`
	Exoneracion     *struct {
		MontoExoneracion string `xml:"MontoExoneracion"`
	} `xml:"Exoneracion"`
}

type xmlLine struct {
	NumeroLinea    string `xml:"NumeroLinea"`
	Codigo         string `xml:"Codigo"`      // 4.3 (CABYS)
	CodigoCABYS    string `xml:"CodigoCABYS"` // 4.4
	CodigoComercio []struct {
		Codigo string `xml:"Codigo"`
	} `xml:"CodigoComercial"`
	Cantidad       string `xml:"Cantidad"`
	UnidadMedida   string `xml:"UnidadMedida"`
	Detalle        string `xml:"Detalle"`
	PrecioUnitario string `xml:"PrecioUnitario"`
	MontoTotal     string `xml:"MontoTotal"`
	Descuento      []struct {
		MontoDescuento string `xml:"MontoDescuento"`
	} `xml:"Descuento"`
	SubTotal        string       `xml:"SubTotal"`
	Impuesto        []xmlLineTax `xml:"Impuesto"`
	ImpuestoNeto    string       `xml:"ImpuestoNeto"`
	MontoTotalLinea string       `xml:"MontoTotalLinea"`
}

type xmlOtherCharge struct {
	TipoDocumento   string `xml:"TipoDocumento"`   // 4.3
	TipoDocumentoOC string `xml:"TipoDocumentoOC"` // 4.4
	NombreTercero   string `xml:"NombreTercero"`
	Detalle         string `xml:"Detalle"`
	MontoCargo      string `xml:"MontoCargo"`
}

type xmlDocumentLines struct {
	Lines   []xmlLine        `xml:"DetalleServicio>LineaDetalle"`
	Charges []xmlOtherCharge `xml:"OtrosCargos"`
}

// ParseDocumentLines reads the items of a supplier document XML.
func ParseDocumentLines(data []byte) ([]DocumentLine, error) {
	data = bytes.TrimPrefix(data, []byte("\xEF\xBB\xBF"))
	valid := utf8.Valid(data)
	decoder := xml.NewDecoder(bytes.NewReader(data)) // same setup as parseHaciendaXML
	decoder.CharsetReader = func(label string, input io.Reader) (io.Reader, error) {
		if valid || strings.EqualFold(label, "utf-8") {
			return input, nil
		}
		return charset.Reader(label, input)
	}
	var start xml.StartElement
	for {
		token, err := decoder.Token()
		if err != nil {
			return nil, errors.New("the document XML could not be read")
		}
		if element, ok := token.(xml.StartElement); ok {
			start = element
			break
		}
	}
	if _, ok := documentRoots[start.Name.Local]; !ok {
		return nil, errors.New("the XML is not an electronic document")
	}
	var doc xmlDocumentLines
	if err := decoder.DecodeElement(&doc, &start); err != nil {
		return nil, errors.New("the items of the document XML could not be read")
	}

	lines := make([]DocumentLine, 0, len(doc.Lines)+len(doc.Charges))
	seen := map[int]bool{}
	for i, l := range doc.Lines {
		n := int(value(number(l.NumeroLinea)))
		if n <= 0 || seen[n] {
			n = i + 1 // missing or repeated NumeroLinea: the position
		}
		for seen[n] {
			n++
		}
		seen[n] = true
		line := DocumentLine{
			Kind:        LineKindLine,
			Number:      n,
			Code:        clean(firstText(l.CodigoCABYS, l.Codigo), 60),
			Description: clean(l.Detalle, 400),
			Unit:        clean(l.UnidadMedida, 20),
			Quantity:    number(l.Cantidad),
			UnitPrice:   number(l.PrecioUnitario),
		}
		if line.Code == "" && len(l.CodigoComercio) > 0 {
			line.Code = clean(l.CodigoComercio[0].Codigo, 60)
		}
		for _, d := range l.Descuento {
			line.Discount += value(number(d.MontoDescuento))
		}
		if sub := number(l.SubTotal); sub != nil {
			line.Amount = *sub
		} else {
			line.Amount = value(number(l.MontoTotal)) - line.Discount
		}
		if net := number(l.ImpuestoNeto); net != nil {
			line.Tax = *net
		} else {
			for _, t := range l.Impuesto {
				line.Tax += value(number(t.Monto))
				if t.Exoneracion != nil {
					line.Tax -= value(number(t.Exoneracion.MontoExoneracion))
				}
			}
		}
		for i, t := range l.Impuesto { // the IVA (01) when there is one, else the first tax
			if i == 0 || strings.TrimSpace(t.Codigo) == "01" {
				line.TaxCode = clean(t.Codigo, 4)
				line.TaxRateCode = clean(firstText(t.CodigoTarifaIVA, t.CodigoTarifa), 4)
				line.TaxRate = number(t.Tarifa)
				if strings.TrimSpace(t.Codigo) == "01" {
					break
				}
			}
		}
		line.Amount, line.Tax = round5(math.Max(line.Amount, 0)), round5(math.Max(line.Tax, 0))
		line.Total = round5(line.Amount + line.Tax)
		lines = append(lines, line)
	}
	for i, c := range doc.Charges {
		description := clean(firstText(c.Detalle, c.NombreTercero), 400)
		amount := round5(math.Max(value(number(c.MontoCargo)), 0))
		lines = append(lines, DocumentLine{
			Kind:        LineKindCharge,
			Number:      i + 1,
			Code:        clean(firstText(c.TipoDocumentoOC, c.TipoDocumento), 4),
			Description: description,
			Amount:      amount,
			Total:       amount,
		})
	}
	if len(lines) == 0 {
		return nil, errors.New("the document XML has no items")
	}
	return lines, nil
}

func value(n *float64) float64 {
	if n == nil {
		return 0
	}
	return *n
}

func firstText(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// round5 rounds to 5 decimals (NUMERIC(18,5)).
func round5(v float64) float64 {
	return math.Round(v*amountScale) / amountScale
}
