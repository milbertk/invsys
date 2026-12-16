package blhaciendasign

import (
	"bytes"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	pkcs12 "software.sslmate.com/src/go-pkcs12"
)

// Signature of the electronic documents (invsys #24, 2026-12-03).
//
// Hacienda (resolution MH-DGT-RES-0027-2024, v4.4) asks for an XAdES-EPES
// signature made with the .p12 key ("llave criptográfica") of the company,
// enveloped in the document (the last element of the root). invsys uses the
// structure that has worked with Hacienda for years (CRLibre and others):
//
//	ds:Signature Id="Signature-..."
//	  ds:SignedInfo   Canonical XML 1.0, RSA-SHA256 and three references (SHA-256):
//	                  1. URI=""                the document (transform enveloped-signature)
//	                  2. URI="#KeyInfoId-..."  the certificate
//	                  3. URI="#SignedProperties-..." (Type SignedProperties) the XAdES data
//	  ds:SignatureValue
//	  ds:KeyInfo      the certificate and its public key
//	  ds:Object       xades:QualifyingProperties -> xades:SignedProperties:
//	                  signing time (Costa Rica), certificate digest + issuer +
//	                  serial, the Hacienda signature policy (URI + SHA-256)
//
// The PIN and the private key exist only in memory while signing; they are
// never logged. After signing, the signature is verified again (Verify) so a
// wrong signature is never sent.

// XML namespaces and algorithms.
const (
	dsNamespace    = "http://www.w3.org/2000/09/xmldsig#"
	xadesNamespace = "http://uri.etsi.org/01903/v1.3.2#"
	algC14N        = "http://www.w3.org/TR/2001/REC-xml-c14n-20010315"
	algEnveloped   = "http://www.w3.org/2000/09/xmldsig#enveloped-signature"
	algRSASHA256   = "http://www.w3.org/2001/04/xmldsig-more#rsa-sha256"
	algSHA256      = "http://www.w3.org/2001/04/xmlenc#sha256"
	typeSignedProp = "http://uri.etsi.org/01903#SignedProperties"
)

// Signature policy of Hacienda: the URI and the SHA-256 (base64) of the
// resolution PDF, exactly as Hacienda publishes them.
const (
	PolicyURI    = "https://cdn.comprobanteselectronicos.go.cr/xml-schemas/Resoluci%C3%B3n_General_sobre_disposiciones_t%C3%A9cnicas_comprobantes_electr%C3%B3nicos_para_efectos_tributarios.pdf"
	PolicyDigest = "DWxin1xWOeI8OuWQXazh4VjLWAaCLAA954em7DMh0h8="
)

var (
	// ErrBadKey: the .p12 can not be opened with the saved PIN (or it is damaged).
	ErrBadKey = errors.New("the .p12 key of the company can not be opened with its PIN; upload it again in Company configuration")
	// ErrKeyExpired: the certificate of the .p12 expired (or is not valid yet).
	ErrKeyExpired = errors.New("the .p12 key of the company expired; upload the new key in Company configuration")
	// ErrNotRSA: Hacienda keys are RSA; any other key is refused.
	ErrNotRSA = errors.New("the .p12 key of the company is not an RSA key")
)

// costaRica is UTC-6 all year (no daylight saving time).
var costaRica = time.FixedZone("CST", -6*60*60)

// Key is an opened .p12 (only in memory).
type Key struct {
	private     *rsa.PrivateKey
	Certificate *x509.Certificate
}

// OpenKey opens the .p12 with its PIN and checks the certificate is valid at
// "now". The real reason of a failure is not returned (it could help someone
// guess the PIN).
func OpenKey(p12 []byte, pin string, now time.Time) (*Key, error) {
	private, certificate, _, err := pkcs12.DecodeChain(p12, pin)
	if err != nil || certificate == nil {
		return nil, ErrBadKey
	}
	rsaKey, ok := private.(*rsa.PrivateKey)
	if !ok {
		return nil, ErrNotRSA
	}
	if now.Before(certificate.NotBefore) || !now.Before(certificate.NotAfter) {
		return nil, ErrKeyExpired
	}
	return &Key{private: rsaKey, Certificate: certificate}, nil
}

// NewKey builds a Key from a private key and its certificate (tests).
func NewKey(private *rsa.PrivateKey, certificate *x509.Certificate) *Key {
	return &Key{private: private, Certificate: certificate}
}

// signatureIDs are the Id attributes of one signature.
type signatureIDs struct {
	Signature, SignedInfo, Reference, KeyInfo, SignedProperties, SignatureValue, Object, Qualifying string
}

func newIDs() (signatureIDs, error) {
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return signatureIDs{}, fmt.Errorf("failed to make the signature ids: %w", err)
	}
	raw[6] = (raw[6] & 0x0f) | 0x40 // UUID v4
	raw[8] = (raw[8] & 0x3f) | 0x80
	h := hex.EncodeToString(raw)
	u := h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32]
	return signatureIDs{
		Signature:        "Signature-" + u,
		SignedInfo:       "SignedInfo-" + u,
		Reference:        "Reference-" + u,
		KeyInfo:          "KeyInfoId-Signature-" + u,
		SignedProperties: "SignedProperties-Signature-" + u,
		SignatureValue:   "SignatureValue-" + u,
		Object:           "XadesObjectId-" + u,
		Qualifying:       "QualifyingProperties-" + u,
	}, nil
}

// signatureParts are the values written in the signature.
type signatureParts struct {
	ids            signatureIDs
	certificate    string // base64 DER
	modulus        string
	exponent       string
	signingTime    string
	certDigest     string
	issuerName     string
	serialNumber   string
	documentDigest string
	keyInfoDigest  string
	propsDigest    string
	signatureValue string
}

func escapeText(value string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(value))
	return b.String()
}

// build writes the ds:Signature element (no spaces between elements).
func (p signatureParts) build() string {
	var b strings.Builder
	ref := func(attrs, transforms, digest string) {
		b.WriteString(`<ds:Reference ` + attrs + `>`)
		b.WriteString(transforms)
		b.WriteString(`<ds:DigestMethod Algorithm="` + algSHA256 + `"></ds:DigestMethod>`)
		b.WriteString(`<ds:DigestValue>` + digest + `</ds:DigestValue>`)
		b.WriteString(`</ds:Reference>`)
	}
	b.WriteString(`<ds:Signature xmlns:ds="` + dsNamespace + `" Id="` + p.ids.Signature + `">`)
	b.WriteString(`<ds:SignedInfo Id="` + p.ids.SignedInfo + `">`)
	b.WriteString(`<ds:CanonicalizationMethod Algorithm="` + algC14N + `"></ds:CanonicalizationMethod>`)
	b.WriteString(`<ds:SignatureMethod Algorithm="` + algRSASHA256 + `"></ds:SignatureMethod>`)
	ref(`Id="`+p.ids.Reference+`" URI=""`,
		`<ds:Transforms><ds:Transform Algorithm="`+algEnveloped+`"></ds:Transform></ds:Transforms>`, p.documentDigest)
	ref(`Id="ReferenceKeyInfo" URI="#`+p.ids.KeyInfo+`"`, "", p.keyInfoDigest)
	ref(`Type="`+typeSignedProp+`" URI="#`+p.ids.SignedProperties+`"`, "", p.propsDigest)
	b.WriteString(`</ds:SignedInfo>`)
	b.WriteString(`<ds:SignatureValue Id="` + p.ids.SignatureValue + `">` + p.signatureValue + `</ds:SignatureValue>`)
	b.WriteString(`<ds:KeyInfo Id="` + p.ids.KeyInfo + `">`)
	b.WriteString(`<ds:X509Data><ds:X509Certificate>` + p.certificate + `</ds:X509Certificate></ds:X509Data>`)
	b.WriteString(`<ds:KeyValue><ds:RSAKeyValue><ds:Modulus>` + p.modulus + `</ds:Modulus><ds:Exponent>` + p.exponent + `</ds:Exponent></ds:RSAKeyValue></ds:KeyValue>`)
	b.WriteString(`</ds:KeyInfo>`)
	b.WriteString(`<ds:Object Id="` + p.ids.Object + `">`)
	b.WriteString(`<xades:QualifyingProperties xmlns:xades="` + xadesNamespace + `" Id="` + p.ids.Qualifying + `" Target="#` + p.ids.Signature + `">`)
	b.WriteString(`<xades:SignedProperties Id="` + p.ids.SignedProperties + `">`)
	b.WriteString(`<xades:SignedSignatureProperties>`)
	b.WriteString(`<xades:SigningTime>` + p.signingTime + `</xades:SigningTime>`)
	b.WriteString(`<xades:SigningCertificate><xades:Cert><xades:CertDigest>`)
	b.WriteString(`<ds:DigestMethod Algorithm="` + algSHA256 + `"></ds:DigestMethod><ds:DigestValue>` + p.certDigest + `</ds:DigestValue>`)
	b.WriteString(`</xades:CertDigest><xades:IssuerSerial>`)
	b.WriteString(`<ds:X509IssuerName>` + escapeText(p.issuerName) + `</ds:X509IssuerName><ds:X509SerialNumber>` + p.serialNumber + `</ds:X509SerialNumber>`)
	b.WriteString(`</xades:IssuerSerial></xades:Cert></xades:SigningCertificate>`)
	b.WriteString(`<xades:SignaturePolicyIdentifier><xades:SignaturePolicyId><xades:SigPolicyId>`)
	b.WriteString(`<xades:Identifier>` + PolicyURI + `</xades:Identifier>`)
	b.WriteString(`</xades:SigPolicyId><xades:SigPolicyHash>`)
	b.WriteString(`<ds:DigestMethod Algorithm="` + algSHA256 + `"></ds:DigestMethod><ds:DigestValue>` + PolicyDigest + `</ds:DigestValue>`)
	b.WriteString(`</xades:SigPolicyHash></xades:SignaturePolicyId></xades:SignaturePolicyIdentifier>`)
	b.WriteString(`</xades:SignedSignatureProperties>`)
	b.WriteString(`<xades:SignedDataObjectProperties><xades:DataObjectFormat ObjectReference="#` + p.ids.Reference + `">`)
	b.WriteString(`<xades:MimeType>text/xml</xades:MimeType><xades:Encoding>UTF-8</xades:Encoding>`)
	b.WriteString(`</xades:DataObjectFormat></xades:SignedDataObjectProperties>`)
	b.WriteString(`</xades:SignedProperties></xades:QualifyingProperties></ds:Object>`)
	b.WriteString(`</ds:Signature>`)
	return b.String()
}

// insertSignature puts the signature just before the end tag of the root
// element (nothing else changes, so removing it gives the same document).
func insertSignature(document []byte, signature string) ([]byte, error) {
	root, err := rootName(document)
	if err != nil {
		return nil, err
	}
	end := []byte("</" + root + ">")
	at := bytes.LastIndex(document, end)
	if at < 0 {
		return nil, fmt.Errorf("invalid XML: no </%s>", root)
	}
	if bytes.Contains(document, []byte(dsNamespace)) {
		return nil, errors.New("the document is already signed")
	}
	out := make([]byte, 0, len(document)+len(signature))
	out = append(out, document[:at]...)
	out = append(out, signature...)
	out = append(out, document[at:]...)
	return out, nil
}

// rootName returns the qualified name of the root element.
func rootName(document []byte) (string, error) {
	decoder := xml.NewDecoder(bytes.NewReader(document))
	for {
		token, err := decoder.RawToken()
		if err != nil {
			return "", fmt.Errorf("invalid XML: %w", err)
		}
		if start, ok := token.(xml.StartElement); ok {
			return qualified(start.Name), nil
		}
	}
}

func digestOf(data []byte) string {
	sum := sha256.Sum256(data)
	return base64.StdEncoding.EncodeToString(sum[:])
}

// Sign returns the document with the XAdES-EPES signature of the key.
// "now" is the signing time (shown in Costa Rica time).
func Sign(document []byte, key *Key, now time.Time) ([]byte, error) {
	if key == nil || key.private == nil || key.Certificate == nil {
		return nil, ErrBadKey
	}
	documentC14N, err := canonicalize(document, c14nTarget{})
	if err != nil {
		return nil, err
	}
	ids, err := newIDs()
	if err != nil {
		return nil, err
	}
	certDigest := sha256.Sum256(key.Certificate.Raw)
	parts := signatureParts{
		ids:            ids,
		certificate:    base64.StdEncoding.EncodeToString(key.Certificate.Raw),
		modulus:        base64.StdEncoding.EncodeToString(key.private.N.Bytes()),
		exponent:       base64.StdEncoding.EncodeToString(big.NewInt(int64(key.private.E)).Bytes()),
		signingTime:    now.In(costaRica).Format("2006-01-02T15:04:05-07:00"),
		certDigest:     base64.StdEncoding.EncodeToString(certDigest[:]),
		issuerName:     key.Certificate.Issuer.String(),
		serialNumber:   key.Certificate.SerialNumber.String(),
		documentDigest: digestOf(documentC14N),
	}

	// 1. Digests of the KeyInfo and of the SignedProperties, in place.
	draft, err := insertSignature(document, parts.build())
	if err != nil {
		return nil, err
	}
	keyInfo, err := canonicalize(draft, c14nTarget{id: ids.KeyInfo})
	if err != nil {
		return nil, err
	}
	props, err := canonicalize(draft, c14nTarget{id: ids.SignedProperties})
	if err != nil {
		return nil, err
	}
	parts.keyInfoDigest = digestOf(keyInfo)
	parts.propsDigest = digestOf(props)

	// 2. The RSA signature of the canonical SignedInfo.
	draft, err = insertSignature(document, parts.build())
	if err != nil {
		return nil, err
	}
	signedInfo, err := canonicalize(draft, c14nTarget{signedInfo: true})
	if err != nil {
		return nil, err
	}
	hashed := sha256.Sum256(signedInfo)
	value, err := rsa.SignPKCS1v15(rand.Reader, key.private, crypto.SHA256, hashed[:])
	if err != nil {
		return nil, fmt.Errorf("failed to sign: %w", err)
	}
	parts.signatureValue = base64.StdEncoding.EncodeToString(value)

	signed, err := insertSignature(document, parts.build())
	if err != nil {
		return nil, err
	}
	// 3. Never send a signature that does not verify.
	if _, err := Verify(signed); err != nil {
		return nil, fmt.Errorf("the new signature does not verify: %w", err)
	}
	return signed, nil
}
