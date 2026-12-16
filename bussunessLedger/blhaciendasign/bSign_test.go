package blhaciendasign

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"math/big"
	"strings"
	"testing"
	"time"

	pkcs12 "software.sslmate.com/src/go-pkcs12"
)

// The expected canonical forms were made with libxml2 (lxml, c14n without
// comments) on 2026-12-03.
const goldenInput = `<?xml version="1.0" encoding="UTF-8"?>
<!-- comment -->
<FacturaElectronica xmlns="https://cdn.comprobanteselectronicos.go.cr/xml-schemas/v4.4/facturaElectronica" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">
  <Clave>50601</Clave>
  <Detalle z="2" a="1" xsi:type="x">A &amp; B &lt; C &gt; D "q" &#233;</Detalle>
  <Vacio/>
  <!-- inside -->
  <Otro><![CDATA[x < y]]></Otro>
</FacturaElectronica>
`

const goldenOutput = "<FacturaElectronica xmlns=\"https://cdn.comprobanteselectronicos.go.cr/xml-schemas/v4.4/facturaElectronica\" xmlns:xsi=\"http://www.w3.org/2001/XMLSchema-instance\">\n  <Clave>50601</Clave>\n  <Detalle a=\"1\" z=\"2\" xsi:type=\"x\">A &amp; B &lt; C &gt; D \"q\" é</Detalle>\n  <Vacio></Vacio>\n  \n  <Otro>x &lt; y</Otro>\n</FacturaElectronica>"

func TestCanonicalDocument(t *testing.T) {
	got, err := canonicalize([]byte(goldenInput), c14nTarget{})
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != goldenOutput {
		t.Fatalf("canonical form:\n%q\nwant\n%q", got, goldenOutput)
	}
}

func TestCanonicalPartKeepsNamespacesInScope(t *testing.T) {
	doc := `<R xmlns="urn:r" xmlns:u="urn:unused"><a z="1" b="2"/><ds:S xmlns:ds="urn:ds"><ds:I Id="x"><ds:M/></ds:I></ds:S></R>`
	got, err := canonicalize([]byte(doc), c14nTarget{id: "x"})
	if err != nil {
		t.Fatal(err)
	}
	// libxml2: the same output.
	want := `<ds:I xmlns="urn:r" xmlns:ds="urn:ds" xmlns:u="urn:unused" Id="x"><ds:M></ds:M></ds:I>`
	if string(got) != want {
		t.Fatalf("got %s\nwant %s", got, want)
	}
}

func TestCanonicalRefusesDoctype(t *testing.T) {
	_, err := canonicalize([]byte(`<!DOCTYPE r [<!ENTITY e "x">]><r>&e;</r>`), c14nTarget{})
	if err == nil {
		t.Fatal("a DOCTYPE must be refused")
	}
}

func testCertificate(t *testing.T, notBefore, notAfter time.Time) (*rsa.PrivateKey, *x509.Certificate) {
	t.Helper()
	private, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1234567890123),
		Subject:      pkix.Name{CommonName: "PRUEBA SA", Country: []string{"CR"}, SerialNumber: "CPJ-3-101-123456"},
		Issuer:       pkix.Name{CommonName: "CA PRUEBA"},
		NotBefore:    notBefore,
		NotAfter:     notAfter,
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageContentCommitment,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &private.PublicKey, private)
	if err != nil {
		t.Fatal(err)
	}
	certificate, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return private, certificate
}

const sampleDocument = `<?xml version="1.0" encoding="UTF-8"?>
<NotaCreditoElectronica xmlns="https://cdn.comprobanteselectronicos.go.cr/xml-schemas/v4.4/notaCreditoElectronica">
  <Clave>50603122600310112345600100001030000000001100000001</Clave>
  <Detalle>Café &amp; té</Detalle>
</NotaCreditoElectronica>
`

func TestSignAndVerify(t *testing.T) {
	now := time.Date(2026, 12, 3, 16, 30, 0, 0, time.UTC)
	private, certificate := testCertificate(t, now.AddDate(-1, 0, 0), now.AddDate(1, 0, 0))
	signed, err := Sign([]byte(sampleDocument), NewKey(private, certificate), now)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Verify(signed)
	if err != nil {
		t.Fatalf("verify: %v\n%s", err, signed)
	}
	if !bytes.Equal(got.Raw, certificate.Raw) {
		t.Fatal("Verify must return the certificate of the signer")
	}
	text := string(signed)
	for _, part := range []string{
		`<xades:SigningTime>2026-12-03T10:30:00-06:00</xades:SigningTime>`,
		`<xades:Identifier>` + PolicyURI + `</xades:Identifier>`,
		`<ds:DigestValue>` + PolicyDigest + `</ds:DigestValue>`,
		`<ds:X509SerialNumber>1234567890123</ds:X509SerialNumber>`,
		`Algorithm="` + algEnveloped + `"`,
		"</ds:Signature></NotaCreditoElectronica>",
	} {
		if !strings.Contains(text, part) {
			t.Errorf("the signed XML must contain %s", part)
		}
	}
	// Removing the signature gives back the same document (enveloped).
	start := strings.Index(text, "<ds:Signature")
	end := strings.Index(text, "</ds:Signature>") + len("</ds:Signature>")
	if text[:start]+text[end:] != sampleDocument {
		t.Fatal("the signature must be the only change")
	}
	// A signed document is not signed twice.
	if _, err := Sign(signed, NewKey(private, certificate), now); err == nil {
		t.Fatal("signing a signed document must fail")
	}
}

func TestVerifyFindsChanges(t *testing.T) {
	now := time.Date(2026, 12, 3, 16, 30, 0, 0, time.UTC)
	private, certificate := testCertificate(t, now.AddDate(-1, 0, 0), now.AddDate(1, 0, 0))
	signed, err := Sign([]byte(sampleDocument), NewKey(private, certificate), now)
	if err != nil {
		t.Fatal(err)
	}
	changes := map[string][2]string{
		"document text":    {"Café &amp; té", "Cafe &amp; te"},
		"signing time":     {"2026-12-03T10:30:00-06:00", "2026-12-03T10:31:00-06:00"},
		"policy":           {PolicyDigest, "AAAA" + PolicyDigest[4:]},
		"signature method": {algRSASHA256, "http://www.w3.org/2000/09/xmldsig#rsa-sha1"},
	}
	for name, change := range changes {
		changed := strings.Replace(string(signed), change[0], change[1], 1)
		if changed == string(signed) {
			t.Fatalf("%s: nothing changed", name)
		}
		if _, err := Verify([]byte(changed)); err == nil {
			t.Errorf("%s: a changed document must not verify", name)
		}
	}
	swapped := strings.Replace(string(signed),
		"<ds:X509Certificate>", "<ds:X509Certificate>"+"X", 1)
	if _, err := Verify([]byte(swapped)); err == nil {
		t.Error("a damaged certificate must not verify")
	}
}

func TestOpenKey(t *testing.T) {
	now := time.Date(2026, 12, 3, 16, 30, 0, 0, time.UTC)
	private, certificate := testCertificate(t, now.AddDate(-1, 0, 0), now.AddDate(1, 0, 0))
	for name, encoder := range map[string]*pkcs12.Encoder{"modern": pkcs12.Modern, "legacy": pkcs12.LegacyDES} {
		p12, err := encoder.Encode(private, certificate, nil, "1234")
		if err != nil {
			t.Fatal(err)
		}
		key, err := OpenKey(p12, "1234", now)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if _, err := Sign([]byte(sampleDocument), key, now); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if _, err := OpenKey(p12, "9999", now); !errors.Is(err, ErrBadKey) {
			t.Fatalf("%s: wrong PIN = %v, want ErrBadKey", name, err)
		}
		if _, err := OpenKey(p12, "1234", now.AddDate(2, 0, 0)); !errors.Is(err, ErrKeyExpired) {
			t.Fatalf("%s: expired = %v, want ErrKeyExpired", name, err)
		}
	}
}
