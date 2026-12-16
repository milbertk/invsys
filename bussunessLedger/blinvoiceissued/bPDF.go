package blinvoiceissued

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/go-pdf/fpdf"

	"github.com/milbertk/invsys/bussunessLedger/blinvoicebrand"
	"github.com/milbertk/invsys/dataBasesLedger/invoicecompany"
	"github.com/milbertk/invsys/dataBasesLedger/invoiceissued"
)

// The PDF of a document ("representación gráfica", invsys #21), made when it
// is asked from the saved data, in Spanish. Letter size. The QR code is not
// printed: Hacienda suspended it (resolution MH-DGT-RES-0027-2024).

var saleConditionNames = map[string]string{
	"01": "Contado", "02": "Crédito", "03": "Consignación", "04": "Apartado",
	"05": "Arrendamiento con opción de compra", "06": "Arrendamiento en función financiera",
	"07": "Cobro a favor de un tercero", "08": "Servicios prestados al Estado", "09": "Pago de servicios prestados al Estado",
	"10": "Venta a crédito en IVA hasta 90 días", "11": "Pago de venta a crédito en IVA hasta 90 días",
	"12": "Venta de mercancía no nacionalizada", "13": "Venta de bienes usados no contribuyente",
	"14": "Arrendamiento operativo", "15": "Arrendamiento financiero", "99": "Otros",
}

var paymentMethodNames = map[string]string{
	"01": "Efectivo", "02": "Tarjeta", "03": "Cheque", "04": "Transferencia / depósito bancario",
	"05": "Recaudado por terceros", "06": "SINPE Móvil", "07": "Plataforma digital", "99": "Otros",
}

var referenceCodeNames = map[string]string{
	"01": "Anula documento de referencia", "02": "Corrige documento de referencia", "04": "Referencia a otro documento",
	"05": "Sustituye comprobante provisional por contingencia", "06": "Devolución de mercancía",
	"07": "Sustituye comprobante electrónico", "08": "Factura endosada", "09": "Nota de crédito financiera",
	"10": "Nota de débito financiera", "11": "Proveedor no domiciliado", "12": "Crédito por exoneración posterior a la facturación",
	"13": "Anula documento de referencia por error material", "14": "Corrige monto por error material",
	"15": "Sustituye comprobante electrónico por error material", "16": "Sustituye comprobante electrónico rechazado",
	"99": "Otros",
}

var referenceTypeNames = map[string]string{
	"01": "Factura electrónica", "02": "Nota de débito electrónica", "03": "Nota de crédito electrónica",
	"04": "Tiquete electrónico", "05": "Nota de despacho", "06": "Contrato", "07": "Procedimiento",
	"08": "Comprobante emitido en contingencia", "09": "Devolución de mercadería",
	"10": "Comprobante rechazado por el Ministerio de Hacienda", "11": "Sustituye factura rechazada por el receptor",
	"12": "Sustituye factura de exportación", "13": "Facturación mes vencido",
	"14": "Comprobante aportado por contribuyente de régimen especial", "15": "Sustituye factura electrónica de compra",
	"16": "Comprobante de proveedor no domiciliado", "17": "Nota de crédito a factura electrónica de compra",
	"18": "Nota de débito a factura electrónica de compra", "19": "Factura electrónica de exportación",
	"20": "Recibo electrónico de pago", "99": "Otros",
}

var haciendaStatusNames = map[string]string{
	invoiceissued.HaciendaNotSent: "No enviado a Hacienda", invoiceissued.HaciendaSent: "Enviado a Hacienda",
	invoiceissued.HaciendaProcessing: "En proceso en Hacienda", invoiceissued.HaciendaAccepted: "Aceptado por Hacienda",
	invoiceissued.HaciendaRejected: "Rechazado por Hacienda", invoiceissued.HaciendaError: "Error al enviar",
}

// logoImage is the logo of the company (nil when there is none).
type logoImage struct {
	Type string // PNG | JPG
	Data []byte
}

// loadLogo returns the logo of the company (errors only mean "no logo").
func loadLogo(companyID string) *logoImage {
	logo := &invoicecompany.CompanyLogoS{CompanyID: companyID}
	if err := logo.Select(); err != nil || len(logo.Data) == 0 {
		return nil
	}
	return logoOf(logo.ContentType, logo.Data)
}

func logoOf(contentType string, data []byte) *logoImage {
	switch strings.ToLower(contentType) {
	case "image/png":
		return &logoImage{Type: "PNG", Data: data}
	case "image/jpeg", "image/jpg":
		return &logoImage{Type: "JPG", Data: data}
	}
	return nil
}

// loadDocumentLogo returns the logo a document is printed with (#44): the
// logo of its brand when it was issued with one, otherwise the company logo.
func loadDocumentLogo(companyID string, parties json.RawMessage) *logoImage {
	var view partiesView
	if err := json.Unmarshal(parties, &view); err == nil && view.Brand != nil && view.Brand.LogoID != nil {
		if logo, err := blinvoicebrand.BGetLogo(companyID, *view.Brand.LogoID); err == nil && len(logo.Data) > 0 {
			return logoOf(logo.ContentType, logo.Data)
		}
	}
	return loadLogo(companyID)
}

// pdfMoney writes an amount with 2 decimals and thousands separators
// ("1,234.50"); the XML keeps the 5 decimals.
func pdfMoney(value invoiceissued.Decimal) string {
	units, err := Number(value).units(2)
	if err != nil {
		return string(value)
	}
	negative := units < 0
	if negative {
		units = -units
	}
	whole, cents := units/100, units%100
	digits := fmt.Sprint(whole)
	var out []string
	for len(digits) > 3 {
		out = append([]string{digits[len(digits)-3:]}, out...)
		digits = digits[:len(digits)-3]
	}
	out = append([]string{digits}, out...)
	result := fmt.Sprintf("%s.%02d", strings.Join(out, ","), cents)
	if negative {
		result = "-" + result
	}
	return result
}

// pdfNumber writes a quantity or rate without the zeros at the end.
func pdfNumber(value invoiceissued.Decimal) string {
	return trimZeros(string(value))
}

// PoweredBy is the small line at the end of the printed and e-mailed documents.
const PoweredBy = "Powered by Aleph Invoicing"

// buildPDF makes the PDF of a document.
func buildPDF(view *DocumentView, logo *logoImage) ([]byte, error) {
	var parties partiesView
	_ = json.Unmarshal(view.Parties, &parties)
	var totals SummaryView
	_ = json.Unmarshal(view.Summary, &totals)

	pdf := fpdf.New("P", "mm", "Letter", "")
	pdf.SetMargins(12, 12, 12)
	pdf.SetAutoPageBreak(true, 18)
	pdf.AliasNbPages("{nb}")
	tr := pdf.UnicodeTranslatorFromDescriptor("") // cp1252: Spanish accents
	const width = 191.9                           // 215.9 - 2 x 12

	const legalEnd = "Comprobante electrónico versión 4.4, emitido conforme a la Resolución MH-DGT-RES-0027-2024 de la Dirección General de Tributación."
	legal := "Documento interno: no es un comprobante electrónico de Hacienda."
	if view.Electronic {
		legal = "Comprobante electrónico versión 4.4 · Resolución MH-DGT-RES-0027-2024 de la D.G.T."
	}
	pdf.SetFooterFunc(func() {
		pdf.SetY(-14)
		pdf.SetFont("Helvetica", "", 7)
		pdf.SetTextColor(110, 110, 110)
		pdf.CellFormat(width-20, 4, tr(legal), "", 0, "L", false, 0, "")
		pdf.CellFormat(20, 4, fmt.Sprintf("%d / {nb}", pdf.PageNo()), "", 0, "R", false, 0, "")
		// Small "Powered by" line under the legal line (change #32).
		pdf.SetXY(12, pdf.GetY()+4)
		pdf.SetFont("Helvetica", "", 6)
		pdf.SetTextColor(150, 150, 150)
		pdf.CellFormat(width, 3, tr(PoweredBy), "", 0, "C", false, 0, "")
	})
	pdf.AddPage()

	// ---- Header: company (left) + document (right) ----
	top := pdf.GetY()
	x := 12.0
	if logo != nil {
		pdf.RegisterImageOptionsReader("logo", fpdf.ImageOptions{ImageType: logo.Type}, bytes.NewReader(logo.Data))
		if pdf.Error() == nil {
			pdf.ImageOptions("logo", 12, top, 0, 18, false, fpdf.ImageOptions{ImageType: logo.Type}, 0, "")
			x = 46
		} else {
			pdf.ClearError()
		}
	}
	company := parties.Company
	// #54 (2026-12-14): a document of a brand shows the brand first and, at the
	// end, "Una marca de <legal name>"; the company keeps its legal name first.
	brandName := ""
	if parties.Brand != nil && strings.TrimSpace(company.CommercialName) != "" {
		brandName = strings.TrimSpace(company.CommercialName)
	}
	title := company.Name
	if brandName != "" {
		title = brandName
	}
	pdf.SetXY(x, top)
	pdf.SetFont("Helvetica", "B", 12)
	pdf.SetTextColor(20, 20, 20)
	pdf.MultiCell(110-(x-12), 5.5, tr(title), "", "L", false)
	pdf.SetFont("Helvetica", "", 8.5)
	companyLines := []string{}
	if brandName == "" && company.CommercialName != "" {
		companyLines = append(companyLines, company.CommercialName)
	}
	if company.ID != "" {
		companyLines = append(companyLines, "Identificación: "+company.ID)
	}
	if company.OtherAddress != "" {
		companyLines = append(companyLines, company.OtherAddress)
	}
	contact := []string{}
	switch {
	case parties.Brand != nil && parties.Brand.Phone != "": // #44: the phone of the brand
		contact = append(contact, "Tel. "+parties.Brand.Phone)
	case company.Phone != "":
		contact = append(contact, "Tel. +"+company.PhoneCountry+" "+company.Phone)
	}
	switch {
	case parties.Brand != nil && parties.Brand.Email != "": // #44: the e-mail of the brand
		contact = append(contact, parties.Brand.Email)
	case len(company.Emails) > 0:
		contact = append(contact, company.Emails[0])
	}
	if len(contact) > 0 {
		companyLines = append(companyLines, strings.Join(contact, " · "))
	}
	if company.Activity != "" { // #54: CodigoActividadEmisor (the brand's one, #46)
		companyLines = append(companyLines, "Actividad económica: "+company.Activity)
	}
	for _, line := range companyLines {
		pdf.SetX(x)
		pdf.MultiCell(110-(x-12), 4, tr(line), "", "L", false)
	}
	if brandName != "" && company.Name != "" { // #54
		pdf.SetX(x)
		pdf.SetFont("Helvetica", "I", 7.5)
		pdf.SetTextColor(90, 90, 90)
		pdf.MultiCell(110-(x-12), 4, tr("Una marca de "+company.Name), "", "L", false)
		pdf.SetFont("Helvetica", "", 8.5)
		pdf.SetTextColor(20, 20, 20)
	}
	leftBottom := pdf.GetY()

	boxX, boxW := 124.0, 79.9
	pdf.SetXY(boxX, top)
	pdf.SetFillColor(240, 244, 250)
	pdf.SetFont("Helvetica", "B", 11)
	pdf.CellFormat(boxW, 7, tr(view.DocumentName), "", 2, "C", true, 0, "")
	pdf.SetFont("Helvetica", "", 8)
	info := [][2]string{
		{"Consecutivo", view.Consecutive},
		{"N.° interno", fmt.Sprint(view.InternalNumber)},
		{"Fecha", view.IssuedAt.In(costaRica).Format("02/01/2006 15:04")},
	}
	if view.Electronic {
		status := haciendaStatusNames[view.HaciendaStatus]
		if status == "" {
			status = view.HaciendaStatus
		}
		info = append(info, [2]string{"Estado", status})
	}
	for _, item := range info {
		pdf.SetX(boxX)
		pdf.SetFont("Helvetica", "B", 8)
		pdf.CellFormat(24, 4.5, tr(item[0]), "", 0, "L", false, 0, "")
		pdf.SetFont("Helvetica", "", 8)
		pdf.CellFormat(boxW-24, 4.5, tr(item[1]), "", 2, "L", false, 0, "")
		pdf.SetX(boxX)
	}
	if view.DocumentKey != nil {
		pdf.SetX(boxX)
		pdf.SetFont("Helvetica", "B", 8)
		pdf.CellFormat(boxW, 4.5, "Clave", "", 2, "L", false, 0, "")
		pdf.SetFont("Courier", "", 7.5)
		key := *view.DocumentKey
		pdf.CellFormat(boxW, 3.8, key[:25], "", 2, "L", false, 0, "")
		pdf.CellFormat(boxW, 3.8, key[25:], "", 2, "L", false, 0, "")
	}
	y := pdf.GetY()
	if leftBottom > y {
		y = leftBottom
	}
	pdf.SetY(y + 4)

	// ---- Customer / supplier ----
	section := func(title string) {
		pdf.SetFont("Helvetica", "B", 9)
		pdf.SetFillColor(225, 232, 242)
		pdf.CellFormat(width, 5.5, tr(title), "", 1, "L", true, 0, "")
		pdf.SetFont("Helvetica", "", 8.5)
	}
	counterTitle := "Cliente"
	if view.Category == CategoryPurchase {
		counterTitle = "Proveedor (vendedor)"
	}
	section(counterTitle)
	if c := parties.Counterpart; c != nil {
		lines := []string{c.Name}
		if c.ID != "" {
			lines = append(lines, "Identificación: "+c.ID)
		}
		if c.OtherAddress != "" {
			lines = append(lines, c.OtherAddress)
		} else if c.ForeignAddress != "" {
			lines = append(lines, c.ForeignAddress)
		}
		if len(c.Emails) > 0 {
			lines = append(lines, c.Emails[0])
		}
		if c.Activity != "" { // #54: CodigoActividadReceptor
			lines = append(lines, "Actividad económica: "+c.Activity)
		}
		for _, line := range lines {
			pdf.MultiCell(width, 4.2, tr(line), "", "L", false)
		}
	} else {
		pdf.CellFormat(width, 4.5, tr("Consumidor final"), "", 1, "L", false, 0, "")
	}
	pdf.Ln(1.5)

	// ---- Conditions ----
	conditions := []string{"Condición: " + nameOr(saleConditionNames, view.SaleCondition)}
	if view.SaleConditionOther != nil {
		conditions[0] += " (" + *view.SaleConditionOther + ")"
	}
	if view.CreditDays != nil {
		conditions = append(conditions, fmt.Sprintf("Plazo: %d días", *view.CreditDays))
	}
	switch {
	case len(view.Payments) > 1 || (len(view.Payments) == 1 && view.Payments[0].CashReceived != nil): // #27
		parts := []string{}
		for _, p := range view.Payments {
			part := nameOr(paymentMethodNames, p.PaymentMethod)
			if p.PaymentMethodOther != nil {
				part += " (" + *p.PaymentMethodOther + ")"
			}
			part += " " + pdfMoney(p.Amount)
			if p.CashReceived != nil && p.ChangeGiven != nil {
				part += " (recibido " + pdfMoney(*p.CashReceived) + ", vuelto " + pdfMoney(*p.ChangeGiven) + ")"
			}
			parts = append(parts, part)
		}
		conditions = append(conditions, "Medios de pago: "+strings.Join(parts, " + "))
	case view.PaymentMethod != nil:
		conditions = append(conditions, "Medio de pago: "+nameOr(paymentMethodNames, *view.PaymentMethod))
	}
	conditions = append(conditions, "Moneda: "+view.Currency)
	if view.Currency != "CRC" {
		conditions = append(conditions, "Tipo de cambio: "+pdfMoney(view.ExchangeRate))
	}
	pdf.MultiCell(width, 4.5, tr(strings.Join(conditions, "   ·   ")), "", "L", false)
	pdf.Ln(2)

	// ---- Lines ----
	columns := []struct {
		title string
		w     float64
		align string
	}{
		{"#", 7, "C"}, {"Código", 24, "L"}, {"Descripción", 58, "L"}, {"Cant.", 15, "R"}, {"Unid.", 12, "C"},
		{"Precio", 23, "R"}, {"Desc.", 17, "R"}, {"IVA %", 11, "R"}, {"Total", 24.9, "R"},
	}
	header := func() {
		pdf.SetFont("Helvetica", "B", 8)
		pdf.SetFillColor(225, 232, 242)
		for _, c := range columns {
			pdf.CellFormat(c.w, 6, tr(c.title), "", 0, c.align, true, 0, "")
		}
		pdf.Ln(-1)
		pdf.SetFont("Helvetica", "", 8)
	}
	header()
	for _, l := range view.Lines {
		code := ""
		if l.Code != nil {
			code = *l.Code
		}
		if l.CabysCode != nil {
			if code != "" {
				code += "\n"
			}
			code += *l.CabysCode
		}
		codeLines := pdf.SplitLines([]byte(tr(code)), columns[1].w-1)
		description := l.Description
		if e := l.Exoneration; e != nil { // #41
			description += "\nExonerado " + pdfNumber(e.Rate) + " %: " + e.DocumentNumber + " (-" + pdfMoney(e.Amount) + " IVA)"
		}
		descLines := pdf.SplitLines([]byte(tr(description)), columns[2].w-1)
		rows := len(descLines)
		if len(codeLines) > rows {
			rows = len(codeLines)
		}
		if rows == 0 {
			rows = 1
		}
		height := float64(rows) * 4
		if pdf.GetY()+height > 279.4-20 {
			pdf.AddPage()
			header()
		}
		startY := pdf.GetY()
		startX := pdf.GetX()
		values := []string{
			fmt.Sprint(l.LineNumber), "", "", pdfNumber(l.Quantity), l.UnitOfMeasure,
			pdfMoney(l.UnitPrice), pdfMoney(l.Discount), pdfNumber(l.TaxRate), pdfMoney(l.LineTotal),
		}
		cx := startX
		for i, c := range columns {
			pdf.SetXY(cx, startY)
			switch i {
			case 1, 2:
				lines := codeLines
				if i == 2 {
					lines = descLines
				}
				for j, line := range lines {
					pdf.SetXY(cx, startY+float64(j)*4)
					pdf.CellFormat(c.w, 4, string(line), "", 0, c.align, false, 0, "")
				}
			default:
				pdf.CellFormat(c.w, 4, tr(values[i]), "", 0, c.align, false, 0, "")
			}
			cx += c.w
		}
		pdf.SetXY(startX, startY+height)
		pdf.SetDrawColor(220, 220, 220)
		pdf.Line(12, pdf.GetY()+0.5, 12+width, pdf.GetY()+0.5)
		pdf.Ln(1.2)
	}

	// ---- Other charges ----
	if len(view.OtherCharges) > 0 {
		pdf.Ln(1)
		section("Otros cargos")
		for _, c := range view.OtherCharges {
			label := c.Description
			if c.Percentage != nil {
				label += " (" + pdfNumber(*c.Percentage) + " %)"
			}
			pdf.CellFormat(width-30, 4.5, tr(label), "", 0, "L", false, 0, "")
			pdf.CellFormat(30, 4.5, pdfMoney(c.Amount), "", 1, "R", false, 0, "")
		}
	}

	// ---- Totals ----
	pdf.Ln(2)
	totalRows := [][2]string{
		{"Total venta", pdfMoney(view.TotalSale)},
		{"Descuentos", pdfMoney(view.TotalDiscount)},
		{"Venta neta", pdfMoney(view.TotalNet)},
	}
	for _, t := range totals.Taxes {
		rate := ""
		if r, ok := ivaRates[t.RateCode]; ok {
			rate = rateText(r) + " %"
		}
		totalRows = append(totalRows, [2]string{"IVA " + rate + " (tarifa " + t.RateCode + ")", pdfMoney(t.Amount)})
	}
	if exonerated := string(totals.Exonerated); exonerated != "" && strings.Trim(exonerated, "0.") != "" { // #41
		totalRows = append(totalRows, [2]string{"Venta exonerada", pdfMoney(totals.Exonerated)})
	}
	totalRows = append(totalRows, [2]string{"Total IVA", pdfMoney(view.TotalTax)})
	if len(view.OtherCharges) > 0 {
		totalRows = append(totalRows, [2]string{"Otros cargos", pdfMoney(view.TotalOtherCharges)})
	}
	if pdf.GetY()+float64(len(totalRows)+1)*5 > 279.4-20 {
		pdf.AddPage()
	}
	for _, row := range totalRows {
		pdf.SetX(12 + width - 85)
		pdf.CellFormat(55, 4.8, tr(row[0]), "", 0, "R", false, 0, "")
		pdf.CellFormat(30, 4.8, row[1], "", 1, "R", false, 0, "")
	}
	pdf.SetX(12 + width - 85)
	pdf.SetFont("Helvetica", "B", 10)
	pdf.SetFillColor(225, 232, 242)
	pdf.CellFormat(55, 7, tr("TOTAL "+view.Currency), "", 0, "R", true, 0, "")
	pdf.CellFormat(30, 7, pdfMoney(view.Total), "", 1, "R", true, 0, "")
	pdf.SetFont("Helvetica", "", 8.5)

	// ---- Reference ----
	if view.ReferenceCode != nil || view.ReferenceNumber != nil {
		pdf.Ln(3)
		section("Documento de referencia")
		refLines := []string{}
		if view.ReferenceType != nil {
			name := nameOr(referenceTypeNames, *view.ReferenceType)
			if view.ReferenceTypeOther != nil {
				name += " (" + *view.ReferenceTypeOther + ")"
			}
			refLines = append(refLines, "Tipo: "+name)
		}
		if view.ReferenceNumber != nil {
			refLines = append(refLines, "Número / clave: "+*view.ReferenceNumber)
		}
		if view.ReferenceDate != nil {
			refLines = append(refLines, "Fecha: "+view.ReferenceDate.In(costaRica).Format("02/01/2006"))
		}
		if view.ReferenceCode != nil {
			name := *view.ReferenceCode + " · " + nameOr(referenceCodeNames, *view.ReferenceCode)
			if view.ReferenceCodeOther != nil {
				name += " (" + *view.ReferenceCodeOther + ")"
			}
			refLines = append(refLines, "Código: "+name)
		}
		if view.ReferenceReason != nil {
			refLines = append(refLines, "Razón: "+*view.ReferenceReason)
		}
		for _, line := range refLines {
			pdf.MultiCell(width, 4.3, tr(line), "", "L", false)
		}
	}

	// ---- Notes ----
	if view.Notes != nil {
		pdf.Ln(2)
		section("Notas")
		pdf.MultiCell(width, 4.3, tr(*view.Notes), "", "L", false)
	}

	// ---- Legal line (#54): also at the end of the document, besides the footer ----
	if view.Electronic {
		pdf.Ln(3)
		pdf.SetFont("Helvetica", "", 8)
		pdf.SetTextColor(60, 60, 60)
		pdf.MultiCell(width, 4, tr(legalEnd), "", "C", false)
		pdf.SetTextColor(20, 20, 20)
	}

	var out bytes.Buffer
	if err := pdf.Output(&out); err != nil {
		return nil, fmt.Errorf("failed to make the PDF: %w", err)
	}
	return out.Bytes(), nil
}

func nameOr(names map[string]string, code string) string {
	if name, ok := names[code]; ok {
		return name
	}
	return code
}
