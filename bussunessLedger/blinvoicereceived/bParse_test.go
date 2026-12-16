package blinvoicereceived

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"strings"
	"testing"
)

// Test data (invsys #15). Keys: country 506 + date + issuer (12) +
// consecutive (branch 001, terminal 00001, TYPE, number) + situation + code.
func testKey(docType, number string) string {
	return "506" + "011225" + "003101123456" + "00100001" + docType + number + "1" + "00000001"
}

func testFE(key, receiverID string) string {
	receiver := ""
	if receiverID != "" {
		receiver = `<Receptor><Nombre>Mi Empresa S.A.</Nombre><Identificacion><Tipo>02</Tipo><Numero>` + receiverID +
			`</Numero></Identificacion><CorreoElectronico>compras@miempresa.cr</CorreoElectronico></Receptor>`
	}
	return `<?xml version="1.0" encoding="utf-8"?>
<FacturaElectronica xmlns="https://cdn.comprobanteselectronicos.go.cr/xml-schemas/v4.4/facturaElectronica" xmlns:ds="http://www.w3.org/2000/09/xmldsig#">
  <Clave>` + key + `</Clave>
  <ProveedorSistemas>3101123456</ProveedorSistemas>
  <CodigoActividadEmisor>620100</CodigoActividadEmisor>
  <NumeroConsecutivo>` + key[21:41] + `</NumeroConsecutivo>
  <FechaEmision>2025-12-01T10:15:00-06:00</FechaEmision>
  <Emisor><Nombre>Distribuidora Central S.A.</Nombre><Identificacion><Tipo>02</Tipo><Numero>3101123456</Numero></Identificacion><CorreoElectronico>facturas@central.cr</CorreoElectronico></Emisor>
  ` + receiver + `
  <CondicionVenta>01</CondicionVenta>
  <ResumenFactura><CodigoTipoMoneda><CodigoMoneda>USD</CodigoMoneda><TipoCambio>505.12</TipoCambio></CodigoTipoMoneda><TotalImpuesto>13.00000</TotalImpuesto><TotalComprobante>113.00000</TotalComprobante></ResumenFactura>
  <ds:Signature><ds:SignedInfo/></ds:Signature>
</FacturaElectronica>`
}

func testMH(key, receiverID, mensaje string) string {
	return `<?xml version="1.0" encoding="UTF-8"?>
<MensajeHacienda xmlns="https://cdn.comprobanteselectronicos.go.cr/xml-schemas/v4.4/mensajeHacienda">
  <Clave>` + key + `</Clave>
  <NombreEmisor>Distribuidora Central S.A.</NombreEmisor>
  <TipoIdentificacionEmisor>02</TipoIdentificacionEmisor>
  <NumeroCedulaEmisor>3101123456</NumeroCedulaEmisor>
  <NombreReceptor>Mi Empresa S.A.</NombreReceptor>
  <TipoIdentificacionReceptor>02</TipoIdentificacionReceptor>
  <NumeroCedulaReceptor>` + receiverID + `</NumeroCedulaReceptor>
  <Mensaje>` + mensaje + `</Mensaje>
  <DetalleMensaje>Este comprobante fue aceptado en el ambiente de pruebas</DetalleMensaje>
  <MontoTotalImpuesto>13.00000</MontoTotalImpuesto>
  <TotalFactura>113.00000</TotalFactura>
</MensajeHacienda>`
}

var testPDF = []byte("%PDF-1.4\n1 0 obj << >> endobj\ntrailer << >>\n%%EOF\n")

func TestParseDocumentXML(t *testing.T) {
	key := testKey("01", "0000000123")
	x, err := parseHaciendaXML([]byte("\xEF\xBB\xBF" + testFE(key, "3101999999")))
	if err != nil {
		t.Fatal(err)
	}
	if x.Kind != xmlDocument || x.Key != key || x.DocumentType != "01" || x.Consecutive != key[21:41] {
		t.Fatalf("bad document: %+v", x)
	}
	if x.Issuer.ID != "3101123456" || x.Issuer.Name != "Distribuidora Central S.A." || x.Issuer.Email != "facturas@central.cr" {
		t.Fatalf("bad issuer: %+v", x.Issuer)
	}
	if x.Receiver == nil || x.Receiver.ID != "3101999999" {
		t.Fatalf("bad receiver: %+v", x.Receiver)
	}
	if x.Currency != "USD" || x.Total == nil || *x.Total != 113 || x.TotalTax == nil || *x.TotalTax != 13 || x.ExchangeRate == nil || *x.ExchangeRate != 505.12 {
		t.Fatalf("bad totals: %+v", x)
	}
	if x.IssueDate == nil || x.IssueDate.UTC().Hour() != 16 {
		t.Fatalf("bad date: %v", x.IssueDate)
	}
}

func TestParseTicketWithoutReceiver(t *testing.T) {
	key := testKey("04", "0000000077")
	x, err := parseHaciendaXML([]byte(strings.Replace(strings.Replace(testFE(key, ""), "FacturaElectronica", "TiqueteElectronico", 1), "</FacturaElectronica>", "</TiqueteElectronico>", 1)))
	if err != nil {
		t.Fatal(err)
	}
	if x.DocumentType != "04" || x.Receiver != nil {
		t.Fatalf("ticket: %+v", x)
	}
}

func TestParseHaciendaAnswer(t *testing.T) {
	key := testKey("01", "0000000123")
	for mensaje, want := range map[string]string{"1": "ACCEPTED", "3": "REJECTED", "9": "NONE"} {
		x, err := parseHaciendaXML([]byte(testMH(key, "3101999999", mensaje)))
		if err != nil {
			t.Fatal(err)
		}
		if x.Kind != xmlHacienda || x.HaciendaStatus != want || x.DocumentType != "01" || x.Receiver.ID != "3101999999" {
			t.Fatalf("mensaje %s: %+v", mensaje, x)
		}
	}
}

func TestParseLatin1AndOthers(t *testing.T) {
	key := testKey("03", "0000000009")
	doc := strings.Replace(testFE(key, "3101999999"), `encoding="utf-8"`, `encoding="ISO-8859-1"`, 1)
	doc = strings.Replace(doc, "FacturaElectronica", "NotaCreditoElectronica", 1)
	doc = strings.Replace(doc, "</FacturaElectronica>", "</NotaCreditoElectronica>", 1)
	doc = strings.Replace(doc, "Mi Empresa S.A.", "Compañía", 1)
	latin1 := []byte{}
	for _, r := range doc {
		latin1 = append(latin1, byte(r)) // every rune of the test is < 256
	}
	x, err := parseHaciendaXML(latin1)
	if err != nil {
		t.Fatal(err)
	}
	if x.Receiver.Name != "Compañía" || x.DocumentType != "03" {
		t.Fatalf("latin1: %+v", x.Receiver)
	}

	if x, err := parseHaciendaXML([]byte(`<MensajeReceptor><Clave>1</Clave></MensajeReceptor>`)); err != nil || x.Kind != xmlOther {
		t.Fatalf("receiver message must be ignored: %v %+v", err, x)
	}
	if _, err := parseHaciendaXML([]byte(strings.Replace(testFE(key, ""), key, "123", 1))); err == nil {
		t.Fatal("a bad key must fail")
	}
	if _, err := parseHaciendaXML([]byte("not xml at all")); err == nil {
		t.Fatal("not XML must fail")
	}
}

func TestSameIdentification(t *testing.T) {
	if !sameIdentification("003101999999", "3101999999") || !sameIdentification("3-101-999999", "3101999999") {
		t.Fatal("same ids")
	}
	if sameIdentification("3101999998", "3101999999") || sameIdentification("", "") {
		t.Fatal("different ids")
	}
}

// ---- e-mails -------------------------------------------------------------

type testPart struct {
	Name, Type string
	Data       []byte
}

func buildEmail(subject string, parts ...testPart) []byte {
	var b strings.Builder
	b.WriteString("From: Proveedor <facturas@central.cr>\r\nTo: compras@miempresa.cr\r\n")
	b.WriteString("Subject: " + subject + "\r\nDate: Mon, 01 Dec 2025 10:20:00 -0600\r\nMessage-ID: <abc@central.cr>\r\n")
	b.WriteString("MIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=\"XYZ\"\r\n\r\n")
	b.WriteString("--XYZ\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nAdjunto su factura.\r\n")
	for _, p := range parts {
		b.WriteString("--XYZ\r\nContent-Type: " + p.Type + "; name=\"" + p.Name + "\"\r\n")
		b.WriteString("Content-Disposition: attachment; filename=\"" + p.Name + "\"\r\nContent-Transfer-Encoding: base64\r\n\r\n")
		b.WriteString(base64.StdEncoding.EncodeToString(p.Data) + "\r\n")
	}
	b.WriteString("--XYZ--\r\n")
	return []byte(b.String())
}

func testSettings() Settings {
	return Settings{FirstDays: 30, MaxPerCheck: 50, MaxEmailBytes: 5 * 1024 * 1024, MaxFileBytes: 1024 * 1024, AllowInsecure: true}
}

func TestParseEmailFiles(t *testing.T) {
	key := testKey("01", "0000000123")
	raw := buildEmail("Factura electrónica 123",
		testPart{"FE-" + key + ".xml", "application/octet-stream", []byte(testFE(key, "3101999999"))},
		testPart{"Respuesta-" + key + ".xml", "text/xml", []byte(testMH(key, "3101999999", "1"))},
		testPart{"FE-" + key + ".pdf", "application/pdf", testPDF},
		testPart{"fake.pdf", "application/pdf", []byte("<html>not a pdf</html>")},
		testPart{"photo.jpg", "image/jpeg", []byte{0xFF, 0xD8, 0xFF}},
	)
	pe, err := parseEmail(raw, testSettings())
	if err != nil {
		t.Fatal(err)
	}
	if pe.Subject != "Factura electrónica 123" || !strings.Contains(pe.From, "facturas@central.cr") || pe.Date == nil || pe.MessageID != "abc@central.cr" {
		t.Fatalf("header: %+v", pe)
	}
	if len(pe.Files) != 3 {
		t.Fatalf("want 3 files (2 xml + 1 pdf), got %d: %+v", len(pe.Files), pe.Notes)
	}
	if len(pe.Notes) != 1 || !strings.Contains(pe.Notes[0], "not a valid PDF") {
		t.Fatalf("notes: %v", pe.Notes)
	}

	groups, pdfs, notes := groupFiles(pe.Files)
	if len(groups) != 1 || len(pdfs) != 1 || len(notes) != 0 {
		t.Fatalf("groups=%d pdfs=%d notes=%v", len(groups), len(pdfs), notes)
	}
	g := groups[0]
	if g.Doc == nil || g.Hac == nil || g.PDF == nil || g.receiverID() != "3101999999" {
		t.Fatalf("group: %+v", g)
	}
}

func TestParseEmailZipAndForwarded(t *testing.T) {
	key1 := testKey("01", "0000000201")
	key2 := testKey("02", "0000000202")
	var zipped bytes.Buffer
	zw := zip.NewWriter(&zipped)
	for name, data := range map[string][]byte{
		"docs/" + key1 + ".xml": []byte(testFE(key1, "3101999999")),
		key2 + ".xml":           []byte(strings.Replace(testFE(key2, "3101999999"), "FacturaElectronica", "NotaDebitoElectronica", 2)),
		key2 + ".pdf":           testPDF,
		"readme.txt":            []byte("ignored"),
	} {
		w, _ := zw.Create(name)
		_, _ = w.Write(data)
	}
	_ = zw.Close()
	inner := buildEmail("Factura reenviada", testPart{"facturas.zip", "application/zip", zipped.Bytes()})

	var outer strings.Builder
	outer.WriteString("From: jefe@miempresa.cr\r\nSubject: Fwd: Factura reenviada\r\nMIME-Version: 1.0\r\n")
	outer.WriteString("Content-Type: multipart/mixed; boundary=\"OUT\"\r\n\r\n--OUT\r\nContent-Type: text/plain\r\n\r\nVer adjunto\r\n")
	outer.WriteString("--OUT\r\nContent-Type: message/rfc822\r\nContent-Disposition: attachment; filename=\"original.eml\"\r\n\r\n")
	outer.Write(inner)
	outer.WriteString("\r\n--OUT--\r\n")

	pe, err := parseEmail([]byte(outer.String()), testSettings())
	if err != nil {
		t.Fatal(err)
	}
	if len(pe.Files) != 3 {
		t.Fatalf("want 3 files from the forwarded ZIP, got %d (%v)", len(pe.Files), pe.Notes)
	}
	groups, _, _ := groupFiles(pe.Files)
	if len(groups) != 2 {
		t.Fatalf("want 2 documents, got %d", len(groups))
	}
	for _, g := range groups {
		if g.Key == key2 && g.PDF == nil {
			t.Fatal("the PDF must join the document with its key in the name")
		}
		if g.Key == key1 && g.PDF != nil {
			t.Fatal("the PDF of key2 must not join key1")
		}
	}
}

func TestParseEmailLimits(t *testing.T) {
	s := testSettings()
	s.MaxFileBytes = 100
	key := testKey("01", "0000000300")
	pe, err := parseEmail(buildEmail("Grande", testPart{key + ".xml", "application/xml", []byte(testFE(key, "1"))}), s)
	if err != nil {
		t.Fatal(err)
	}
	if len(pe.Files) != 0 || len(pe.Notes) != 1 || !strings.Contains(pe.Notes[0], "bigger than") {
		t.Fatalf("too big file must be skipped: files=%d notes=%v", len(pe.Files), pe.Notes)
	}
	if got := safeName(`..\..\etc/pass"wd.xml`, "xml"); got != "passwd.xml" {
		t.Fatalf("safeName = %q", got)
	}
	if got := safeName("", "pdf"); got != "file.pdf" {
		t.Fatalf("safeName empty = %q", got)
	}
}
