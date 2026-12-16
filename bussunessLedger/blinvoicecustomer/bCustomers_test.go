package blinvoicecustomer

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/milbertk/invsys/bussunessLedger/blinvoicecompany"
	"github.com/milbertk/invsys/dataBasesLedger/invoicecustomer"
)

// invsys #11 (2026-11-27): customers rules and Hacienda taxpayer search.

const (
	modeHacienda = blinvoicecompany.BillingModeHacienda
	modeSimple   = blinvoicecompany.BillingModeNoElectronic
)

func days(v int) *int { return &v }

func haciendaCustomer() CustomerInput {
	return CustomerInput{
		IdentificationType:   "1",
		IdentificationNumber: "1-1234-0567",
		Name:                 "  María   Rodríguez Mora ",
		Email:                " Maria.Rodriguez@Example.com ",
		CopyEmail:            "conta@example.com",
		Phone:                "8888-1234",
		ProvinceCode:         "1",
		CantonCode:           "1",
		DistrictCode:         "1",
		OtherAddress:         "  Barrio Escalante, casa 12 ",
		EconomicActivityCode: "561001",
		DefaultSaleCondition: "2",
		DefaultCreditDays:    days(30),
	}
}

func TestNormalizeIdentification(t *testing.T) {
	ok := map[[2]string][2]string{
		{"1", "1-1234-0567"}:   {"01", "112340567"},
		{"02", "3-101-123456"}: {"02", "3101123456"},
		{"02", "3-101-A00001"}: {"02", "3101A00001"}, // #29: new legal persons can have letters
		{"02", "3-101-a0b0c1"}: {"02", "3101A0B0C1"},
		{"03", "123456789012"}: {"03", "123456789012"},
		{"03", "12345678901"}:  {"03", "12345678901"},
		{"04", "1234567890"}:   {"04", "1234567890"},
		{"05", " ab 123456 "}:  {"05", "AB123456"},
		{"06", "P-998877"}:     {"06", "P-998877"},
	}
	for in, want := range ok {
		gotType, gotNumber, err := NormalizeIdentification(in[0], in[1], "identification")
		if err != nil || gotType != want[0] || gotNumber != want[1] {
			t.Errorf("%v: got %q %q %v, want %v", in, gotType, gotNumber, err, want)
		}
	}
	bad := map[[2]string]string{
		{"07", "112340567"}:             "identificationType",
		{"01", ""}:                      "is required",
		{"01", "11234056"}:              "9 digits",
		{"01", "0112340567"}:            "without the 0",
		{"02", "31011234567"}:           "10 digits",
		{"02", "3-1A1-000001"}:          "cédula jurídica",
		{"02", "3101-A0000"}:            "cédula jurídica",
		{"03", "1234567890"}:            "11 or 12",
		{"01", "11234O567"}:             "digits only",
		{"05", "ABC*123"}:               "letters or digits",
		{"05", "123456789012345678901"}: "letters or digits",
		{"06", strings.Repeat("9", 21)}: "letters or digits",
		{"04", "123456789"}:             "10 digits",
	}
	for in, want := range bad {
		_, _, err := NormalizeIdentification(in[0], in[1], "identification")
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v: want an error with %q, got %v", in, want, err)
		}
	}
}

func TestNormalizeCustomerHacienda(t *testing.T) {
	c, err := NormalizeCustomer(haciendaCustomer(), modeHacienda)
	if err != nil {
		t.Fatalf("valid customer refused: %v", err)
	}
	if *c.IdentificationType != "01" || *c.IdentificationNumber != "112340567" || c.Name != "María Rodríguez Mora" {
		t.Fatalf("identification / name not normalized: %+v", c)
	}
	if *c.Email != "maria.rodriguez@example.com" || *c.CopyEmail != "conta@example.com" {
		t.Fatalf("emails not normalized: %v %v", *c.Email, *c.CopyEmail)
	}
	if *c.PhoneCountryCode != "506" || *c.Phone != "88881234" {
		t.Fatalf("phone not normalized: %v %v", *c.PhoneCountryCode, *c.Phone)
	}
	if *c.ProvinceCode != "1" || *c.CantonCode != "01" || *c.DistrictCode != "01" || *c.OtherAddress != "Barrio Escalante, casa 12" {
		t.Fatalf("address not normalized: %+v", c)
	}
	if c.DefaultSaleCondition != "02" || c.DefaultCreditDays == nil || *c.DefaultCreditDays != 30 || c.Status != "ACTIVE" {
		t.Fatalf("sale condition / status: %+v", c)
	}

	// Email is optional (the screen warns), only the copy -> becomes the main one.
	in := haciendaCustomer()
	in.Email = ""
	if c, err := NormalizeCustomer(in, modeHacienda); err != nil || *c.Email != "conta@example.com" || c.CopyEmail != nil {
		t.Fatalf("copy email alone must become the main one: %v %+v", err, c)
	}

	// Contado: the credit days are dropped.
	in = haciendaCustomer()
	in.DefaultSaleCondition = "01"
	if c, err := NormalizeCustomer(in, modeHacienda); err != nil || c.DefaultCreditDays != nil {
		t.Fatalf("contado must drop the credit days: %v %+v", err, c)
	}

	// Foreign customer (05): only the foreign address is kept.
	in = haciendaCustomer()
	in.IdentificationType, in.IdentificationNumber = "05", "X1234567"
	in.ForeignAddress = "1200 Brickell Ave, Miami, FL"
	c, err = NormalizeCustomer(in, modeHacienda)
	if err != nil || c.ProvinceCode != nil || c.OtherAddress != nil || c.ForeignAddress == nil {
		t.Fatalf("type 05 must keep only the foreign address: %v %+v", err, c)
	}

	cases := map[string]func(*CustomerInput){
		"ID is required":       func(in *CustomerInput) { in.IdentificationNumber = "" },
		"choose the ID type":   func(in *CustomerInput) { in.IdentificationType = "" },
		"3 to 100":             func(in *CustomerInput) { in.Name = "Al" },
		"name is required":     func(in *CustomerInput) { in.Name = "   " },
		"up to 100":            func(in *CustomerInput) { in.Name = strings.Repeat("a", 101) },
		"commercial name":      func(in *CustomerInput) { in.CommercialName = "AB" },
		"not a valid email":    func(in *CustomerInput) { in.Email = "maría@correo.cr" },
		"copyEmail is not":     func(in *CustomerInput) { in.CopyEmail = "no-at-sign" },
		"8 digits":             func(in *CustomerInput) { in.Phone = "888812" },
		"country code":         func(in *CustomerInput) { in.PhoneCountryCode, in.Phone = "1234", "5551234" },
		"5 to 250":             func(in *CustomerInput) { in.OtherAddress = "Casa" },
		"province, canton and": func(in *CustomerInput) { in.ProvinceCode, in.CantonCode, in.DistrictCode = "", "", "" },
		"does not exist":       func(in *CustomerInput) { in.CantonCode = "40" },
		"choose the district":  func(in *CustomerInput) { in.DistrictCode = "" },
		"barrio":               func(in *CustomerInput) { in.Neighborhood = "Sur" },
		"economic activity":    func(in *CustomerInput) { in.EconomicActivityCode = "56A" },
		"credit days":          func(in *CustomerInput) { in.DefaultCreditDays = nil },
		"1 to 999":             func(in *CustomerInput) { in.DefaultCreditDays = days(1000) },
		"sale condition code":  func(in *CustomerInput) { in.DefaultSaleCondition = "20" },
		"status must be":       func(in *CustomerInput) { in.Status = "DELETED" },
		"foreign address must": func(in *CustomerInput) {
			in.IdentificationType, in.IdentificationNumber, in.ForeignAddress = "05", "X1", "USA"
		},
	}
	for want, change := range cases {
		in := haciendaCustomer()
		change(&in)
		if _, err := NormalizeCustomer(in, modeHacienda); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: got %v", want, err)
		}
	}
}

func TestNormalizeCustomerSimple(t *testing.T) {
	// Only the name: valid without electronic invoice.
	c, err := NormalizeCustomer(CustomerInput{Name: "Al", OtherAddress: "Casa"}, modeSimple)
	if err != nil || c.IdentificationType != nil || c.IdentificationNumber != nil || *c.OtherAddress != "Casa" || c.ProvinceCode != nil {
		t.Fatalf("simple customer with only a name and a text address: %v %+v", err, c)
	}
	// The type alone (no number) means no ID.
	if c, err := NormalizeCustomer(CustomerInput{Name: "Ana", IdentificationType: "01"}, modeSimple); err != nil || c.IdentificationType != nil {
		t.Fatalf("type without number must be ignored: %v %+v", err, c)
	}
	// A typed ID is still checked.
	if _, err := NormalizeCustomer(CustomerInput{Name: "Ana", IdentificationType: "01", IdentificationNumber: "123"}, modeSimple); err == nil {
		t.Fatal("a wrong ID must be refused also without electronic invoice")
	}
	// Supplier flag kept.
	if c, _ := NormalizeCustomer(CustomerInput{Name: "Finca La Esperanza", IsSupplier: true}, modeSimple); !c.IsSupplier {
		t.Fatal("isSupplier must be kept")
	}
	// Length message without the Hacienda minimum.
	if _, err := NormalizeCustomer(CustomerInput{Name: "Ana", Neighborhood: strings.Repeat("b", 51)}, modeSimple); err == nil || !strings.Contains(err.Error(), "up to 50") {
		t.Fatalf("barrio message without Hacienda: %v", err)
	}
}

func TestViewNeedsIdentification(t *testing.T) {
	c, _ := NormalizeCustomer(CustomerInput{Name: "Cliente sin cédula"}, modeSimple)
	if !viewOf(*c, modeHacienda).NeedsIdentification || viewOf(*c, modeSimple).NeedsIdentification {
		t.Fatal("NeedsIdentification only in HACIENDA mode without ID")
	}
}

// ---- Hacienda taxpayer search -------------------------------------------

const sampleAE = `{"nombre":"DISTRIBUIDORA CENTRAL  SOCIEDAD ANONIMA","tipoIdentificacion":"02",
"regimen":{"codigo":1,"descripcion":"Régimen General"},
"situacion":{"moroso":"NO","omiso":"SI","estado":"Inscrito","administracionTributaria":"Grandes Contribuyentes"},
"actividades":[{"estado":"A","tipo":"P","codigo":"465001","descripcion":"VENTA AL POR MAYOR"},
{"estado":"I","tipo":"S","codigo":562100,"descripcion":"SERVICIO DE CATERING"}]}`

func TestParseTaxpayerAnswer(t *testing.T) {
	r, err := ParseTaxpayerAnswer("3101123456", []byte(sampleAE))
	if err != nil || !r.Found || r.Name != "DISTRIBUIDORA CENTRAL SOCIEDAD ANONIMA" || r.IdentificationType != "02" {
		t.Fatalf("parse: %v %+v", err, r)
	}
	if r.Moroso || !r.Omiso || r.Status != "Inscrito" || r.Regime != "Régimen General" {
		t.Fatalf("situation: %+v", r)
	}
	if len(r.Activities) != 2 || !r.Activities[0].Primary || !r.Activities[0].Active || r.Activities[1].Code != "562100" || r.Activities[1].Active {
		t.Fatalf("activities: %+v", r.Activities)
	}
	if r, _ := ParseTaxpayerAnswer("112340567", []byte(`{"code":404,"status":"Not Found"}`)); r.Found {
		t.Fatal(`{"code":404} must be "not found"`)
	}
	if r, _ := ParseTaxpayerAnswer("112340567", []byte(`{"nombre":"ANA MORA"}`)); r.IdentificationType != "01" {
		t.Fatalf("type by length: %+v", r)
	}
}

func useFakeTaxpayer(t *testing.T, handler http.HandlerFunc) {
	t.Helper()
	server := httptest.NewServer(handler)
	oldURL := taxpayerURLFor
	taxpayerURLFor = func() string { return server.URL }
	taxpayerMu.Lock()
	taxpayerCache = map[string]taxpayerCacheEntry{}
	taxpayerMu.Unlock()
	t.Cleanup(func() {
		taxpayerURLFor = oldURL
		taxpayerNowFn = time.Now
		server.Close()
	})
}

func TestFetchTaxpayerCacheAndErrors(t *testing.T) {
	var calls int32
	useFakeTaxpayer(t, func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		switch r.URL.Query().Get("identificacion") {
		case "3101123456":
			_, _ = w.Write([]byte(sampleAE))
		case "999999999":
			w.WriteHeader(http.StatusTooManyRequests)
		case "888888888":
			w.WriteHeader(http.StatusInternalServerError)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	r, err := fetchTaxpayer("3-101-123456")
	if err != nil || !r.Found || r.Cached {
		t.Fatalf("first query: %v %+v", err, r)
	}
	r, err = fetchTaxpayer("3101123456")
	if err != nil || !r.Cached || atomic.LoadInt32(&calls) != 1 {
		t.Fatalf("second query must come from the cache: %v %+v calls=%d", err, r, calls)
	}
	// The cache expires after 1 hour.
	taxpayerNowFn = func() time.Time { return time.Now().Add(2 * time.Hour) }
	if r, _ := fetchTaxpayer("3101123456"); r.Cached || atomic.LoadInt32(&calls) != 2 {
		t.Fatalf("expired entry must ask again (calls=%d)", calls)
	}
	taxpayerNowFn = time.Now

	if r, err := fetchTaxpayer("112340567"); err != nil || r.Found {
		t.Fatalf("404 = not found, no error: %v %+v", err, r)
	}
	if _, err := fetchTaxpayer("999999999"); !errors.Is(err, ErrTaxpayerBusy) {
		t.Fatalf("429 must be ErrTaxpayerBusy: %v", err)
	}
	if _, err := fetchTaxpayer("888888888"); !errors.Is(err, ErrTaxpayerUnavailable) {
		t.Fatalf("500 must be ErrTaxpayerUnavailable: %v", err)
	}
	for _, bad := range []string{"", "12345678", "1234567890123", "11234O567"} {
		if _, err := fetchTaxpayer(bad); !errors.Is(err, ErrTaxpayerQuery) {
			t.Errorf("%q must be ErrTaxpayerQuery: %v", bad, err)
		}
	}
}

func TestFetchTaxpayerOffline(t *testing.T) {
	useFakeTaxpayer(t, func(w http.ResponseWriter, r *http.Request) {})
	taxpayerURLFor = func() string { return "http://127.0.0.1:1" }
	if _, err := fetchTaxpayer("112340567"); !errors.Is(err, ErrTaxpayerUnavailable) {
		t.Fatalf("no connection must be ErrTaxpayerUnavailable: %v", err)
	}
}

// invsys #13 (2026-11-28): the other signs are optional; the XML gets a default.
func TestOtherAddressOptional(t *testing.T) {
	in := haciendaCustomer()
	in.OtherAddress = "   "
	c, err := NormalizeCustomer(in, modeHacienda)
	if err != nil || c.OtherAddress != nil || c.ProvinceCode == nil {
		t.Fatalf("address without other signs must be accepted (empty in the database): %v %+v", err, c)
	}
	if got := OtherAddressForXML(*c); got != DefaultOtherAddress {
		t.Fatalf("XML default: got %q", got)
	}
	if n := len([]rune(DefaultOtherAddress)); n < minHaciendaTextLength || n > maxOtherAddressLength {
		t.Fatalf("the default must fit Hacienda's 5..250: %d", n)
	}

	in.OtherAddress = "  Barrio Escalante,  casa 12 "
	c, _ = NormalizeCustomer(in, modeHacienda)
	if got := OtherAddressForXML(*c); got != "Barrio Escalante, casa 12" {
		t.Fatalf("typed other signs must go to the XML: %q", got)
	}

	// No Costa Rica address (or type 05): nothing for OtrasSenas.
	in = haciendaCustomer()
	in.ProvinceCode, in.CantonCode, in.DistrictCode, in.OtherAddress = "", "", "", ""
	c, err = NormalizeCustomer(in, modeHacienda)
	if err != nil || OtherAddressForXML(*c) != "" {
		t.Fatalf("customer without address: %v %+v", err, c)
	}

	// 1 to 4 characters are still refused (Hacienda's minimum is 5).
	in = haciendaCustomer()
	in.OtherAddress = "Casa"
	if _, err := NormalizeCustomer(in, modeHacienda); err == nil || !strings.Contains(err.Error(), "5 to 250") {
		t.Fatalf("short other signs: %v", err)
	}
}

// invsys #29: the receiver sent with a document updates only the data that came.
func TestMergeReceiver(t *testing.T) {
	text := func(v string) *string { return &v }
	saved := invoicecustomer.CustomerS{
		Name: "Old name", Email: text("old@x.com"), Phone: text("88887777"), PhoneCountryCode: text("506"),
		ProvinceCode: text("1"), CantonCode: text("01"), DistrictCode: text("01"), OtherAddress: text("Old address"),
		EconomicActivityCode: text("561001"), DefaultSaleCondition: "02", DefaultCreditDays: days(30),
		Status: "INACTIVE", IsSupplier: true,
	}
	mergeReceiver(&saved, invoicecustomer.CustomerS{Name: "New name", Email: text("new@x.com")})
	if saved.Name != "New name" || *saved.Email != "new@x.com" || *saved.Phone != "88887777" || *saved.OtherAddress != "Old address" ||
		*saved.EconomicActivityCode != "561001" || saved.DefaultSaleCondition != "02" || *saved.DefaultCreditDays != 30 ||
		saved.Status != "INACTIVE" || !saved.IsSupplier {
		t.Fatalf("merge changed what did not come: %+v", saved)
	}
	mergeReceiver(&saved, invoicecustomer.CustomerS{Name: "New name", ForeignAddress: text("Calle 5, Madrid")})
	if saved.ProvinceCode != nil || saved.OtherAddress != nil || *saved.ForeignAddress != "Calle 5, Madrid" {
		t.Fatalf("a foreign address replaces the Costa Rica one: %+v", saved)
	}
}

func TestIdentificationTypeOf(t *testing.T) {
	cases := map[string]string{
		"112340567": IDFisica, "1-1234-0567": IDFisica, "3-101-123456": IDJuridica, "3101A00001": IDJuridica,
		"155812345678": IDDimex, "15581234567": IDDimex, "": "", "12345": "", "AB123": "",
	}
	for in, want := range cases {
		if got := IdentificationTypeOf(in); got != want {
			t.Errorf("IdentificationTypeOf(%q) = %q, want %q", in, got, want)
		}
	}
}
