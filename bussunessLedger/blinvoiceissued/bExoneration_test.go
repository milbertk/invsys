package blinvoiceissued

import (
	"strings"
	"testing"
	"time"

	"github.com/milbertk/invsys/dataBasesLedger/invoicecustomer"
)

func TestCalculateWithExoneration(t *testing.T) {
	full := &exonerationData{DocumentType: "03", Number: "AL-001", Institution: "01", IssuedAt: time.Date(2026, 1, 15, 6, 0, 0, 0, time.UTC), Rate: 1300}
	partial := &exonerationData{DocumentType: "03", Number: "AL-002", Institution: "01", IssuedAt: full.IssuedAt, Rate: 900}
	lines := []lineData{
		// 1000 at 13 %, all exonerated: tax 130, exoneration 130, net 0.
		{Description: "Servicio", IsService: true, Quantity: 1000, UnitPrice: 100000000, RateCode: "08", Exo: full},
		// 1000 at 13 %, 9 points exonerated: tax 130, exoneration 90, net 40; 9/13 of the amount exonerated.
		{Description: "Producto", Quantity: 1000, UnitPrice: 100000000, RateCode: "08", Exo: partial},
		// 100 at 1 % with 13 points: capped at the 1 % of the line.
		{Description: "Canasta", Quantity: 1000, UnitPrice: 10000000, RateCode: "02", Exo: full},
		// exempt line: nothing.
		{Description: "Exento", Quantity: 1000, UnitPrice: 5000000, RateCode: "10", Exo: full},
	}
	calc, _, s, err := calculate(lines, nil)
	if err != nil {
		t.Fatal(err)
	}
	if calc[0].ExoTax != 13000000 || calc[0].NetTax != 0 || calc[0].Total != 100000000 || calc[0].ExoRate != 1300 {
		t.Errorf("line 1: %+v", calc[0])
	}
	if calc[1].ExoTax != 9000000 || calc[1].NetTax != 4000000 || calc[1].Total != 104000000 {
		t.Errorf("line 2: %+v", calc[1])
	}
	if calc[2].ExoRate != 100 || calc[2].ExoTax != 100000 || calc[2].NetTax != 0 {
		t.Errorf("line 3 capped at its rate: %+v", calc[2])
	}
	if calc[3].ExoRate != 0 || calc[3].ExoTax != 0 {
		t.Errorf("exempt line: %+v", calc[3])
	}
	// Summary: service all exonerated; goods 1000 x 9/13 = 692.30769 exonerated + the 1 % line all exonerated.
	if s.ServExonerated != 100000000 || s.ServTaxed != 0 {
		t.Errorf("services: %+v", s)
	}
	if s.GoodsExonerated != 69230769+10000000 || s.GoodsTaxed != 100000000-69230769 || s.GoodsExempt != 5000000 {
		t.Errorf("goods: taxed %d exonerated %d exempt %d", s.GoodsTaxed, s.GoodsExonerated, s.GoodsExempt)
	}
	if s.Sale != 215000000 || s.Tax != 4000000 || s.Total != 219000000 || s.Exonerated != s.ServExonerated+s.GoodsExonerated {
		t.Errorf("totals: sale %d tax %d total %d", s.Sale, s.Tax, s.Total)
	}
	if len(s.Taxes) != 3 || s.Taxes[1].RateCode != "08" || s.Taxes[1].Amount != 4000000 || s.Taxes[0].Amount != 0 {
		t.Errorf("breakdown (net): %+v", s.Taxes)
	}
	rows := dbLines(calc)
	if rows[0].Exoneration == nil || rows[0].Exoneration.Rate != "13.00" || rows[0].Exoneration.Amount != "130.00000" ||
		rows[2].Exoneration.Rate != "1.00" || rows[3].Exoneration != nil {
		t.Errorf("rows: %+v %+v", rows[0].Exoneration, rows[3].Exoneration)
	}
	// Back from the database (a credit note): the same exoneration.
	back, err := lineFromIssued(rows[1])
	if err != nil || back.Exo == nil || back.Exo.Rate != 900 || back.Exo.Number != "AL-002" {
		t.Errorf("lineFromIssued: %+v %v", back.Exo, err)
	}
}

func TestApplyExonerationAndXML(t *testing.T) {
	e := invoicecustomer.CustomerExonerationS{DocumentType: "99", DocumentTypeOther: strPtr("Convenio especial"), DocumentNumber: "CV-77",
		Institution: "99", InstitutionOther: strPtr("Municipalidad de Prueba"), IssuedAt: time.Date(2026, 3, 1, 6, 0, 0, 0, time.UTC), ExoneratedRate: "13.00"}
	exo, err := exonerationOf(e)
	if err != nil || exo.Rate != 1300 {
		t.Fatalf("exonerationOf: %+v %v", exo, err)
	}
	article := 5
	exo.Article = &article
	lines := []lineData{{RateCode: "08"}, {RateCode: "10"}, {RateCode: "02", Exo: &exonerationData{Number: "OTHER", Rate: 100}}}
	if n := applyExoneration(lines, exo); n != 1 || lines[0].Exo == nil || lines[1].Exo != nil || lines[2].Exo.Number != "OTHER" {
		t.Errorf("apply: %d", n)
	}
	lines[0].Description, lines[0].Quantity, lines[0].UnitPrice, lines[0].Cabys, lines[0].Unit = "Servicio", 1000, 100000000, "1234567890123", "Sp"
	calc, _, _, _ := calculate(lines[:1], nil)
	w := &xmlWriter{}
	writeLine(w, TypeInvoice, "", calc[0])
	text := w.buf.String()
	order := []string{"<Monto>130.00000</Monto>", "<Exoneracion>", "<TipoDocumentoEX1>99</TipoDocumentoEX1>", "<TipoDocumentoOTRO>Convenio especial</TipoDocumentoOTRO>",
		"<NumeroDocumento>CV-77</NumeroDocumento>", "<Articulo>5</Articulo>", "<NombreInstitucion>99</NombreInstitucion>",
		"<NombreInstitucionOtros>Municipalidad de Prueba</NombreInstitucionOtros>", "<FechaEmisionEX>2026-03-01T00:00:00-06:00</FechaEmisionEX>",
		"<TarifaExonerada>13.00</TarifaExonerada>", "<MontoExoneracion>130.00000</MontoExoneracion>", "</Exoneracion>", "</Impuesto>",
		"<ImpuestoNeto>0.00000</ImpuestoNeto>"}
	last := -1
	for _, part := range order {
		i := strings.Index(text, part)
		if i <= last {
			t.Fatalf("%s out of order:\n%s", part, text)
		}
		last = i
	}
	if strings.Contains(text, "<Inciso>") {
		t.Error("no Inciso without a clause")
	}
}
