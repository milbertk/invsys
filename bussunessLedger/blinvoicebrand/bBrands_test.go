package blinvoicebrand

import (
	"bytes"
	"strings"
	"testing"

	"github.com/milbertk/invsys/dataBasesLedger/invoicebrand"
)

// invsys #44: the brand form rules.
func TestNormalizeBrand(t *testing.T) {
	off := false
	b, err := NormalizeBrand(BrandInput{Name: "  Kuantum   K ", Email: "ventas@kuantum.cr", Phone: "8888-8888", Active: &off})
	if err != nil {
		t.Fatal(err)
	}
	if b.Name != "Kuantum K" || *b.Email != "ventas@kuantum.cr" || *b.Phone != "88888888" || b.Active {
		t.Fatalf("brand = %+v", b)
	}
	b, err = NormalizeBrand(BrandInput{Name: "Aleph Studio"})
	if err != nil || b.Email != nil || b.Phone != nil || !b.Active {
		t.Fatalf("defaults: %+v %v", b, err)
	}
	for name, input := range map[string]BrandInput{
		"short name":  {Name: "AB"},
		"long name":   {Name: strings.Repeat("x", 81)},
		"bad email":   {Name: "Kuantum", Email: "ventas"},
		"two emails":  {Name: "Kuantum", Email: "a@b.cr, c@d.cr"},
		"short phone": {Name: "Kuantum", Phone: "1234"},
		"letters":     {Name: "Kuantum", Phone: "8888abcd"},
		"control":     {Name: "Kuan\x01tum"},
	} {
		if _, err := NormalizeBrand(input); err == nil || !strings.HasPrefix(err.Error(), "invalid ") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestValidateLogo(t *testing.T) {
	png := append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{0}, 20)...)
	if kind, err := ValidateLogo(&LogoUpload{Data: png}); err != nil || kind != "image/png" {
		t.Fatalf("png: %q %v", kind, err)
	}
	jpeg := append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, bytes.Repeat([]byte{0}, 20)...)
	if kind, err := ValidateLogo(&LogoUpload{Data: jpeg}); err != nil || kind != "image/jpeg" {
		t.Fatalf("jpeg: %q %v", kind, err)
	}
	for name, upload := range map[string]*LogoUpload{
		"none":  nil,
		"empty": {},
		"gif":   {Data: []byte("GIF89a....................")},
		"big":   {Data: append(png, make([]byte, MaxLogoBytes)...)},
	} {
		if _, err := ValidateLogo(upload); err == nil {
			t.Errorf("%s must be refused", name)
		}
	}
}

func TestSnapshotOf(t *testing.T) {
	email, phone, logo := "a@b.cr", "22223333", int64(9)
	s := SnapshotOf(invoicebrand.BrandS{BrandID: 3, Name: "Kuantum K", Email: &email, Phone: &phone, LogoID: &logo})
	if s.BrandID != 3 || s.Name != "Kuantum K" || s.Email != email || s.Phone != phone || *s.LogoID != 9 {
		t.Fatalf("snapshot = %+v", s)
	}
	s = SnapshotOf(invoicebrand.BrandS{BrandID: 4, Name: "Aleph"})
	if s.Email != "" || s.Phone != "" || s.LogoID != nil {
		t.Fatalf("empty snapshot = %+v", s)
	}
}

// invsys #46: the economic activity of a brand.
func TestNormalizeBrandActivity(t *testing.T) {
	b, err := NormalizeBrand(BrandInput{Name: "Quantum", ActivityCode: " 6209.0 "})
	if err != nil || b.ActivityCode == nil || *b.ActivityCode != "6209.0" {
		t.Fatalf("activity: %+v %v", b, err)
	}
	b, err = NormalizeBrand(BrandInput{Name: "Quantum"})
	if err != nil || b.ActivityCode != nil {
		t.Fatalf("no activity = the company default: %+v %v", b, err)
	}
	if _, err := NormalizeBrand(BrandInput{Name: "Quantum", ActivityCode: "abc"}); err == nil || !strings.HasPrefix(err.Error(), "invalid activityCode") {
		t.Fatalf("bad code: %v", err)
	}
	code := "4791.0"
	s := SnapshotOf(invoicebrand.BrandS{BrandID: 3, Name: "Quantum", ActivityCode: &code})
	if s.ActivityCode != "4791.0" {
		t.Fatalf("snapshot: %+v", s)
	}
}
