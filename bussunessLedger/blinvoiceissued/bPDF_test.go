package blinvoiceissued

import (
	"bytes"
	"compress/zlib"
	"io"
	"strings"
	"testing"
)

// pdfText inflates the content streams of a PDF so its text can be searched.
func pdfText(t *testing.T, data []byte) string {
	t.Helper()
	var out strings.Builder
	rest := data
	for {
		start := bytes.Index(rest, []byte("stream\n"))
		if start < 0 {
			break
		}
		rest = rest[start+len("stream\n"):]
		end := bytes.Index(rest, []byte("endstream"))
		if end < 0 {
			break
		}
		if r, err := zlib.NewReader(bytes.NewReader(rest[:end])); err == nil {
			plain, _ := io.ReadAll(r)
			out.Write(plain)
		}
		rest = rest[end:]
	}
	return out.String()
}

// TestPDFPoweredBy: every page of the letter PDF ends with the "Powered by" line (change #32).
func TestPDFPoweredBy(t *testing.T) {
	doc := docWithParties(t, &party{Name: "Cliente", Emails: []string{"cliente@example.com"}})
	view := &DocumentView{IssuedDocumentS: *doc, DocumentName: "Factura electrónica"}
	data, err := buildPDF(view, nil)
	if err != nil {
		t.Fatal(err)
	}
	text := pdfText(t, data)
	if !strings.Contains(text, "(Powered by Aleph Invoicing)") {
		t.Fatalf("the PDF must have the Powered by line")
	}
	if !strings.Contains(text, "Comprobante electr") && !strings.Contains(text, "Documento interno") {
		t.Fatalf("the legal line must still be there")
	}
}

// #54 (2026-12-14): a brand first with "Una marca de <legal name>", the activity
// codes and the legal line at the end.
func TestPDFBrandActivityAndLegal(t *testing.T) {
	raw := []byte(`{"company":{"name":"Kuantumk S.A.","commercialName":"Kuantum","identification":"3101789271","activityCode":"620100"},` +
		`"counterpart":{"name":"Cliente","identification":"111080737","activityCode":"523101"},"brand":{"brandId":1,"name":"Kuantum"}}`)
	doc := docWithParties(t, nil)
	doc.Parties = raw
	data, err := buildPDF(&DocumentView{IssuedDocumentS: *doc, DocumentName: "Factura electrónica"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	text := pdfText(t, data)
	for _, want := range []string{"(Kuantum)", "(Una marca de Kuantumk S.A.)", "Actividad econ", "620100", "523101", "emitido conforme a la Resoluci"} {
		if !strings.Contains(text, want) {
			t.Fatalf("the PDF must have %q", want)
		}
	}
	// Without a brand: the legal name first and no "Una marca de".
	plain := docWithParties(t, &party{Name: "Cliente"})
	data, err = buildPDF(&DocumentView{IssuedDocumentS: *plain, DocumentName: "Factura electrónica"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	text = pdfText(t, data)
	if !strings.Contains(text, "(Empresa Legal SA)") || strings.Contains(text, "Una marca de") {
		t.Fatalf("a document of the company keeps its header")
	}
}
