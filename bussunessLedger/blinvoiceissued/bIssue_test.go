package blinvoiceissued

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Tests of the pure rules of the issued documents (invsys #21). The XML test
// validates every document type against the official v4.4 XSD files when
// xmllint and the XSD folder are available (INVSYS_XSD_DIR = folder with
// 2026/v4.4/*.xsd and xmldsig-core-schema.xsd); otherwise it is skipped.

func TestNumberUnits(t *testing.T) {
	cases := []struct {
		in       Number
		decimals int
		want     int64
	}{
		{"12.5", 5, 1250000}, {"0.000005", 5, 1}, {"0.000004", 5, 0}, {"1e-7", 5, 0},
		{"2.0005", 3, 2001}, {"", 5, 0}, {"-1.5", 0, -2}, {"13", 2, 1300},
	}
	for _, c := range cases {
		got, err := c.in.units(c.decimals)
		if err != nil || got != c.want {
			t.Errorf("%q.units(%d) = %d, %v; want %d", c.in, c.decimals, got, err, c.want)
		}
	}
	if _, err := Number("abc").units(5); err == nil {
		t.Error("abc should fail")
	}
	if got := money(1250000); got != "12.50000" {
		t.Errorf("money = %s", got)
	}
	if got := rateText(50); got != "0.5" {
		t.Errorf("rateText = %s", got)
	}
	if got := percentText(1000000); got != "10" {
		t.Errorf("percentText = %s", got)
	}
}

func TestCalculate(t *testing.T) {
	lines := []lineData{
		// 3 x 1000.00 - 100 discount, 13 % -> base 2900, tax 377
		{Description: "Servicio", IsService: true, Quantity: 3000, UnitPrice: 100000000, Discount: 10000000, RateCode: "08"},
		// 2.5 x 10.33333 at 0 % exempt
		{Description: "Producto", Quantity: 2500, UnitPrice: 1033333, RateCode: "10"},
		// 1 x 100 at 1 %
		{Description: "Canasta", Quantity: 1000, UnitPrice: 10000000, RateCode: "02"},
	}
	percent := int64(10 * percentScale)
	charges := []chargeData{{Type: "06", Description: "Servicio 10%", Percent: &percent}, {Type: "99", Description: "Envio", Amount: 500000}}
	calc, calcCharges, s, err := calculate(lines, charges)
	if err != nil {
		t.Fatal(err)
	}
	if calc[0].Amount != 300000000 || calc[0].Subtotal != 290000000 || calc[0].Tax != 37700000 || calc[0].Total != 327700000 {
		t.Errorf("line 1 = %+v", calc[0])
	}
	// 2.5 x 10.33333 = 25.833325
	if calc[1].Amount != 2583333 || calc[1].Tax != 0 {
		t.Errorf("line 2 amount = %d tax %d", calc[1].Amount, calc[1].Tax)
	}
	if s.ServTaxed != 300000000 || s.GoodsExempt != 2583333 || s.GoodsTaxed != 10000000 {
		t.Errorf("summary groups = %+v", s)
	}
	if s.Sale != 312583333 || s.Discount != 10000000 || s.Net != 302583333 {
		t.Errorf("sale %d discount %d net %d", s.Sale, s.Discount, s.Net)
	}
	if s.Tax != 37700000+100000 {
		t.Errorf("tax = %d", s.Tax)
	}
	// 10 % of 3025.83333 = 302.583333 -> 302.58333
	if calcCharges[0].Amount != 30258333 || calcCharges[1].Amount != 500000 || s.OtherCharges != 30758333 {
		t.Errorf("charges = %+v / %d", calcCharges, s.OtherCharges)
	}
	if s.Total != s.Net+s.Tax+s.OtherCharges {
		t.Errorf("total = %d", s.Total)
	}
	if len(s.Taxes) != 3 || s.Taxes[0].RateCode != "02" || s.Taxes[2].RateCode != "10" {
		t.Errorf("tax breakdown = %+v", s.Taxes)
	}
	if _, _, _, err := calculate([]lineData{{Quantity: 1000, UnitPrice: 100, Discount: 200, RateCode: "08"}}, nil); err == nil {
		t.Error("a discount bigger than the amount must fail")
	}
}

func TestConsecutiveAndKey(t *testing.T) {
	consecutive, err := buildConsecutive("001", "00001", "01", 25)
	if err != nil || consecutive != "00100001010000000025" {
		t.Fatalf("consecutive = %s, %v", consecutive, err)
	}
	at := time.Date(2026, 12, 2, 23, 30, 0, 0, time.UTC) // 17:30 in Costa Rica
	key, err := buildKey(at, "3101999999", consecutive, "12345678")
	if err != nil {
		t.Fatal(err)
	}
	want := "506" + "021226" + "003101999999" + consecutive + "1" + "12345678"
	if key != want || len(key) != 50 {
		t.Errorf("key = %s (%d)", key, len(key))
	}
	if _, err := buildConsecutive("01", "00001", "01", 1); err == nil {
		t.Error("a branch of 2 digits must fail")
	}
	if got := xmlDateTime(at); got != "2026-12-02T17:30:00-06:00" {
		t.Errorf("xmlDateTime = %s", got)
	}
	code, err := newSecurityCode()
	if err != nil || len(code) != 8 || !digitsOnly(code) {
		t.Errorf("security code = %q", code)
	}
}

func TestRules(t *testing.T) {
	if !typeAllowed("HACIENDA", "08") || typeAllowed("HACIENDA", "IN") || !typeAllowed("NO_ELECTRONIC", "03") || typeAllowed("NO_ELECTRONIC", "01") {
		t.Error("typeAllowed")
	}
	if purposeOf("03", "01") != "ANNULMENT" || purposeOf("03", "13") != "ANNULMENT" || purposeOf("01", "15") != "REPLACEMENT" ||
		purposeOf("04", "16") != "REPLACEMENT" || purposeOf("03", "15") != "NORMAL" || purposeOf("01", "04") != "NORMAL" {
		t.Error("purposeOf")
	}
	cases := []struct{ original, newType, code, category, want string }{
		{"01", "03", "01", "SALE", "01"},
		{"04", "01", "15", "SALE", "04"},
		{"01", "01", "16", "SALE", "10"},
		{"08", "03", "01", "PURCHASE", "17"},
		{"08", "02", "04", "PURCHASE", "18"},
		{"08", "08", "15", "PURCHASE", "15"},
		{"09", "03", "01", "EXPORT", "19"},
		{"09", "09", "15", "EXPORT", "12"},
		{"03", "02", "04", "PURCHASE", "17"},
		{"IN", "03", "01", "SALE", "99"},
	}
	for _, c := range cases {
		if got := referenceTypeFor(c.original, c.newType, c.code, c.category); got != c.want {
			t.Errorf("referenceTypeFor(%v) = %s", c, got)
		}
	}
	if !sameFamily("04", "01") || sameFamily("01", "09") || !sameFamily("08", "08") {
		t.Error("sameFamily")
	}
	if categoryFor("03", nil, "17") != "PURCHASE" || categoryFor("02", nil, "19") != "EXPORT" || categoryFor("01", nil, "") != "SALE" {
		t.Error("categoryFor")
	}
	digits, sequence := consecutiveType("IN", false)
	if digits != "00" || sequence != "IN" {
		t.Error("consecutiveType IN")
	}
	if digits, sequence = consecutiveType("03", false); digits != "03" || sequence != "IN03" {
		t.Error("consecutiveType internal note")
	}
}

func TestPlanPeriod(t *testing.T) {
	now := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC) // still November 30 in Costa Rica
	start := planPeriodStart("MONTH", nil, now)
	if start.Format("2006-01-02") != "2026-11-01" {
		t.Errorf("month start = %s", start)
	}
	began := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)
	if s := planPeriodStart("TOTAL", &began, now); s.Format("2006-01-02") != "2026-11-19" && s.Format("2006-01-02") != "2026-11-20" {
		t.Errorf("total start = %s", s)
	}
	ended := time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)
	if !planEnded(&ended, now) || planEnded(nil, now) {
		t.Error("planEnded")
	}
}

func TestSplitPhone(t *testing.T) {
	cases := [][3]string{{"506", "8888-7777", "88887777"}, {"506", "+506 8888 7777", "88887777"}, {"1", "(305) 555-1234", "3055551234"}, {"506", "12", ""}}
	for _, c := range cases {
		_, got := splitPhone(c[0], c[1])
		if got != c[2] {
			t.Errorf("splitPhone(%s, %s) = %s", c[0], c[1], got)
		}
	}
}

// sampleDoc is a document of each type for the XSD check.
func sampleDoc(documentType, category string) docData {
	company := party{Name: "Mi Empresa S.A.", IDType: "02", ID: "3101999999", CommercialName: "Mi Empresa",
		Province: "1", Canton: "01", District: "01", OtherAddress: "100 m norte del parque", PhoneCountry: "506", Phone: "22223333",
		Emails: []string{"facturas@miempresa.cr"}, Activity: "6209.0"}
	customer := &party{Name: "Cliente Ejemplo", IDType: "01", ID: "109990999", Emails: []string{"cliente@correo.cr"}, Activity: "4711.0",
		Province: "2", Canton: "01", District: "02", OtherAddress: "Frente a la escuela"}
	if documentType == TypeExport {
		customer = &party{Name: "Foreign Buyer LLC", IDType: "05", ID: "P1234567", ForeignAddress: "123 Main St, Miami, FL", Emails: []string{"buyer@example.com"}}
	}
	lines := []lineData{
		{Cabys: "8314100000000", Code: "SERV-1", Description: "Servicio de desarrollo", Unit: "Sp", IsService: true, Quantity: 2000, UnitPrice: 5000000000, Discount: 10000000, RateCode: "08"},
		{Cabys: "4321000000000", Description: "Producto exento", Unit: "Unid", Quantity: 1500, UnitPrice: 1000000, RateCode: "10", Tariff: "123456789012"},
	}
	if documentType == TypeExport {
		lines[0].RateCode = "01"
	}
	percent := int64(10 * percentScale)
	charges := []chargeData{{Type: "06", Description: "Impuesto de servicio", Percent: &percent}, {Type: "99", TypeName: "Cargo de envio", Description: "Envio", Amount: 250000000}}
	calc, calcCharges, s, err := calculate(lines, charges)
	if err != nil {
		panic(err)
	}
	d := docData{
		Type: documentType, Category: category, Key: strings.Repeat("5", 50), Consecutive: "00100001" + documentType + "0000000001",
		IssuedAt: time.Date(2026, 12, 2, 16, 0, 0, 0, time.UTC), ProviderID: "114440555",
		Parties: partiesView{Company: company, Counterpart: customer}, SaleCondition: "02", CreditDays: intPtr(30),
		PaymentMethod: "04", Currency: "USD", ExchangeRate: 51250000, Lines: calc, Charges: calcCharges, Summary: s,
		Notes: "Gracias por su compra",
	}
	switch documentType {
	case TypeCreditNote, TypeDebitNote:
		d.Reference = &referenceData{Type: "01", Number: strings.Repeat("4", 50), Date: d.IssuedAt.Add(-48 * time.Hour), Code: "01", Reason: "Anulación por error"}
	case TypePurchase:
		d.Parties.Counterpart = &party{Name: "Proveedor Pequeño", IDType: "01", ID: "108880888", ForeignAddress: ""}
		d.Reference = &referenceData{Type: "99", TypeOther: "Recibo del proveedor", Number: "R-15", Date: d.IssuedAt.Add(-24 * time.Hour), Code: "04", Reason: "Compra a proveedor sin factura electrónica"}
		d.SaleCondition = "01"
		d.CreditDays = nil
	case TypeInvoice:
		d.Reference = &referenceData{Type: "10", Number: strings.Repeat("3", 50), Date: d.IssuedAt.Add(-24 * time.Hour), Code: "16", Reason: "Sustituye comprobante rechazado"}
	}
	return d
}

func intPtr(v int) *int { return &v }

func TestXMLAgainstXSD(t *testing.T) {
	dir := os.Getenv("INVSYS_XSD_DIR")
	if dir == "" {
		t.Skip("INVSYS_XSD_DIR not set (folder of the official Hacienda XSD files)")
	}
	if _, err := exec.LookPath("xmllint"); err != nil {
		t.Skip("xmllint not installed")
	}
	if _, err := os.Stat(filepath.Join(dir, "2026", "v4.4")); err != nil {
		t.Skip("XSD folder not found (INVSYS_XSD_DIR)")
	}
	// The XML is validated before it is signed: a copy of the XSD without
	// the required signature.
	tmp := t.TempDir()
	if err := os.MkdirAll(filepath.Join(tmp, "2026", "v4.4"), 0o755); err != nil {
		t.Fatal(err)
	}
	dsig, err := os.ReadFile(filepath.Join(dir, "xmldsig-core-schema.xsd"))
	if err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(tmp, "xmldsig-core-schema.xsd"), dsig, 0o644)

	files := map[string]string{
		TypeInvoice: "FacturaElectronica_V4.4.xsd", TypeTicket: "TiqueteElectronico_V4.4.xsd",
		TypeCreditNote: "NotaCreditoElectronica_V4.4.xsd", TypeDebitNote: "NotaDebitoElectronica_V4.4.xsd",
		TypePurchase: "FacturaElectronicaCompra_V4.4.xsd", TypeExport: "FacturaElectronicaExportacion_V4.4.xsd",
	}
	for documentType, file := range files {
		schema, err := os.ReadFile(filepath.Join(dir, "2026", "v4.4", file))
		if err != nil {
			t.Fatal(err)
		}
		patched := strings.Replace(string(schema), `ref="ds:Signature" minOccurs="1"`, `ref="ds:Signature" minOccurs="0"`, 1)
		schemaPath := filepath.Join(tmp, "2026", "v4.4", file)
		_ = os.WriteFile(schemaPath, []byte(patched), 0o644)

		category := CategorySale
		if documentType == TypePurchase {
			category = CategoryPurchase
		}
		if documentType == TypeExport {
			category = CategoryExport
		}
		content, err := buildXML(sampleDoc(documentType, category))
		if err != nil {
			t.Fatalf("%s: %v", documentType, err)
		}
		xmlPath := filepath.Join(tmp, documentType+".xml")
		_ = os.WriteFile(xmlPath, content, 0o644)
		out, err := exec.Command("xmllint", "--noout", "--schema", schemaPath, xmlPath).CombinedOutput()
		if err != nil {
			t.Errorf("%s does not validate:\n%s\n%s", documentType, out, content)
		}
	}
}
