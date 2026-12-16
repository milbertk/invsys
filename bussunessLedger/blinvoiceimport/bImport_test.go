package blinvoiceimport

import (
	"errors"
	"strings"
	"testing"

	"github.com/milbertk/invsys/bussunessLedger/blinvoiceissued"
	"github.com/milbertk/invsys/bussunessLedger/blinvoiceproduct"
	"github.com/milbertk/invsys/dataBasesLedger/invoicecustomer"
	"github.com/milbertk/invsys/dataBasesLedger/invoiceproduct"
)

func TestHeaderAliasesAreUnique(t *testing.T) {
	owner := map[string]string{}
	for _, c := range Columns {
		for _, name := range append([]string{c.Key, c.HeaderEn, c.HeaderEs}, c.aliases...) {
			n := headerName(name)
			if other, ok := owner[n]; ok && other != c.Key {
				t.Fatalf("header %q is used by %s and %s", name, other, c.Key)
			}
			owner[n] = c.Key
		}
	}
}

func TestHeaderName(t *testing.T) {
	cases := map[string]string{
		"Tipo de identificación": "tipodeidentificacion",
		" Código  PRODUCTO ":     "codigoproducto",
		"Teléfono_cliente":       "telefonocliente",
		"Año":                    "ano",
	}
	for in, want := range cases {
		if got := headerName(in); got != want {
			t.Errorf("headerName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestMapHeader(t *testing.T) {
	positions, unknown, err := mapHeader([]string{"Referencia", "Identificación", "Precio unitario", "Color", "", "CABYS"})
	if err != nil {
		t.Fatal(err)
	}
	if positions[colReference] != 0 || positions[colID] != 1 || positions[colUnitPrice] != 2 || positions[colCabys] != 5 {
		t.Fatalf("positions = %v", positions)
	}
	if len(unknown) != 1 || unknown[0] != "Color" {
		t.Fatalf("unknown = %v", unknown)
	}
	// 2026-12-13: Reference is optional; a header with no column of the template fails.
	if positions, _, err := mapHeader([]string{"Cliente", "Precio"}); err != nil || positions[colName] != 0 || positions[colUnitPrice] != 1 {
		t.Fatalf("no reference: %v %v", positions, err)
	}
	if _, _, err := mapHeader([]string{"Color", "Size"}); err == nil || !strings.Contains(err.Error(), "header") {
		t.Fatalf("no known column: %v", err)
	}
	if _, _, err := mapHeader([]string{"Reference", "Referencia"}); err == nil || !strings.Contains(err.Error(), "repeated") {
		t.Fatalf("repeated: %v", err)
	}
}

func TestDecimalText(t *testing.T) {
	cases := map[string]string{
		"1234.5": "1234.5", "1234,5": "1234.5", "1.234,50": "1234.50", "1,234.50": "1234.50",
		"₡ 1 234": "1234", "1.234.567": "1234567", "1,234,567": "1234567", "$12.30": "12.30", "-5": "-5",
	}
	for in, want := range cases {
		got, err := decimalText(in)
		if err != nil || got != want {
			t.Errorf("decimalText(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"abc", "1..2", "12a", "", "1.23.4", "12,34,5", "1.2345,6"} {
		if _, err := decimalText(bad); err == nil {
			t.Errorf("decimalText(%q) should fail", bad)
		}
	}
}

func TestVatCode(t *testing.T) {
	cases := map[string]string{
		"13": "08", "13%": "08", "13 %": "08", "0.13": "08", "08": "08", "4": "04", "1": "02", "01": "01",
		"0.5": "09", "8": "07", "10": "10", "11": "11", "2,0": "03",
	}
	for in, want := range cases {
		got, err := vatCode(in)
		if err != nil || got != want {
			t.Errorf("vatCode(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"0", "15", "abc", "12"} {
		if _, err := vatCode(bad); err == nil {
			t.Errorf("vatCode(%q) should fail", bad)
		}
	}
}

func TestDocumentTypeOf(t *testing.T) {
	type c struct {
		value      string
		electronic bool
		hasID      bool
		want       string
		warning    bool
		fail       bool
	}
	for _, tc := range []c{
		{"", true, true, "01", false, false},
		{"", true, false, "04", false, false},
		{"Factura", true, false, "01", false, false},
		{"4", true, true, "04", false, false},
		{"TE", true, true, "04", false, false},
		{"IN", true, true, "", false, true},
		{"03", true, true, "", false, true},
		{"", false, true, "IN", false, false},
		{"01", false, true, "IN", true, false},
		{"interna", false, false, "IN", false, false},
	} {
		got, warning, err := documentTypeOf(tc.value, tc.electronic, tc.hasID)
		if (err != nil) != tc.fail || got != tc.want || (warning != "") != tc.warning {
			t.Errorf("documentTypeOf(%q, %v, %v) = %q, %q, %v", tc.value, tc.electronic, tc.hasID, got, warning, err)
		}
	}
}

func TestSmallValues(t *testing.T) {
	if currencyOf("") != "CRC" || currencyOf("dólares") != "USD" || currencyOf("$") != "USD" || currencyOf("eur") != "EUR" {
		t.Fatal("currencyOf")
	}
	if codeOf("2", saleConditionWords) != "02" || codeOf("Crédito", saleConditionWords) != "02" || codeOf("", paymentWords) != "" ||
		codeOf("SINPE Móvil", paymentWords) != "06" || codeOf("99", paymentWords) != "99" {
		t.Fatal("codeOf")
	}
	if cleanPhone("+506 8888-7777") != "88887777" || cleanPhone("2222 3333") != "22223333" {
		t.Fatal("cleanPhone")
	}
	for in, want := range map[string]bool{"sí": true, "Yes": true, "1": true, "": false, "No": false} {
		if got, err := yesNo(in); err != nil || got != want {
			t.Errorf("yesNo(%q) = %v, %v", in, got, err)
		}
	}
	if _, err := yesNo("maybe"); err == nil {
		t.Fatal("yesNo maybe")
	}
	if got, err := withoutVat("1130", "08"); err != nil || got != "1000" {
		t.Fatalf("withoutVat = %q, %v", got, err)
	}
	if got, err := withoutVat("100", "08"); err != nil || got != "88.49558" {
		t.Fatalf("withoutVat 100 = %q, %v", got, err)
	}
	if n, err := wholeNumber("30", "credit days"); err != nil || n != 30 {
		t.Fatalf("wholeNumber = %d, %v", n, err)
	}
	if _, err := wholeNumber("2.5", "credit days"); err == nil {
		t.Fatal("wholeNumber 2.5")
	}
}

// fakeLookups: one saved customer (3101123456), one product (P-1, SERVICE,
// 13 %, 50000 CRC) and the CABYS catalog with 13 % for every code but
// 1111111111111 (not found) and 2222222222222 (no answer).
func fakeLookups(electronic bool) lookups {
	rate := "08"
	return lookups{
		electronic: electronic,
		customerByID: func(idType, idNumber string) (*invoicecustomer.CustomerS, error) {
			if idType == "02" && idNumber == "3101123456" {
				return &invoicecustomer.CustomerS{CustomerID: 7, Name: "Cliente Guardado S.A."}, nil
			}
			if idNumber == "999999999" {
				return nil, errors.New("database down")
			}
			return nil, nil
		},
		productByCode: func(code string) (*invoiceproduct.ProductS, error) {
			switch strings.ToLower(code) {
			case "p-1":
				return &invoiceproduct.ProductS{ProductID: 3, Code: "P-1", Description: "Soporte", Status: invoiceproduct.StatusActive,
					Currency: "CRC", UnitPrice: 50000, IvaRateCode: &rate, ProductType: "SERVICE"}, nil
			case "old":
				return &invoiceproduct.ProductS{ProductID: 4, Code: "OLD", Status: invoiceproduct.StatusInactive}, nil
			}
			return nil, nil
		},
		cabysCheck: func(code string) (blinvoiceproduct.CabysCheck, error) {
			switch code {
			case "1111111111111":
				return blinvoiceproduct.CabysCheck{Code: code, Status: blinvoiceproduct.CabysNotFound}, nil
			case "2222222222222":
				return blinvoiceproduct.CabysCheck{Code: code, Status: blinvoiceproduct.CabysUnverified}, nil
			}
			thirteen := 13.0
			return blinvoiceproduct.CabysCheck{Code: code, Status: blinvoiceproduct.CabysFound, TaxRate: &thirteen}, nil
		},
	}
}

func TestBuildRowSavedCustomerAndProduct(t *testing.T) {
	r, err := buildRow(map[string]string{
		colReference: "V-1", colID: "3-101-123456", colProductCode: "p-1", colQuantity: "2", colPaymentMethod: "transferencia",
	}, fakeLookups(true), true)
	if err != nil {
		t.Fatal(err)
	}
	in := r.Input
	if in.Source != SourceImport || in.ExternalID != "V-1" || in.DocumentType != "01" || in.CustomerID == nil || *in.CustomerID != 7 ||
		in.Receiver != nil || in.SaveCustomer || !r.SavedCustom || r.NewCustomer || in.PaymentMethod != "04" || in.Currency != "CRC" {
		t.Fatalf("input = %+v / %+v", in, r)
	}
	line := in.Lines[0]
	if line.ProductID == nil || *line.ProductID != 3 || line.UnitPrice != "50000" || line.Quantity != "2" || line.TaxRateCode != "" || line.UnitOfMeasure != "" {
		t.Fatalf("line = %+v", line)
	}
	if r.Description != "Soporte" || r.CustomerName != "Cliente Guardado S.A." {
		t.Fatalf("row = %+v", r)
	}
}

func TestBuildRowNewCustomerAndCatalogVat(t *testing.T) {
	r, err := buildRow(map[string]string{
		colReference: "V-2", colID: "112340567", colName: "Ana Pérez", colEmail: "ana@example.com", colPhone: "8888-7777",
		colCabys: "8314100000100", colDescription: "Soporte técnico", colUnitPrice: "1.130,00", colIncludesVat: "sí",
		colCurrency: "colones", colSaleCondition: "crédito", colCreditDays: "30",
	}, fakeLookups(true), true)
	if err != nil {
		t.Fatal(err)
	}
	in := r.Input
	if in.Receiver == nil || in.Receiver.IdentificationType != "01" || in.Receiver.IdentificationNumber != "112340567" ||
		in.Receiver.Phone != "88887777" || !in.SaveCustomer || !r.NewCustomer || in.CustomerID != nil {
		t.Fatalf("receiver = %+v", in.Receiver)
	}
	if in.SaleCondition != "02" || in.CreditDays == nil || *in.CreditDays != 30 {
		t.Fatalf("conditions = %+v", in)
	}
	line := in.Lines[0]
	if line.TaxRateCode != "08" || line.UnitPrice != "1000" || line.UnitOfMeasure != "Sp" || line.Quantity != "1" {
		t.Fatalf("line = %+v", line)
	}
	if len(r.Warnings) != 1 || !strings.Contains(r.Warnings[0], "Hacienda's catalog") {
		t.Fatalf("warnings = %v", r.Warnings)
	}
}

func TestBuildRowTicketAndNoElectronic(t *testing.T) {
	r, err := buildRow(map[string]string{
		colReference: "V-3", colName: "Cliente de paso", colEmail: "x@example.com", colCabys: "4321000000000",
		colDescription: "Cable", colUnitPrice: "500", colVat: "13",
	}, fakeLookups(true), false)
	if err != nil {
		t.Fatal(err)
	}
	if r.Input.DocumentType != "04" || r.Input.ReceiptEmail != "x@example.com" || r.Input.Receiver != nil || r.Input.Lines[0].UnitOfMeasure != "Unid" {
		t.Fatalf("ticket = %+v", r.Input)
	}
	if len(r.Warnings) != 1 || !strings.Contains(r.Warnings[0], "no customer") {
		t.Fatalf("warnings = %v", r.Warnings)
	}

	// A company without electronic invoice: internal invoice, CABYS not needed,
	// the name alone is the customer (not saved).
	r, err = buildRow(map[string]string{
		colReference: "V-4", colDocumentType: "01", colName: "Cliente de paso", colDescription: "Almuerzo", colUnitPrice: "3500", colVat: "13",
	}, fakeLookups(false), true)
	if err != nil {
		t.Fatal(err)
	}
	if r.Input.DocumentType != "IN" || r.Input.Receiver == nil || r.Input.Receiver.Name != "Cliente de paso" || r.Input.SaveCustomer || len(r.Warnings) != 1 {
		t.Fatalf("internal = %+v / %v", r.Input, r.Warnings)
	}
}

func TestBuildRowErrors(t *testing.T) {
	lk := fakeLookups(true)
	cases := []struct {
		values map[string]string
		want   string
	}{
		{map[string]string{colCabys: "4321000000000"}, "reference"},
		{map[string]string{colReference: "A", colID: "12345"}, "customer ID type"},
		{map[string]string{colReference: "A", colIDType: "01", colID: "12345"}, "customer ID: "},
		{map[string]string{colReference: "A", colID: "112340567"}, "write its name"},
		{map[string]string{colReference: "A", colDescription: "Algo", colUnitPrice: "1"}, "CABYS code or a product code"},
		{map[string]string{colReference: "A", colCabys: "4321000000000", colUnitPrice: "1"}, "description"},
		{map[string]string{colReference: "A", colCabys: "4321000000000", colDescription: "Algo"}, "unit price"},
		{map[string]string{colReference: "A", colProductCode: "nope"}, "is not in Products"},
		{map[string]string{colReference: "A", colProductCode: "old"}, "inactive"},
		{map[string]string{colReference: "A", colProductCode: "p-1", colCurrency: "USD", colExchangeRate: "505"}, "write the unit price"},
		{map[string]string{colReference: "A", colCabys: "1111111111111", colDescription: "Algo", colUnitPrice: "1"}, "not in Hacienda's catalog"},
		{map[string]string{colReference: "A", colCabys: "2222222222222", colDescription: "Algo", colUnitPrice: "1"}, "did not answer"},
		{map[string]string{colReference: "A", colCabys: "4321000000000", colDescription: "Algo", colUnitPrice: "uno"}, "unit price"},
		{map[string]string{colReference: "A", colCabys: "4321000000000", colDescription: "Algo", colUnitPrice: "1", colVat: "15"}, "does not exist"},
		{map[string]string{colReference: "A", colDocumentType: "03", colCabys: "4321000000000", colDescription: "Algo", colUnitPrice: "1"}, "notes"},
	}
	for _, tc := range cases {
		_, err := buildRow(tc.values, lk, false)
		if err == nil || !isRowError(err) || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("buildRow(%v) = %v; want a row error with %q", tc.values, err, tc.want)
		}
	}
	// A database error is not a row error (the check stops).
	_, err := buildRow(map[string]string{colReference: "A", colIDType: "01", colID: "999999999"}, lk, false)
	if err == nil || isRowError(err) {
		t.Fatalf("database error = %v", err)
	}
	// The product not in Products, with the data of the row: a warning.
	r, err := buildRow(map[string]string{colReference: "A", colProductCode: "NEW-1", colCabys: "4321000000000", colDescription: "Algo", colUnitPrice: "1", colVat: "13"}, lk, false)
	if err != nil || r.Input.Lines[0].Code != "NEW-1" || r.Input.Lines[0].ProductID != nil || len(r.Warnings) != 1 {
		t.Fatalf("new product = %+v, %v", r, err)
	}
}

func TestIsRowError(t *testing.T) {
	if !isRowError(blinvoiceissued.ErrPlanLimit) || !isRowError(errors.New("invalid: x")) || isRowError(errors.New("failed to select")) {
		t.Fatal("isRowError")
	}
	if rowMessage(errors.New("invalid: line 1: bad")) != "line 1: bad" {
		t.Fatal("rowMessage")
	}
}

// invsys #45: the optional Brand column.
func TestBuildRowBrand(t *testing.T) {
	values := map[string]string{colReference: "V-9", colID: "3-101-123456", colProductCode: "p-1", colBrand: "  aleph   STUDIO "}

	// Without the column: no brand (the brand of the branch, or the company).
	noBrand := map[string]string{colReference: "V-8", colID: "3-101-123456", colProductCode: "p-1"}
	r, err := buildRow(noBrand, fakeLookups(true), false)
	if err != nil || r.Input.BrandID != nil {
		t.Fatalf("no brand: %+v %v", r, err)
	}

	// Multi-brand off (or no brands): the column can not be used.
	if _, err := buildRow(values, fakeLookups(true), false); err == nil || !isRowError(err) || !strings.Contains(err.Error(), "Multi-brand") {
		t.Fatalf("multi-brand off: %v", err)
	}

	lk := fakeLookups(true)
	lk.multiBrand = true
	lk.brandByName = func(name string) (int64, bool) {
		if strings.EqualFold(name, "Aleph Studio") {
			return 12, true
		}
		return 0, false
	}
	r, err = buildRow(values, lk, false)
	if err != nil || r.Input.BrandID == nil || *r.Input.BrandID != 12 {
		t.Fatalf("brand by name: %+v %v", r, err)
	}
	values[colBrand] = "Otra"
	if _, err := buildRow(values, lk, false); err == nil || !strings.Contains(err.Error(), `"Otra"`) {
		t.Fatalf("unknown brand: %v", err)
	}
	if got := brandKey("  Aleph   Studio "); got != "aleph studio" {
		t.Fatalf("brandKey = %q", got)
	}
}

// 2026-12-13: the automatic reference of a row without one.
func TestAutoReference(t *testing.T) {
	sheet := [][]string{{"Reference", "Product code"}, {"", "P1"}, {"V-2", "P2"}}
	fp := fileFingerprint(sheet)
	if len(fp) != 8 || fp != fileFingerprint([][]string{{" Reference ", "Product code"}, {"", " P1"}, {"V-2", "P2"}}) {
		t.Fatalf("the same cells must give the same fingerprint: %q", fp)
	}
	if fp == fileFingerprint([][]string{{"Reference", "Product code"}, {"", "P1"}, {"V-2", "P3"}}) {
		t.Fatal("other cells must give another fingerprint")
	}
	ref := autoReference(fp, 2)
	if ref != "IMP-"+strings.ToUpper(fp)+"-0002" || len(ref) > 100 {
		t.Fatalf("autoReference = %q", ref)
	}
}
