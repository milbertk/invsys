package blinvoicereceived

import (
	"strings"
	"testing"

	"github.com/milbertk/invsys/dataBasesLedger/invoicereceived"
)

// Sample supplier documents (invsys #20): v4.4 with discount, two tax rates,
// an exemption and another charge; v4.3 in ISO-8859-1 without ImpuestoNeto.
const factura44 = `<?xml version="1.0" encoding="utf-8"?>
<FacturaElectronica xmlns="https://cdn.comprobanteselectronicos.go.cr/xml-schemas/v4.4/facturaElectronica">
  <Clave>50601122500310199999900100001010000000005100000001</Clave>
  <NumeroConsecutivo>00100001010000000005</NumeroConsecutivo>
  <FechaEmision>2025-12-01T10:00:00-06:00</FechaEmision>
  <Emisor><Nombre>Muebles Roble S.A.</Nombre><Identificacion><Tipo>02</Tipo><Numero>3101999999</Numero></Identificacion></Emisor>
  <Receptor><Nombre>Mi Empresa S.A.</Nombre><Identificacion><Tipo>02</Tipo><Numero>3101123456</Numero></Identificacion></Receptor>
  <DetalleServicio>
    <LineaDetalle>
      <NumeroLinea>1</NumeroLinea><CodigoCABYS>3612000000100</CodigoCABYS>
      <CodigoComercial><Tipo>01</Tipo><Codigo>SIL-01</Codigo></CodigoComercial>
      <Cantidad>100</Cantidad><UnidadMedida>Unid</UnidadMedida><Detalle>Silla de roble</Detalle>
      <PrecioUnitario>1000</PrecioUnitario><MontoTotal>100000</MontoTotal><SubTotal>100000</SubTotal><BaseImponible>100000</BaseImponible>
      <Impuesto><Codigo>01</Codigo><CodigoTarifaIVA>08</CodigoTarifaIVA><Tarifa>13</Tarifa><Monto>13000</Monto></Impuesto>
      <ImpuestoAsumidoEmisorFabrica>0</ImpuestoAsumidoEmisorFabrica><ImpuestoNeto>13000</ImpuestoNeto><MontoTotalLinea>113000</MontoTotalLinea>
    </LineaDetalle>
    <LineaDetalle>
      <NumeroLinea>2</NumeroLinea><CodigoCABYS>3612000000200</CodigoCABYS>
      <Cantidad>4</Cantidad><UnidadMedida>Unid</UnidadMedida><Detalle>Mesa de comedor</Detalle>
      <PrecioUnitario>55000</PrecioUnitario><MontoTotal>220000</MontoTotal>
      <Descuento><MontoDescuento>20000</MontoDescuento><CodigoDescuento>07</CodigoDescuento></Descuento>
      <SubTotal>200000</SubTotal><BaseImponible>200000</BaseImponible>
      <Impuesto><Codigo>01</Codigo><CodigoTarifaIVA>08</CodigoTarifaIVA><Tarifa>13</Tarifa><Monto>26000</Monto></Impuesto>
      <ImpuestoNeto>26000</ImpuestoNeto><MontoTotalLinea>226000</MontoTotalLinea>
    </LineaDetalle>
    <LineaDetalle>
      <NumeroLinea>3</NumeroLinea><CodigoCABYS>0111000000100</CodigoCABYS>
      <Cantidad>10</Cantidad><UnidadMedida>kg</UnidadMedida><Detalle>Arroz</Detalle>
      <PrecioUnitario>1000</PrecioUnitario><MontoTotal>10000</MontoTotal><SubTotal>10000</SubTotal>
      <Impuesto><Codigo>01</Codigo><CodigoTarifaIVA>02</CodigoTarifaIVA><Tarifa>1</Tarifa><Monto>100</Monto></Impuesto>
      <ImpuestoNeto>100</ImpuestoNeto><MontoTotalLinea>10100</MontoTotalLinea>
    </LineaDetalle>
    <LineaDetalle>
      <NumeroLinea>4</NumeroLinea><CodigoCABYS>4321000000100</CodigoCABYS>
      <Cantidad>1</Cantidad><UnidadMedida>Unid</UnidadMedida><Detalle>Computadora (exonerada)</Detalle>
      <PrecioUnitario>50000</PrecioUnitario><MontoTotal>50000</MontoTotal><SubTotal>50000</SubTotal>
      <Impuesto><Codigo>01</Codigo><CodigoTarifaIVA>08</CodigoTarifaIVA><Tarifa>13</Tarifa><Monto>6500</Monto>
        <Exoneracion><TipoDocumentoEX1>03</TipoDocumentoEX1><MontoExoneracion>6500</MontoExoneracion></Exoneracion></Impuesto>
      <ImpuestoNeto>0</ImpuestoNeto><MontoTotalLinea>50000</MontoTotalLinea>
    </LineaDetalle>
  </DetalleServicio>
  <OtrosCargos><TipoDocumentoOC>04</TipoDocumentoOC><Detalle>Transporte</Detalle><MontoCargo>5000</MontoCargo></OtrosCargos>
  <ResumenFactura>
    <CodigoTipoMoneda><CodigoMoneda>CRC</CodigoMoneda><TipoCambio>1</TipoCambio></CodigoTipoMoneda>
    <TotalOtrosCargos>5000</TotalOtrosCargos><TotalImpuesto>39100</TotalImpuesto><TotalComprobante>404100</TotalComprobante>
  </ResumenFactura>
</FacturaElectronica>`

const factura43 = `<?xml version="1.0" encoding="ISO-8859-1"?>
<FacturaElectronica xmlns="https://cdn.comprobanteselectronicos.go.cr/xml-schemas/v4.3/facturaElectronica">
  <Clave>50601122500310199999900100001010000000006100000001</Clave>
  <DetalleServicio>
    <LineaDetalle>
      <NumeroLinea>1</NumeroLinea><Codigo>8111100000100</Codigo><Cantidad>2</Cantidad><UnidadMedida>Sp</UnidadMedida>
      <Detalle>Asesoría técnica</Detalle><PrecioUnitario>25000</PrecioUnitario><MontoTotal>50000</MontoTotal>
      <Descuento><MontoDescuento>5000</MontoDescuento><NaturalezaDescuento>Cliente frecuente</NaturalezaDescuento></Descuento>
      <SubTotal>45000</SubTotal>
      <Impuesto><Codigo>01</Codigo><CodigoTarifa>08</CodigoTarifa><Tarifa>13</Tarifa><Monto>5850</Monto>
        <Exoneracion><MontoExoneracion>2925</MontoExoneracion></Exoneracion></Impuesto>
      <MontoTotalLinea>47925</MontoTotalLinea>
    </LineaDetalle>
    <LineaDetalle>
      <Cantidad>1</Cantidad><Detalle>Sin numero</Detalle><MontoTotal>100</MontoTotal>
    </LineaDetalle>
  </DetalleServicio>
  <OtrosCargos><TipoDocumento>06</TipoDocumento><NombreTercero>Servicio 10%</NombreTercero><Detalle></Detalle><MontoCargo>4500</MontoCargo></OtrosCargos>
</FacturaElectronica>`

// latin1 converts the sample text to ISO-8859-1 bytes (like old suppliers send).
func latin1(s string) []byte {
	out := make([]byte, 0, len(s))
	for _, r := range s {
		out = append(out, byte(r))
	}
	return out
}

func TestParseDocumentLines44(t *testing.T) {
	lines, err := ParseDocumentLines([]byte(factura44))
	if err != nil || len(lines) != 5 {
		t.Fatalf("lines: %d %v", len(lines), err)
	}
	l1, l2, l3, l4, c1 := lines[0], lines[1], lines[2], lines[3], lines[4]
	if l1.Kind != LineKindLine || l1.Number != 1 || l1.Code != "3612000000100" || l1.Description != "Silla de roble" || l1.Unit != "Unid" ||
		*l1.Quantity != 100 || *l1.UnitPrice != 1000 || l1.Amount != 100000 || l1.Tax != 13000 || l1.Total != 113000 ||
		l1.TaxCode != "01" || l1.TaxRateCode != "08" || *l1.TaxRate != 13 {
		t.Fatalf("line 1: %+v", l1)
	}
	if l2.Discount != 20000 || l2.Amount != 200000 || l2.Tax != 26000 {
		t.Fatalf("line 2 (discount): %+v", l2)
	}
	if *l3.TaxRate != 1 || l3.TaxRateCode != "02" || l3.Tax != 100 {
		t.Fatalf("line 3 (1 %%): %+v", l3)
	}
	if l4.Tax != 0 || l4.Amount != 50000 || *l4.TaxRate != 13 {
		t.Fatalf("line 4 (exempt): %+v", l4)
	}
	if c1.Kind != LineKindCharge || c1.Number != 1 || c1.Code != "04" || c1.Description != "Transporte" || c1.Amount != 5000 || c1.Tax != 0 || c1.Quantity != nil {
		t.Fatalf("charge: %+v", c1)
	}
}

func TestParseDocumentLines43(t *testing.T) {
	lines, err := ParseDocumentLines(latin1(factura43))
	if err != nil || len(lines) != 3 {
		t.Fatalf("lines: %d %v", len(lines), err)
	}
	l1, l2, c1 := lines[0], lines[1], lines[2]
	// 4.3: Codigo (CABYS), CodigoTarifa, no ImpuestoNeto -> tax minus exemption.
	if l1.Code != "8111100000100" || l1.Description != "Asesoría técnica" || l1.Amount != 45000 || l1.Tax != 2925 || l1.TaxRateCode != "08" || l1.Discount != 5000 {
		t.Fatalf("line 1: %+v", l1)
	}
	// Without NumeroLinea and SubTotal: the position, MontoTotal - discounts, no tax.
	if l2.Number != 2 || l2.Amount != 100 || l2.Tax != 0 || l2.TaxRate != nil {
		t.Fatalf("line 2: %+v", l2)
	}
	if c1.Description != "Servicio 10%" || c1.Code != "06" || c1.Amount != 4500 {
		t.Fatalf("charge (NombreTercero when Detalle is empty): %+v", c1)
	}
}

func TestParseDocumentLinesErrors(t *testing.T) {
	for xmlText, want := range map[string]string{
		"not xml": "could not be read",
		"<MensajeHacienda><Clave>1</Clave></MensajeHacienda>":       "not an electronic document",
		"<FacturaElectronica><Clave>1</Clave></FacturaElectronica>": "has no items",
	} {
		if _, err := ParseDocumentLines([]byte(xmlText)); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("%q: want %q, got %v", xmlText, want, err)
		}
	}
	// Repeated NumeroLinea: the next free number.
	lines, err := ParseDocumentLines([]byte(`<NotaCreditoElectronica><DetalleServicio>` +
		`<LineaDetalle><NumeroLinea>1</NumeroLinea><SubTotal>10</SubTotal></LineaDetalle>` +
		`<LineaDetalle><NumeroLinea>1</NumeroLinea><SubTotal>20</SubTotal></LineaDetalle></DetalleServicio></NotaCreditoElectronica>`))
	if err != nil || lines[0].Number != 1 || lines[1].Number != 2 {
		t.Fatalf("repeated numbers: %+v %v", lines, err)
	}
}

func f(v float64) *float64 { return &v }

// Document of the v4.4 sample: 404 100 (tax 39 100).
var doc404 = &invoicereceived.ReceivedDocumentS{Total: f(404100), TotalTax: f(39100)}

func sampleLines(t *testing.T) []DocumentLine {
	lines, err := ParseDocumentLines([]byte(factura44))
	if err != nil {
		t.Fatal(err)
	}
	return lines
}

func TestAcceptLinesExample(t *testing.T) {
	lines := sampleLines(t)
	// The example: line 1 at 1 % (1 of 100 chairs), line 2 at 50 %, line 3 not.
	accepted, amount, tax, err := acceptLines(doc404, lines, []LineChoice{
		{Kind: "LINE", Number: 1, Quantity: f(1)},
		{Kind: "line", Number: 2, Percent: f(50)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if *amount != "101000.00000" || *tax != "13130.00000" || len(accepted) != 2 {
		t.Fatalf("totals: %s %s %d", *amount, *tax, len(accepted))
	}
	a1, a2 := accepted[0], accepted[1]
	if a1.AcceptedPercent != 1 || *a1.AcceptedQuantity != 1 || a1.AcceptedAmount != 1000 || a1.AcceptedTax != 130 {
		t.Fatalf("line 1: %+v", a1)
	}
	if a2.AcceptedPercent != 50 || *a2.AcceptedQuantity != 2 || a2.AcceptedAmount != 100000 || a2.AcceptedTax != 13000 {
		t.Fatalf("line 2: %+v", a2)
	}
	// Each item keeps its own tax: 1 % rice + exempt computer + half of the transport.
	_, amount, tax, err = acceptLines(doc404, lines, []LineChoice{
		{Number: 3, Percent: f(100)}, {Number: 4, Percent: f(100)}, {Kind: "CHARGE", Number: 1, Percent: f(50)},
	})
	if err != nil || *amount != "62500.00000" || *tax != "100.00000" {
		t.Fatalf("mixed taxes: %v %v %v", *amount, *tax, err)
	}
	// Rounding to 5 decimals: a third of 100 000.
	accepted, amount, _, err = acceptLines(doc404, lines, []LineChoice{{Number: 1, Percent: f(33.333333)}})
	if err != nil || *amount != "33333.33000" || accepted[0].AcceptedPercent != 33.33333 || *accepted[0].AcceptedQuantity != 33.33333 {
		t.Fatalf("rounding: %v %+v %v", *amount, accepted[0], err)
	}
}

func TestAcceptLinesRules(t *testing.T) {
	lines := sampleLines(t)
	all := []LineChoice{}
	all = all[:0]
	for _, l := range lines {
		all = append(all, LineChoice{Kind: l.Kind, Number: l.Number, Percent: f(100)})
	}
	zero := append(append([]DocumentLine{}, lines...), DocumentLine{Kind: LineKindLine, Number: 9, Description: "Regalo"})
	cases := []struct {
		lines   []DocumentLine
		doc     *invoicereceived.ReceivedDocumentS
		choices []LineChoice
		want    string
	}{
		{lines, doc404, nil, "choose at least one item"},
		{lines, doc404, []LineChoice{{Number: 7, Percent: f(10)}}, "line 7 does not exist"},
		{lines, doc404, []LineChoice{{Kind: "CHARGE", Number: 2, Percent: f(10)}}, "other charge 2 does not exist"},
		{lines, doc404, []LineChoice{{Number: 1, Percent: f(10)}, {Number: 1, Percent: f(20)}}, "chosen twice"},
		{lines, doc404, []LineChoice{{Number: 1, Percent: f(0)}}, "more than 0 and at most 100"},
		{lines, doc404, []LineChoice{{Number: 1, Percent: f(100.5)}}, "more than 0 and at most 100"},
		{lines, doc404, []LineChoice{{Number: 1, Quantity: f(0)}}, "quantity must be more than 0 and at most 100"},
		{lines, doc404, []LineChoice{{Number: 2, Quantity: f(5)}}, "at most 4"},
		{lines, doc404, []LineChoice{{Number: 2}}, "write the accepted quantity or percent"},
		{lines, doc404, []LineChoice{{Number: 1, Percent: f(0.000001)}}, "too small"},
		{lines, doc404, all, "every item is accepted at 100 %: use accepted (05)"},
		{zero, doc404, []LineChoice{{Number: 9, Percent: f(50)}}, "add 0"},
		{lines, &invoicereceived.ReceivedDocumentS{Total: f(100000)}, []LineChoice{{Number: 1, Percent: f(100)}}, "less than the total of the document (100000.00)"},
	}
	for i, c := range cases {
		_, _, _, err := acceptLines(c.doc, c.lines, c.choices)
		if err == nil || !strings.HasPrefix(err.Error(), "invalid") || !strings.Contains(err.Error(), c.want) {
			t.Fatalf("case %d: want %q, got %v", i, c.want, err)
		}
	}
	// Every item at 100 % except one at 99 % is still partial.
	all[0].Percent = f(99)
	if _, _, _, err := acceptLines(doc404, lines, all); err != nil {
		t.Fatalf("99 %%: %v", err)
	}
	// 05: every item at 100 %.
	full := fullLines(lines)
	if len(full) != 5 || full[1].AcceptedPercent != 100 || *full[1].AcceptedQuantity != 4 || full[1].AcceptedTax != 26000 || full[4].AcceptedQuantity != nil {
		t.Fatalf("full: %+v", full)
	}
}
