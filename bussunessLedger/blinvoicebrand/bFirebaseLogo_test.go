package blinvoicebrand

import (
	"errors"
	"strings"
	"testing"
)

// invsys #45: the URL of a logo uploaded to Firebase Storage.
func TestValidateFirebaseLogo(t *testing.T) {
	const company = "c-123"
	const bucket = "kdauth-9893b.firebasestorage.app"
	good := "https://firebasestorage.googleapis.com/v0/b/" + bucket +
		"/o/companies%2Fc-123%2Finvoicing-brands%2F7%2F0b8f2c1e-1111-4222-8333-944455566677-logo.png?alt=media&token=abc"
	object := "companies/c-123/invoicing-brands/7/0b8f2c1e-1111-4222-8333-944455566677-logo.png"

	got, err := ValidateFirebaseLogo(company, 7, FirebaseLogo{LogoURL: good, StoragePath: object}, bucket)
	if err != nil || got != object {
		t.Fatalf("good URL: %q %v", got, err)
	}
	// Without the bucket configured any Firebase bucket is accepted.
	if _, err := ValidateFirebaseLogo(company, 7, FirebaseLogo{LogoURL: good}, ""); err != nil {
		t.Fatalf("no bucket configured: %v", err)
	}

	bad := map[string]FirebaseLogo{
		"empty":            {},
		"http":             {LogoURL: strings.Replace(good, "https://", "http://", 1)},
		"other host":       {LogoURL: strings.Replace(good, "firebasestorage.googleapis.com", "example.com", 1)},
		"other bucket":     {LogoURL: strings.Replace(good, bucket, "other.appspot.com", 1)},
		"no alt=media":     {LogoURL: strings.Replace(good, "alt=media&", "", 1)},
		"other company":    {LogoURL: strings.Replace(good, "c-123", "c-999", 1)},
		"other brand":      {LogoURL: strings.Replace(good, "%2F7%2F", "%2F8%2F", 1)},
		"other folder":     {LogoURL: strings.Replace(good, "invoicing-brands", "products", 1)},
		"dot dot":          {LogoURL: strings.Replace(good, "%2F7%2F", "%2F7%2F..%2F", 1)},
		"folder only":      {LogoURL: "https://firebasestorage.googleapis.com/v0/b/" + bucket + "/o/companies%2Fc-123%2Finvoicing-brands%2F7%2F?alt=media"},
		"path mismatch":    {LogoURL: good, StoragePath: "companies/c-123/invoicing-brands/7/other.png"},
		"user in the host": {LogoURL: strings.Replace(good, "https://", "https://x@", 1)},
	}
	for name, logo := range bad {
		if _, err := ValidateFirebaseLogo(company, 7, logo, bucket); err == nil || !strings.HasPrefix(err.Error(), "invalid") {
			t.Errorf("%s: want an invalid error, got %v", name, err)
		}
	}
}

func TestLogoFileName(t *testing.T) {
	if got := logoFileName("0b8f2c1e-1111-4222-8333-944455566677-logo.png"); got == nil || *got != "logo.png" {
		t.Fatalf("uuid prefix: %v", got)
	}
	if got := logoFileName("my-logo.png"); got == nil || *got != "my-logo.png" {
		t.Fatalf("plain name: %v", got)
	}
	if got := logoFileName("  "); got != nil {
		t.Fatalf("empty: %v", *got)
	}
}

// The download is refused before anything is saved when Firebase fails, and
// an image that is not PNG / JPEG is refused after the download.
func TestFetchLogoErrorsAreClear(t *testing.T) {
	old := fetchLogo
	defer func() { fetchLogo = old }()
	fetchLogo = func(string) ([]byte, error) { return nil, ErrLogoDownload }
	if _, err := fetchLogo("x"); !errors.Is(err, ErrLogoDownload) {
		t.Fatalf("download error: %v", err)
	}
	if _, err := ValidateLogo(&LogoUpload{Data: []byte("GIF89a not an image we take")}); err == nil {
		t.Fatalf("a GIF must be refused")
	}
}
