package blinvoicereceived

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
	"time"
	"unicode"

	"github.com/emersion/go-message"
	_ "github.com/emersion/go-message/charset" // headers and texts in other charsets (ISO-8859-1, Windows-1252...)
	"github.com/emersion/go-message/mail"
)

// Reading an e-mail: subject, sender, date and the files invsys uses (XML,
// PDF, and the XML / PDF inside a ZIP). An e-mail forwarded "as attachment"
// is opened too. Every other file is ignored. E-mails are untrusted input:
// sizes and counts are limited.

const (
	fileXML = "xml"
	filePDF = "pdf"
	fileZIP = "zip"

	maxFilesPerEmail = 30
	maxZipEntries    = 30
	maxNestedEmails  = 2
)

type emailFile struct {
	Name        string
	ContentType string
	Type        string // xml | pdf
	Data        []byte
}

type parsedEmail struct {
	MessageID string
	From      string
	Subject   string
	Date      *time.Time
	Files     []emailFile
	Notes     []string
}

func parseEmail(raw []byte, s Settings) (*parsedEmail, error) {
	return parseEmailDepth(raw, s, 0)
}

func parseEmailDepth(raw []byte, s Settings, depth int) (*parsedEmail, error) {
	mr, err := mail.CreateReader(bytes.NewReader(raw))
	if mr == nil {
		return nil, fmt.Errorf("the e-mail could not be read: %w", err)
	}
	defer mr.Close()

	pe := &parsedEmail{}
	if subject, err := mr.Header.Subject(); err == nil {
		pe.Subject = clean(subject, 500)
	}
	if list, err := mr.Header.AddressList("From"); err == nil && len(list) > 0 {
		pe.From = clean(list[0].Address, 320)
		if list[0].Name != "" {
			pe.From = clean(fmt.Sprintf("%s <%s>", list[0].Name, list[0].Address), 320)
		}
	} else {
		pe.From = clean(mr.Header.Get("From"), 320)
	}
	if date, err := mr.Header.Date(); err == nil && !date.IsZero() {
		pe.Date = &date
	}
	if id, err := mr.Header.MessageID(); err == nil {
		pe.MessageID = clean(id, 500)
	}

	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil && !message.IsUnknownCharset(err) {
			pe.Notes = append(pe.Notes, "part of the e-mail could not be read")
			break
		}
		if len(pe.Files) >= maxFilesPerEmail {
			pe.Notes = append(pe.Notes, fmt.Sprintf("only the first %d files were read", maxFilesPerEmail))
			break
		}

		var header message.Header
		name := ""
		switch h := part.Header.(type) {
		case *mail.AttachmentHeader:
			header = h.Header
			name, _ = h.Filename()
		case *mail.InlineHeader:
			header = h.Header
			_, params, _ := h.ContentDisposition()
			name = params["filename"]
			if name == "" {
				_, params, _ = h.ContentType()
				name = params["name"]
			}
		default:
			continue
		}
		contentType, _, _ := header.ContentType()
		contentType = strings.ToLower(contentType)

		// An e-mail forwarded as an attachment: read its files too.
		if contentType == "message/rfc822" && depth < maxNestedEmails {
			data, tooBig := readLimited(part.Body, s.MaxEmailBytes)
			if tooBig {
				pe.Notes = append(pe.Notes, "a forwarded e-mail was too big")
				continue
			}
			if inner, err := parseEmailDepth(data, s, depth+1); err == nil {
				pe.Files = append(pe.Files, inner.Files...)
				pe.Notes = append(pe.Notes, inner.Notes...)
				if pe.Subject == "" {
					pe.Subject = inner.Subject
				}
			}
			continue
		}

		kind := fileType(name, contentType)
		if kind == "" {
			_, _ = io.Copy(io.Discard, io.LimitReader(part.Body, s.MaxEmailBytes))
			continue
		}
		data, tooBig := readLimited(part.Body, s.MaxFileBytes)
		if tooBig {
			pe.Notes = append(pe.Notes, fmt.Sprintf("file %s is bigger than %d MB", safeName(name, kind), s.MaxFileBytes/1024/1024))
			continue
		}
		if kind == fileZIP {
			files, notes := readZip(data, s)
			pe.Files = append(pe.Files, files...)
			pe.Notes = append(pe.Notes, notes...)
			continue
		}
		if kind == filePDF && !isPDF(data) {
			pe.Notes = append(pe.Notes, "file "+safeName(name, kind)+" is not a valid PDF")
			continue
		}
		pe.Files = append(pe.Files, emailFile{Name: safeName(name, kind), ContentType: contentTypeOf(kind), Type: kind, Data: data})
	}
	return pe, nil
}

// fileType returns xml, pdf, zip or "" (ignored) from the name and type.
func fileType(name, contentType string) string {
	ext := strings.ToLower(path.Ext(strings.TrimSpace(name)))
	switch {
	case ext == ".xml" || contentType == "application/xml" || contentType == "text/xml":
		return fileXML
	case ext == ".pdf" || contentType == "application/pdf":
		return filePDF
	case ext == ".zip" || contentType == "application/zip" || contentType == "application/x-zip-compressed":
		return fileZIP
	}
	return ""
}

func contentTypeOf(kind string) string {
	if kind == filePDF {
		return "application/pdf"
	}
	return "application/xml"
}

// readZip returns the XML and PDF files inside a ZIP (limited).
func readZip(data []byte, s Settings) ([]emailFile, []string) {
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, []string{"a ZIP file could not be opened"}
	}
	files := []emailFile{}
	notes := []string{}
	var total int64
	for i, f := range reader.File {
		if i >= maxZipEntries {
			notes = append(notes, fmt.Sprintf("only the first %d files of a ZIP were read", maxZipEntries))
			break
		}
		if f.FileInfo().IsDir() {
			continue
		}
		kind := fileType(f.Name, "")
		if kind != fileXML && kind != filePDF {
			continue
		}
		if f.UncompressedSize64 > uint64(s.MaxFileBytes) || total > 3*s.MaxFileBytes {
			notes = append(notes, "a file inside a ZIP was too big")
			continue
		}
		rc, err := f.Open()
		if err != nil {
			notes = append(notes, "a file inside a ZIP could not be read")
			continue
		}
		content, tooBig := readLimited(rc, s.MaxFileBytes)
		rc.Close()
		if tooBig {
			notes = append(notes, "a file inside a ZIP was too big")
			continue
		}
		if kind == filePDF && !isPDF(content) {
			notes = append(notes, "a file inside a ZIP is not a valid PDF")
			continue
		}
		total += int64(len(content))
		files = append(files, emailFile{Name: safeName(f.Name, kind), ContentType: contentTypeOf(kind), Type: kind, Data: content})
	}
	return files, notes
}

// readLimited reads up to max bytes; tooBig = there was more.
func readLimited(r io.Reader, max int64) ([]byte, bool) {
	data, err := io.ReadAll(io.LimitReader(r, max+1))
	if err != nil && len(data) == 0 {
		return nil, false
	}
	if int64(len(data)) > max {
		_, _ = io.Copy(io.Discard, r)
		return nil, true
	}
	return data, false
}

// safeName keeps only the base name, without control characters.
func safeName(name, kind string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	name = path.Base(strings.TrimSpace(name))
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == '"' || r == '/' {
			return -1
		}
		return r
	}, name)
	if name == "" || name == "." || name == "/" {
		name = "file." + kind
	}
	return clean(name, 200)
}

// clean trims and cuts a text to max runes (no control characters).
func clean(value string, max int) string {
	value = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == '\t' {
			return ' '
		}
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, value)
	value = strings.TrimSpace(value)
	runes := []rune(value)
	if len(runes) > max {
		value = string(runes[:max])
	}
	return value
}

// isPDF checks the PDF signature (a PDF starts with "%PDF-", maybe after a
// few bytes).
func isPDF(data []byte) bool {
	head := data
	if len(head) > 1024 {
		head = head[:1024]
	}
	return bytes.Contains(head, []byte("%PDF-"))
}
