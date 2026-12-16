package blhaciendasign

import (
	"bytes"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"strings"
)

// Verify checks an XAdES-EPES signature made by Sign (invsys #24): the RSA
// signature of the SignedInfo, the three digests, the certificate digest and
// the Hacienda policy. It returns the certificate of the signer.
//
// Only what Sign writes is accepted (Canonical XML 1.0, RSA-SHA256, SHA-256);
// it is the check that runs after every signature, not a general verifier.

type xmlAlgorithm struct {
	Algorithm string `xml:"Algorithm,attr"`
}

type xmlReference struct {
	ID           string         `xml:"Id,attr"`
	URI          string         `xml:"URI,attr"`
	Type         string         `xml:"Type,attr"`
	Transforms   []xmlAlgorithm `xml:"http://www.w3.org/2000/09/xmldsig# Transforms>Transform"`
	DigestMethod xmlAlgorithm   `xml:"http://www.w3.org/2000/09/xmldsig# DigestMethod"`
	DigestValue  string         `xml:"http://www.w3.org/2000/09/xmldsig# DigestValue"`
}

type xmlDigest struct {
	DigestMethod xmlAlgorithm `xml:"http://www.w3.org/2000/09/xmldsig# DigestMethod"`
	DigestValue  string       `xml:"http://www.w3.org/2000/09/xmldsig# DigestValue"`
}

type xmlSignedProperties struct {
	ID          string      `xml:"Id,attr"`
	SigningTime string      `xml:"http://uri.etsi.org/01903/v1.3.2# SignedSignatureProperties>SigningTime"`
	CertDigests []xmlDigest `xml:"http://uri.etsi.org/01903/v1.3.2# SignedSignatureProperties>SigningCertificate>Cert>CertDigest"`
	PolicyID    string      `xml:"http://uri.etsi.org/01903/v1.3.2# SignedSignatureProperties>SignaturePolicyIdentifier>SignaturePolicyId>SigPolicyId>Identifier"`
	PolicyHash  xmlDigest   `xml:"http://uri.etsi.org/01903/v1.3.2# SignedSignatureProperties>SignaturePolicyIdentifier>SignaturePolicyId>SigPolicyHash"`
}

type xmlSignature struct {
	ID         string `xml:"Id,attr"`
	SignedInfo struct {
		Canonicalization xmlAlgorithm   `xml:"http://www.w3.org/2000/09/xmldsig# CanonicalizationMethod"`
		Method           xmlAlgorithm   `xml:"http://www.w3.org/2000/09/xmldsig# SignatureMethod"`
		References       []xmlReference `xml:"http://www.w3.org/2000/09/xmldsig# Reference"`
	} `xml:"http://www.w3.org/2000/09/xmldsig# SignedInfo"`
	Value        string   `xml:"http://www.w3.org/2000/09/xmldsig# SignatureValue"`
	Certificates []string `xml:"http://www.w3.org/2000/09/xmldsig# KeyInfo>X509Data>X509Certificate"`
	Objects      []struct {
		// (a path "Object>QualifyingProperties" needs one namespace for both)
		Qualifying []struct {
			Target           string              `xml:"Target,attr"`
			SignedProperties xmlSignedProperties `xml:"http://uri.etsi.org/01903/v1.3.2# SignedProperties"`
		} `xml:"http://uri.etsi.org/01903/v1.3.2# QualifyingProperties"`
	} `xml:"http://www.w3.org/2000/09/xmldsig# Object"`
}

type xmlSignedDocument struct {
	XMLName    xml.Name
	Signatures []xmlSignature `xml:"http://www.w3.org/2000/09/xmldsig# Signature"`
}

// ErrBadSignature: the signature does not verify.
var ErrBadSignature = errors.New("invalid signature")

func badSignature(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrBadSignature, fmt.Sprintf(format, args...))
}

func compact(value string) string {
	return strings.Join(strings.Fields(value), "")
}

// Verify checks the signature of a signed document.
func Verify(signed []byte) (*x509.Certificate, error) {
	var doc xmlSignedDocument
	decoder := xml.NewDecoder(bytes.NewReader(signed))
	decoder.Strict = true
	if err := decoder.Decode(&doc); err != nil {
		return nil, fmt.Errorf("invalid XML: %w", err)
	}
	if len(doc.Signatures) != 1 {
		return nil, badSignature("the document must have one ds:Signature at the end, found %d", len(doc.Signatures))
	}
	sig := doc.Signatures[0]
	if sig.SignedInfo.Canonicalization.Algorithm != algC14N {
		return nil, badSignature("canonicalization %q", sig.SignedInfo.Canonicalization.Algorithm)
	}
	if sig.SignedInfo.Method.Algorithm != algRSASHA256 {
		return nil, badSignature("signature method %q", sig.SignedInfo.Method.Algorithm)
	}
	if len(sig.Certificates) != 1 {
		return nil, badSignature("one X509Certificate expected")
	}
	der, err := base64.StdEncoding.DecodeString(compact(sig.Certificates[0]))
	if err != nil {
		return nil, badSignature("certificate is not base64")
	}
	certificate, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, badSignature("certificate can not be read")
	}
	public, ok := certificate.PublicKey.(*rsa.PublicKey)
	if !ok {
		return nil, badSignature("the certificate key is not RSA")
	}

	// The RSA signature of the canonical SignedInfo.
	signedInfo, err := canonicalize(signed, c14nTarget{signedInfo: true})
	if err != nil {
		return nil, err
	}
	value, err := base64.StdEncoding.DecodeString(compact(sig.Value))
	if err != nil {
		return nil, badSignature("SignatureValue is not base64")
	}
	hashed := sha256.Sum256(signedInfo)
	if err := rsa.VerifyPKCS1v15(public, crypto.SHA256, hashed[:], value); err != nil {
		return nil, badSignature("the SignatureValue does not match the SignedInfo")
	}

	// The references.
	var document, signedProps bool
	propsID := ""
	for _, ref := range sig.SignedInfo.References {
		if ref.DigestMethod.Algorithm != algSHA256 {
			return nil, badSignature("digest method %q", ref.DigestMethod.Algorithm)
		}
		var target c14nTarget
		switch {
		case ref.URI == "":
			if len(ref.Transforms) == 0 || ref.Transforms[0].Algorithm != algEnveloped ||
				(len(ref.Transforms) == 2 && ref.Transforms[1].Algorithm != algC14N) || len(ref.Transforms) > 2 {
				return nil, badSignature("the document reference must use the enveloped-signature transform")
			}
			target = c14nTarget{skipSignature: true}
			document = true
		case strings.HasPrefix(ref.URI, "#") && len(ref.URI) > 1:
			for _, t := range ref.Transforms {
				if t.Algorithm != algC14N {
					return nil, badSignature("transform %q", t.Algorithm)
				}
			}
			target = c14nTarget{id: ref.URI[1:]}
			if ref.Type == typeSignedProp {
				signedProps = true
				propsID = ref.URI[1:]
			}
		default:
			return nil, badSignature("reference %q", ref.URI)
		}
		data, err := canonicalize(signed, target)
		if err != nil {
			return nil, err
		}
		if digestOf(data) != compact(ref.DigestValue) {
			return nil, badSignature("the digest of reference %q does not match", ref.URI)
		}
	}
	if !document || !signedProps {
		return nil, badSignature("the document and the SignedProperties must be signed")
	}

	// XAdES-EPES: the signed properties of this signature.
	var qualifying []xmlSignedProperties
	for _, object := range sig.Objects {
		for _, q := range object.Qualifying {
			if q.Target == "#"+sig.ID {
				qualifying = append(qualifying, q.SignedProperties)
			}
		}
	}
	if len(qualifying) != 1 {
		return nil, badSignature("one xades:QualifyingProperties for this signature expected")
	}
	props := qualifying[0]
	if props.ID != propsID {
		return nil, badSignature("the signed reference is not the xades:SignedProperties")
	}
	if strings.TrimSpace(props.SigningTime) == "" {
		return nil, badSignature("no xades:SigningTime")
	}
	if strings.TrimSpace(props.PolicyID) != PolicyURI || compact(props.PolicyHash.DigestValue) != PolicyDigest ||
		props.PolicyHash.DigestMethod.Algorithm != algSHA256 {
		return nil, badSignature("the signature policy is not the Hacienda policy")
	}
	certDigest := sha256.Sum256(certificate.Raw)
	if len(props.CertDigests) != 1 || props.CertDigests[0].DigestMethod.Algorithm != algSHA256 ||
		compact(props.CertDigests[0].DigestValue) != base64.StdEncoding.EncodeToString(certDigest[:]) {
		return nil, badSignature("the SigningCertificate digest does not match the certificate")
	}
	return certificate, nil
}
