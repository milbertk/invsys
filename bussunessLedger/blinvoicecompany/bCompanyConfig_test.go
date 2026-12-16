package blinvoicecompany

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/milbertk/invsys/dataBasesLedger/invoicecompany"
)

func encodeImage(t *testing.T, format string) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	img.Set(1, 1, color.RGBA{R: 200, A: 255})
	var buf bytes.Buffer
	var err error
	switch format {
	case "png":
		err = png.Encode(&buf, img)
	case "jpeg":
		err = jpeg.Encode(&buf, img, nil)
	case "gif":
		err = gif.Encode(&buf, img, nil)
	}
	if err != nil {
		t.Fatalf("encode %s: %v", format, err)
	}
	return buf.Bytes()
}

func validCompanyConfig() CompanyConfigInput {
	return CompanyConfigInput{HaciendaInput: validHacienda(), BillingMode: " no_electronic "}
}

func TestNormalizeBillingMode(t *testing.T) {
	for in, want := range map[string]string{"hacienda": "HACIENDA", " NO_ELECTRONIC ": "NO_ELECTRONIC"} {
		got, err := NormalizeBillingMode(in)
		if err != nil || got != want {
			t.Fatalf("NormalizeBillingMode(%q) = %q, %v", in, got, err)
		}
	}
	if _, err := NormalizeBillingMode(""); err == nil || !strings.Contains(err.Error(), "required") {
		t.Fatalf("empty must be required, got %v", err)
	}
	if _, err := NormalizeBillingMode("PAPER"); err == nil || !strings.Contains(err.Error(), "invalid") {
		t.Fatalf("PAPER must be invalid, got %v", err)
	}
}

func TestValidateLogo(t *testing.T) {
	if ct, err := ValidateLogo(nil); err != nil || ct != "" {
		t.Fatalf("no logo: %q %v", ct, err)
	}
	if ct, err := ValidateLogo(&LogoUpload{FileName: "a.png", Data: encodeImage(t, "png")}); err != nil || ct != "image/png" {
		t.Fatalf("png: %q %v", ct, err)
	}
	// The name does not matter: the real bytes decide.
	if ct, err := ValidateLogo(&LogoUpload{FileName: "logo.png", Data: encodeImage(t, "jpeg")}); err != nil || ct != "image/jpeg" {
		t.Fatalf("jpeg: %q %v", ct, err)
	}
	if _, err := ValidateLogo(&LogoUpload{FileName: "a.gif", Data: encodeImage(t, "gif")}); err == nil || !strings.Contains(err.Error(), "PNG or JPEG") {
		t.Fatalf("gif must be refused, got %v", err)
	}
	if _, err := ValidateLogo(&LogoUpload{FileName: "x.png", Data: []byte("<svg onload=alert(1)>")}); err == nil {
		t.Fatal("svg / text must be refused")
	}
	big := append(encodeImage(t, "png"), make([]byte, MaxLogoBytes)...)
	if _, err := ValidateLogo(&LogoUpload{Data: big}); err == nil || !strings.Contains(err.Error(), "too big") {
		t.Fatalf("big logo must be refused, got %v", err)
	}
}

func TestValidateCompanyConfig(t *testing.T) {
	in := validCompanyConfig()
	in.LegalRepresentative = strPtr("  Ana   Mora ")
	activities, logoType, err := ValidateCompanyConfig(&in, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if in.BillingMode != BillingModeNoElectronic || *in.LegalRepresentative != "Ana Mora" || in.IdentificationType != "02" {
		t.Fatalf("bad normalization: %+v", in)
	}
	if activities != nil || logoType != "" {
		t.Fatalf("activities / logo must be empty: %v %q", activities, logoType)
	}

	in = validCompanyConfig()
	in.Activities = []ActivityInput{{Code: "561001"}}
	activities, _, err = ValidateCompanyConfig(&in, &LogoUpload{Data: encodeImage(t, "png")})
	if err != nil || len(activities) != 1 || !activities[0].IsDefault {
		t.Fatalf("one activity must be the default: %v %v", activities, err)
	}

	cases := map[string]func(*CompanyConfigInput){
		"billingMode":          func(c *CompanyConfigInput) { c.BillingMode = "" },
		"legalRepresentative":  func(c *CompanyConfigInput) { c.LegalRepresentative = strPtr(strings.Repeat("a", 151)) },
		"identificationNumber": func(c *CompanyConfigInput) { c.IdentificationNumber = "12" },
		"activity":             func(c *CompanyConfigInput) { c.Activities = []ActivityInput{{Code: "abc"}} },
	}
	for want, change := range cases {
		c := validCompanyConfig()
		change(&c)
		if _, _, err := ValidateCompanyConfig(&c, nil); err == nil {
			t.Fatalf("%s: expected error, got %v", want, err)
		}
	}

	c := validCompanyConfig()
	c.RemoveLogo = true
	if _, _, err := ValidateCompanyConfig(&c, &LogoUpload{Data: encodeImage(t, "png")}); err == nil || !strings.Contains(err.Error(), "not both") {
		t.Fatalf("logo + removeLogo must be refused, got %v", err)
	}
}

// The screen sends ONE flat JSON object; unknown fields are refused.
func TestCompanyConfigJSONIsFlat(t *testing.T) {
	body := `{"billingMode":"HACIENDA","legalRepresentative":"Ana","identificationType":"02",
		"identificationNumber":"3101123456","legalName":"X S.A.","provinceCode":"1","cantonCode":"01",
		"districtCode":"01","otherAddress":"Centro","email":"a@b.cr","activities":[{"code":"561001","isDefault":true}],
		"removeLogo":false}`
	var in CompanyConfigInput
	dec := json.NewDecoder(strings.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if in.BillingMode != "HACIENDA" || in.LegalName != "X S.A." || len(in.Activities) != 1 {
		t.Fatalf("bad decode: %+v", in)
	}
	dec = json.NewDecoder(strings.NewReader(`{"billingMode":"HACIENDA","logoDataUrl":"data:..."}`))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err == nil {
		t.Fatal("unknown field must be refused")
	}
}

func TestCostaRicaMissingByMode(t *testing.T) {
	now := time.Now()
	if got := costaRicaMissing(BillingModeNoElectronic, nil, nil, now); !reflect.DeepEqual(got, []string{MissingHaciendaData}) {
		t.Fatalf("no electronic, no data: %v", got)
	}
	data := &HaciendaView{} // company data saved, no ATV, no P12, no activity
	if got := costaRicaMissing(BillingModeNoElectronic, data, nil, now); len(got) != 0 {
		t.Fatalf("no electronic with data must be ready: %v", got)
	}
	want := []string{MissingAtvUser, MissingAtvPassword, MissingP12, MissingEconomicActivity}
	if got := costaRicaMissing(BillingModeHacienda, data, nil, now); !reflect.DeepEqual(got, want) {
		t.Fatalf("hacienda: got %v want %v", got, want)
	}
	user := "cpj"
	full := &HaciendaView{HasAtvPassword: true, HasP12: true}
	full.AtvUsername = &user
	act := []invoicecompany.EconomicActivityS{{ActivityCode: "561001", IsDefault: true, Active: true}}
	if got := costaRicaMissing(BillingModeHacienda, full, act, now); len(got) != 0 {
		t.Fatalf("complete hacienda must be ready: %v", got)
	}
}

func TestBSaveP12NeedsFileOrPin(t *testing.T) {
	if _, err := BSaveP12("c1", "", nil); err == nil || !strings.Contains(err.Error(), "p12 is required") {
		t.Fatalf("expected required error, got %v", err)
	}
	if _, err := BSaveP12("c1", strings.Repeat("9", 101), nil); err == nil || !strings.Contains(err.Error(), "too long") {
		t.Fatalf("expected too long, got %v", err)
	}
}
