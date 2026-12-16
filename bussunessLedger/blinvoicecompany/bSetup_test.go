package blinvoicecompany

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"math/big"
	"reflect"
	"strings"
	"testing"
	"time"

	pkcs12 "software.sslmate.com/src/go-pkcs12"
)

func strPtr(s string) *string { return &s }

func validHacienda() HaciendaInput {
	return HaciendaInput{
		IdentificationType:   "2",
		IdentificationNumber: "3-101-123456",
		LegalName:            "  Quantum   Systems S.A. ",
		ProvinceCode:         "1",
		CantonCode:           "1",
		DistrictCode:         "3",
		OtherAddress:         "100 m norte del parque",
		Email:                "Facturas@Example.com",
		Phone:                strPtr("+506 8888-8888"),
		AtvUsername:          strPtr(" cpj-3-101-123456@stag.comprobanteselectronicos.go.cr "),
	}
}

func TestNormalizeCountry(t *testing.T) {
	for in, want := range map[string]string{"cr": "CR", " US ": "US"} {
		got, err := NormalizeCountry(in)
		if err != nil || got != want {
			t.Fatalf("NormalizeCountry(%q) = %q, %v", in, got, err)
		}
	}
	if _, err := NormalizeCountry("MX"); err == nil || !strings.Contains(err.Error(), "invalid") {
		t.Fatalf("MX must be invalid, got %v", err)
	}
	if _, err := NormalizeCountry(""); err == nil || !strings.Contains(err.Error(), "required") {
		t.Fatalf("empty must be required, got %v", err)
	}
}

func TestValidateHaciendaInputNormalizes(t *testing.T) {
	in := validHacienda()
	if err := ValidateHaciendaInput(&in); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if in.Environment != "SANDBOX" || in.IdentificationType != "02" || in.IdentificationNumber != "3101123456" {
		t.Fatalf("bad normalization: %+v", in)
	}
	if in.LegalName != "Quantum Systems S.A." || in.Email != "facturas@example.com" {
		t.Fatalf("bad text cleanup: %q %q", in.LegalName, in.Email)
	}
	if in.BranchCode != "001" || in.TerminalCode != "00001" || in.CantonCode != "01" || in.DistrictCode != "03" {
		t.Fatalf("bad codes: %s %s %s %s", in.BranchCode, in.TerminalCode, in.CantonCode, in.DistrictCode)
	}
	if in.Phone == nil || *in.Phone != "50688888888" {
		t.Fatalf("bad phone: %v", in.Phone)
	}
	if in.AtvUsername == nil || strings.HasPrefix(*in.AtvUsername, " ") {
		t.Fatalf("atv user not trimmed: %v", in.AtvUsername)
	}
}

func TestValidateHaciendaInputErrors(t *testing.T) {
	cases := map[string]func(*HaciendaInput){
		"environment":          func(h *HaciendaInput) { h.Environment = "TEST" },
		"identificationType":   func(h *HaciendaInput) { h.IdentificationType = "05" },
		"identificationNumber": func(h *HaciendaInput) { h.IdentificationNumber = "12345" },
		"legalName":            func(h *HaciendaInput) { h.LegalName = " " },
		"provinceCode":         func(h *HaciendaInput) { h.ProvinceCode = "8" },
		"cantonCode":           func(h *HaciendaInput) { h.CantonCode = "00" },
		"otherAddress":         func(h *HaciendaInput) { h.OtherAddress = "" },
		"email":                func(h *HaciendaInput) { h.Email = "not-an-email" },
		"atvUsername":          func(h *HaciendaInput) { h.AtvUsername = strPtr("a b") },
		"branchCode":           func(h *HaciendaInput) { h.BranchCode = "1234" },
	}
	for field, change := range cases {
		in := validHacienda()
		change(&in)
		err := ValidateHaciendaInput(&in)
		if err == nil || !strings.Contains(err.Error(), field) {
			t.Errorf("%s: expected an error naming the field, got %v", field, err)
		}
	}
	// Física needs 9 digits.
	in := validHacienda()
	in.IdentificationType, in.IdentificationNumber = "01", "1-0234-0567"
	if err := ValidateHaciendaInput(&in); err != nil || in.IdentificationNumber != "102340567" {
		t.Fatalf("física 9 digits must pass: %v %s", err, in.IdentificationNumber)
	}
}

func TestValidateUSInput(t *testing.T) {
	in := USInput{}
	if err := ValidateUSInput(&in); err != nil {
		t.Fatalf("defaults must pass: %v", err)
	}
	if in.TaxName != "Sales tax" || *in.TaxRate != 0 || in.InvoicePrefix != "INV-" {
		t.Fatalf("bad defaults: %+v", in)
	}
	rate := 7.12345
	in = USInput{TaxRate: &rate, InvoicePrefix: "nc-"}
	if err := ValidateUSInput(&in); err != nil || *in.TaxRate != 7.123 || in.InvoicePrefix != "NC-" {
		t.Fatalf("bad rounding/prefix: %v %+v", err, in)
	}
	bad := 101.0
	if err := ValidateUSInput(&USInput{TaxRate: &bad}); err == nil {
		t.Fatal("rate 101 must fail")
	}
	if err := ValidateUSInput(&USInput{InvoicePrefix: "A B"}); err == nil {
		t.Fatal("prefix with space must fail")
	}
}

func TestHaciendaMissing(t *testing.T) {
	now := time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC)
	all := haciendaMissing(nil, now)
	if !reflect.DeepEqual(all, []string{MissingHaciendaData, MissingAtvUser, MissingAtvPassword, MissingP12}) {
		t.Fatalf("nil config: %v", all)
	}
	past := now.Add(-time.Hour)
	h := &HaciendaView{HasAtvPassword: true, HasP12: true}
	h.AtvUsername = strPtr("user")
	h.P12ValidUntil = &past
	if got := haciendaMissing(h, now); !reflect.DeepEqual(got, []string{MissingP12Expired}) {
		t.Fatalf("expired: %v", got)
	}
	future := now.Add(24 * time.Hour)
	h.P12ValidUntil = &future
	if got := haciendaMissing(h, now); len(got) != 0 {
		t.Fatalf("complete config must have nothing missing: %v", got)
	}
}

// testP12 builds a self-signed certificate inside a .p12 with that PIN.
func testP12(t *testing.T, pin string, notAfter time.Time) []byte {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "QUANTUM SYSTEMS TEST", SerialNumber: "CPJ-3-101-123456"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     notAfter,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, _ := x509.ParseCertificate(der)
	data, err := pkcs12.Legacy.Encode(key, cert, nil, pin) // 3DES, like many issued certificates
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestReadP12(t *testing.T) {
	until := time.Now().Add(365 * 24 * time.Hour).Truncate(time.Second)
	data := testP12(t, "1234", until)

	info, err := ReadP12(data, "1234")
	if err != nil {
		t.Fatalf("valid P12: %v", err)
	}
	if !strings.Contains(info.Subject, "QUANTUM SYSTEMS TEST") || !info.ValidUntil.Equal(until.UTC()) {
		t.Fatalf("bad info: %+v (want until %v)", info, until)
	}
	if _, err := ReadP12(data, "9999"); !errors.Is(err, ErrInvalidP12) {
		t.Fatalf("wrong PIN must be ErrInvalidP12, got %v", err)
	}
	if _, err := ReadP12([]byte("not a p12"), "1234"); !errors.Is(err, ErrInvalidP12) {
		t.Fatalf("garbage must be ErrInvalidP12, got %v", err)
	}
}
