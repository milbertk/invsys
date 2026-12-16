package blinvoiceplan

import (
	"bytes"
	"encoding/base64"
	"io"
	"mime"
	"mime/multipart"
	"net/mail"
	"strings"
	"testing"
	"time"
)

func TestMessageWithAttachments(t *testing.T) {
	c := EmailConfig{Host: "smtp.example.com", Port: "587", User: "u", Password: "p", From: "facturas@alephk.com", FromName: "AlephK Invoicing"}
	pdf := bytes.Repeat([]byte("%PDF-1.4 "), 50)
	raw := c.Message(Email{
		To: []string{"cliente@example.com"}, ReplyTo: "ventas@aleph.cr", Subject: "Factura electrónica 001",
		Body: "Hola\nAdjuntos", FromName: "Café Aleph\r\nBcc: x@y.z",
		Attachments: []Attachment{{FileName: "clave.pdf", ContentType: "application/pdf", Content: pdf}, {FileName: "clave.xml", ContentType: "application/xml", Content: []byte("<a/>")}},
	}, time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC))

	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(msg.Header.Get("From"), "Bcc") || msg.Header.Get("Bcc") != "" {
		t.Fatalf("header injection: %q", msg.Header.Get("From"))
	}
	from, err := mail.ParseAddress(msg.Header.Get("From"))
	if err != nil || from.Address != "facturas@alephk.com" || !strings.HasPrefix(from.Name, "Café Aleph") {
		t.Fatalf("from = %+v %v", from, err)
	}
	mediaType, params, err := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	if err != nil || mediaType != "multipart/mixed" {
		t.Fatalf("content type %q %v", mediaType, err)
	}
	reader := multipart.NewReader(msg.Body, params["boundary"])
	parts := []string{}
	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(part)
		if name := part.FileName(); name != "" {
			parts = append(parts, name)
			decoded, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(string(data), "\r\n", ""))
			if part.Header.Get("Content-Transfer-Encoding") != "base64" || err != nil {
				t.Fatalf("%s must be base64: %v", name, err)
			}
			if name == "clave.pdf" && !bytes.Equal(decoded, pdf) {
				t.Fatal("the PDF must arrive unchanged")
			}
		} else if !strings.Contains(string(data), "Hola\r\nAdjuntos") {
			t.Fatalf("text part = %q", data)
		}
	}
	if strings.Join(parts, ",") != "clave.pdf,clave.xml" {
		t.Fatalf("attachments = %v", parts)
	}
	if c.SMTPProblem() != "" || c.Problem() == "" {
		t.Fatal("SMTPProblem does not need SALES_EMAIL_TO; Problem does")
	}
}
