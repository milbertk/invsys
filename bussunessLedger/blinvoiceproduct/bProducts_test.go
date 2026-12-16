package blinvoiceproduct

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/milbertk/invsys/bussunessLedger/blinvoicecompany"
)

// invsys #10 (2026-11-26): products catalog rules and CABYS search.

const (
	modeHacienda = blinvoicecompany.BillingModeHacienda
	modeSimple   = blinvoicecompany.BillingModeNoElectronic
)

func num(v float64) *float64 { return &v }

func haciendaInput() ProductInput {
	return ProductInput{
		Code:             " P-001 ",
		Description:      "  Café   molido 500 g ",
		ProductType:      "good",
		UnitOfMeasure:    "Unid",
		CabysCode:        "2399000000000",
		Currency:         "crc",
		SalePrice:        num(2260),
		PriceIncludesTax: true,
		IvaRateCode:      "08",
	}
}

func TestBillingModeOf(t *testing.T) {
	if BillingModeOf("CR", true) != modeHacienda || BillingModeOf(" cr ", true) != modeHacienda {
		t.Fatal("CR + Hacienda must be HACIENDA")
	}
	if BillingModeOf("CR", false) != modeSimple || BillingModeOf("US", true) != modeSimple || BillingModeOf("", false) != modeSimple {
		t.Fatal("everything else is NO_ELECTRONIC")
	}
}

func TestNetPrice(t *testing.T) {
	cases := []struct {
		price    float64
		includes bool
		rate     float64
		want     float64
	}{
		{1130, true, 13, 1000},
		{1130, false, 13, 1130},
		{100, true, 0, 100},
		{1000, true, 4, 961.53846},
		{10.5, true, 0.5, 10.44776},
	}
	for _, c := range cases {
		if got := NetPrice(c.price, c.includes, c.rate); got != c.want {
			t.Errorf("NetPrice(%v,%v,%v) = %v, want %v", c.price, c.includes, c.rate, got, c.want)
		}
	}
}

func TestNormalizeHacienda(t *testing.T) {
	p, err := NormalizeProduct(haciendaInput(), modeHacienda)
	if err != nil {
		t.Fatal(err)
	}
	if p.Code != "P-001" || p.Description != "Café molido 500 g" || p.ProductType != "GOOD" || p.Currency != "CRC" {
		t.Fatalf("not normalized: %+v", p)
	}
	if p.TaxCode == nil || *p.TaxCode != "01" || p.IvaRateCode == nil || *p.IvaRateCode != "08" || p.TaxRate != 13 {
		t.Fatalf("tax from the code: %+v", p)
	}
	if p.UnitPrice != 2000 || p.SalePrice != 2260 || p.Status != "ACTIVE" {
		t.Fatalf("prices/status: %+v", p)
	}
}

func TestNormalizeHaciendaErrors(t *testing.T) {
	cases := map[string]func(*ProductInput){
		"code is required":               func(i *ProductInput) { i.Code = "  " },
		"up to 20 characters":            func(i *ProductInput) { i.Code = strings.Repeat("x", 21) },
		"description is required":        func(i *ProductInput) { i.Description = "" },
		"3 to 200 characters":            func(i *ProductInput) { i.Description = "ab" },
		"CABYS code is required":         func(i *ProductInput) { i.CabysCode = "" },
		"CABYS code must have 13 digits": func(i *ProductInput) { i.CabysCode = "12345" },
		"not in Hacienda's list":         func(i *ProductInput) { i.UnitOfMeasure = "kg" }, // must be "Kg"
		"name of the unit":               func(i *ProductInput) { i.UnitOfMeasure = "Otros" },
		"VAT rate code":                  func(i *ProductInput) { i.IvaRateCode = "12" },
		"price is required":              func(i *ProductInput) { i.SalePrice = nil },
		"price must be between":          func(i *ProductInput) { i.SalePrice = num(-1) },
		"tariff code":                    func(i *ProductInput) { i.TariffCode = "1234" },
		"productType must be":            func(i *ProductInput) { i.ProductType = "OTHER" },
		"currency must be":               func(i *ProductInput) { i.Currency = "EUR" },
		"status must be":                 func(i *ProductInput) { i.Status = "DELETED" },
	}
	for want, change := range cases {
		input := haciendaInput()
		change(&input)
		_, err := NormalizeProduct(input, modeHacienda)
		if err == nil || !strings.Contains(err.Error(), want) || !strings.HasPrefix(err.Error(), "invalid product:") {
			t.Errorf("%s: got %v", want, err)
		}
	}
	// "Otros" with its name is fine; Kg (official spelling) is fine.
	input := haciendaInput()
	input.UnitOfMeasure, input.CommercialUnit = "Otros", "Caja"
	if _, err := NormalizeProduct(input, modeHacienda); err != nil {
		t.Fatal(err)
	}
	input.UnitOfMeasure, input.CommercialUnit = "Kg", ""
	input.TariffCode = "090111000000"
	if p, err := NormalizeProduct(input, modeHacienda); err != nil || *p.TariffCode != "090111000000" {
		t.Fatal(p, err)
	}
}

func TestNormalizeSimple(t *testing.T) {
	input := ProductInput{
		Code:             "SRV-1",
		Description:      "Consultoría por hora",
		ProductType:      "SERVICE",
		UnitOfMeasure:    "hora",  // free text
		IvaRateCode:      "08",    // ignored in this mode
		TaxRate:          num(13), // typed
		SalePrice:        num(1130),
		PriceIncludesTax: true,
	}
	p, err := NormalizeProduct(input, modeSimple)
	if err != nil {
		t.Fatal(err)
	}
	if p.TaxRate != 13 || p.TaxCode != nil || p.IvaRateCode != nil || p.UnitPrice != 1000 || p.UnitOfMeasure != "hora" || p.CabysCode != nil {
		t.Fatalf("simple mode: %+v", p)
	}
	input.TaxRate = nil
	if _, err := NormalizeProduct(input, modeSimple); err == nil || !strings.Contains(err.Error(), "tax % is required") {
		t.Fatalf("tax required: %v", err)
	}
	input.TaxRate = num(101)
	if _, err := NormalizeProduct(input, modeSimple); err == nil {
		t.Fatal("tax over 100 must fail")
	}
	input.TaxRate = num(7.25)
	input.CabysCode = "123" // format still checked when typed
	if _, err := NormalizeProduct(input, modeSimple); err == nil {
		t.Fatal("bad CABYS must fail in both modes")
	}
}

func TestCatalogs(t *testing.T) {
	if len(HaciendaUnits()) != 101 || !IsHaciendaUnit("Kg") || IsHaciendaUnit("kg") || !IsHaciendaUnit("Unid") || !IsHaciendaUnit("m²") {
		t.Fatal("Hacienda units list")
	}
	if len(IvaRates) != 11 || IvaRates["09"] != 0.5 || IvaRates["08"] != 13 || IvaRates["07"] != 8 {
		t.Fatal("IVA codes 01..11")
	}
	for rate, want := range map[float64]string{13: "08", 4: "04", 2: "03", 1: "02", 0.5: "09", 0: "", 8: ""} {
		if got := IvaCodeForRate(rate); got != want {
			t.Errorf("IvaCodeForRate(%v) = %q, want %q", rate, got, want)
		}
	}
}

func TestParseCabysAnswer(t *testing.T) {
	list := `[{"codigo":"2399000000000","descripcion":"Pan","impuesto":2,"categorias":["a","b"]},
	          {"codigo":"8314000000000","descripcion":"Software","impuesto":"13"},
	          {"codigo":"bad","descripcion":"x","impuesto":13}]`
	items, err := ParseCabysAnswer([]byte(list))
	if err != nil || len(items) != 2 {
		t.Fatalf("list: %v %v", items, err)
	}
	if items[0].IvaRateCode != "03" || items[0].IsService || len(items[0].Categories) != 2 {
		t.Fatalf("item 0: %+v", items[0])
	}
	if items[1].TaxRate != 13 || items[1].IvaRateCode != "08" || !items[1].IsService {
		t.Fatalf("item 1: %+v", items[1])
	}
	wrapped := `{"total":1,"cantidad":1,"cabys":[{"codigo":"0111000000000","descripcion":"Arroz","impuesto":1}]}`
	items, err = ParseCabysAnswer([]byte(wrapped))
	if err != nil || len(items) != 1 || items[0].IvaRateCode != "02" {
		t.Fatalf("wrapped: %v %v", items, err)
	}
	if _, err := ParseCabysAnswer([]byte("<html>")); err == nil {
		t.Fatal("html must fail")
	}
}

func TestSearchCabys(t *testing.T) {
	var calls int32
	var lastQuery string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		lastQuery = r.URL.RawQuery
		switch {
		case r.URL.Query().Get("q") == "limite":
			w.WriteHeader(http.StatusTooManyRequests)
		case r.URL.Query().Get("q") == "caido":
			w.WriteHeader(http.StatusBadGateway)
		case r.URL.Query().Get("codigo") == "9999999999999":
			w.WriteHeader(http.StatusNotFound)
		default:
			_, _ = w.Write([]byte(`[{"codigo":"2399000000000","descripcion":"Pan","impuesto":2}]`))
		}
	}))
	defer server.Close()
	t.Setenv("HACIENDA_CABYS_URL", server.URL)
	cabysMu.Lock()
	cabysCache = map[string]cabysCacheEntry{}
	cabysMu.Unlock()

	res, err := SearchCabys("  pan   dulce ", 0)
	if err != nil || res.Count != 1 || res.Cached || !strings.Contains(lastQuery, "q=pan+dulce") || !strings.Contains(lastQuery, "top=20") {
		t.Fatalf("search: %+v %v %s", res, err, lastQuery)
	}
	res, err = SearchCabys("PAN DULCE", 0) // same words: from the cache
	if err != nil || !res.Cached || atomic.LoadInt32(&calls) != 1 {
		t.Fatalf("cache: %+v %v calls=%d", res, err, calls)
	}
	if _, err := SearchCabys("2399000000000", 0); err != nil || !strings.Contains(lastQuery, "codigo=2399000000000") {
		t.Fatalf("code lookup: %v %s", err, lastQuery)
	}
	if res, err := SearchCabys("9999999999999", 0); err != nil || res.Count != 0 {
		t.Fatalf("404 = nothing found: %+v %v", res, err)
	}
	if _, err := SearchCabys("limite", 0); !errors.Is(err, ErrCabysBusy) {
		t.Fatalf("429: %v", err)
	}
	if _, err := SearchCabys("caido", 0); !errors.Is(err, ErrCabysUnavailable) {
		t.Fatalf("502: %v", err)
	}
	if _, err := SearchCabys("ab", 0); !errors.Is(err, ErrCabysQuery) {
		t.Fatalf("too short: %v", err)
	}
	// Cache expires after 1 hour.
	cabysNowFn = func() time.Time { return time.Now().Add(2 * time.Hour) }
	defer func() { cabysNowFn = time.Now }()
	before := atomic.LoadInt32(&calls)
	if res, err := SearchCabys("pan dulce", 0); err != nil || res.Cached || atomic.LoadInt32(&calls) != before+1 {
		t.Fatalf("expired cache: %+v %v", res, err)
	}
}
