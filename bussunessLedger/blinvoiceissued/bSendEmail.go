package blinvoiceissued

import (
	"encoding/json"
	"fmt"
	"log"
	"net/mail"
	"strings"
	"time"

	"github.com/milbertk/invsys/bussunessLedger/blinvoiceplan"
	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
	"github.com/milbertk/invsys/dataBasesLedger/invoiceissued"
)

// E-mail of an accepted document to the customer (invsys #24, 2026-12-03):
// the PDF, the signed XML and the answer of Hacienda, sent with the SMTP_*
// settings of the server (.env, the same as the plan e-mails; no new
// settings). The message goes "from" the name of the company, and the
// customer's answers go to the e-mail of the company (Reply-To).
//
// Automatic: once, right after Hacienda accepts the document, to the e-mails
// of the customer saved with the document; a failure is tried again 10
// minutes later, up to 3 times. "Resend e-mail" sends it again, to those
// addresses or to the ones typed on the screen.

const (
	maxEmailAttempts = 3
	emailRetryWait   = 10 * time.Minute
	maxEmailTo       = 5
)

var (
	emailConfigFn = blinvoiceplan.LoadEmailConfig
	emailSendFn   = func(c blinvoiceplan.EmailConfig, e blinvoiceplan.Email) error { return c.Send(e) }
)

// EmailInput is the body of POST .../{issuedId}/email ("" = the e-mails of
// the customer saved with the document).
type EmailInput struct {
	To string `json:"to"`
}

// cleanEmails splits "a@b.com, c@d.com" and keeps the valid addresses
// (no duplicates, at most maxEmailTo) (pure, tested).
func cleanEmails(values []string) ([]string, error) {
	list := []string{}
	seen := map[string]bool{}
	for _, value := range values {
		for _, part := range strings.FieldsFunc(value, func(r rune) bool { return r == ',' || r == ';' || r == ' ' }) {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			address, err := mail.ParseAddress(part)
			if err != nil || address.Address != part || !strings.Contains(part[strings.LastIndex(part, "@")+1:], ".") {
				return nil, invalid("%q is not a valid e-mail address", part)
			}
			key := strings.ToLower(part)
			if !seen[key] {
				seen[key] = true
				list = append(list, part)
			}
		}
	}
	if len(list) > maxEmailTo {
		return nil, invalid("up to %d e-mail addresses", maxEmailTo)
	}
	return list, nil
}

// documentEmails: the e-mails of the customer (supplier in a purchase
// invoice) saved with the document; invalid ones are skipped.
func documentEmails(doc *invoiceissued.IssuedDocumentS) []string {
	candidates := []string{}
	var parties partiesView
	if err := json.Unmarshal(doc.Parties, &parties); err == nil && parties.Counterpart != nil {
		candidates = append(candidates, parties.Counterpart.Emails...)
	}
	if doc.ReceiverEmail != nil {
		candidates = append(candidates, *doc.ReceiverEmail)
	}
	list := []string{}
	for _, c := range candidates {
		if valid, err := cleanEmails([]string{c}); err == nil {
			for _, v := range valid {
				dup := false
				for _, l := range list {
					dup = dup || strings.EqualFold(l, v)
				}
				if !dup && len(list) < maxEmailTo {
					list = append(list, v)
				}
			}
		}
	}
	return list
}

// emailAuto is the automatic e-mail (job): only while it was never sent and
// fewer than maxEmailAttempts were tried.
func (s *sender) emailAuto() (string, error) {
	doc := s.doc
	to := documentEmails(doc)
	if doc.EmailSentAt != nil || doc.EmailAttempts >= maxEmailAttempts || len(to) == 0 {
		return "", invoiceissued.SetNextAttempt(s.db, doc.CompanyID, doc.IssuedID, nil, doc.LastError)
	}
	return s.deliver(to, true)
}

// buildDocumentEmail writes the message to the customer (pure, tested).
func buildDocumentEmail(view *DocumentView, to []string, attachments []blinvoiceplan.Attachment) blinvoiceplan.Email {
	var parties partiesView
	_ = json.Unmarshal(view.Parties, &parties)
	company := parties.Company.Name
	if strings.TrimSpace(parties.Company.CommercialName) != "" {
		company = parties.Company.CommercialName
	}
	replyTo := ""
	if len(parties.Company.Emails) > 0 {
		replyTo = parties.Company.Emails[0]
	}
	if parties.Brand != nil && parties.Brand.Email != "" { // #44: answers go to the brand
		replyTo = parties.Brand.Email
	}
	greeting := "Estimado(a) cliente:"
	if view.ReceiverName != nil && strings.TrimSpace(*view.ReceiverName) != "" {
		greeting = "Estimado(a) " + strings.TrimSpace(*view.ReceiverName) + ":"
	}
	key := ""
	if view.DocumentKey != nil {
		key = *view.DocumentKey
	}
	lines := []string{
		greeting,
		"",
		fmt.Sprintf("Le enviamos la %s N.º %s emitida por %s el %s.", view.DocumentName, view.Consecutive, company,
			view.IssuedAt.In(costaRicaTime).Format("02/01/2006")),
		"",
		"Clave: " + key,
		"Total: " + view.Currency + " " + pdfMoney(view.Total),
		"Estado en Hacienda: Aceptado",
		"",
		"Archivos adjuntos:",
	}
	for _, a := range attachments {
		lines = append(lines, "  - "+a.FileName)
	}
	lines = append(lines, "", company)
	if replyTo != "" {
		lines = append(lines, replyTo)
	}
	lines = append(lines, "", "--", PoweredBy)
	return blinvoiceplan.Email{
		To:          to,
		ReplyTo:     replyTo,
		FromName:    company,
		Subject:     fmt.Sprintf("%s %s - %s", view.DocumentName, view.Consecutive, company),
		Body:        strings.Join(lines, "\n"),
		Attachments: attachments,
	}
}

// costaRicaTime: UTC-6 all year.
var costaRicaTime = time.FixedZone("CST", -6*60*60)

// smtpError keeps the error of the mail server short and on one line.
func smtpError(err error) string {
	text := strings.Join(strings.Fields(err.Error()), " ")
	if len([]rune(text)) > 200 {
		text = string([]rune(text)[:200])
	}
	return text
}

// deliver sends the e-mail with the three files and saves the result.
func (s *sender) deliver(to []string, auto bool) (string, error) {
	doc := s.doc
	config := emailConfigFn()
	if problem := config.SMTPProblem(); problem != "" {
		message := "E-mail is off on the server: " + problem + "."
		if err := invoiceissued.UpdateEmail(s.db, doc.CompanyID, doc.IssuedID, invoiceissued.EmailUpdate{Error: &message}); err != nil {
			return "", err
		}
		if !auto {
			return "", ErrEmailOff
		}
		return message, nil
	}
	view, err := BGetIssuedDocument(doc.CompanyID, doc.IssuedID)
	if err != nil {
		return "", err
	}
	key := s.key()
	pdf, err := buildPDF(view, loadDocumentLogo(doc.CompanyID, view.Parties)) // #44
	if err != nil {
		return "", err
	}
	attachments := []blinvoiceplan.Attachment{{FileName: key + ".pdf", ContentType: "application/pdf", Content: pdf}}
	for _, kind := range []string{invoiceissued.FileSignedXML, invoiceissued.FileHaciendaXML} {
		file, err := invoiceissued.SelectFileContent(doc.CompanyID, doc.IssuedID, kind)
		if err != nil {
			return "", err
		}
		if file != nil {
			attachments = append(attachments, blinvoiceplan.Attachment{FileName: file.FileName, ContentType: "application/xml", Content: file.Content})
		}
	}

	email := buildDocumentEmail(view, to, attachments)
	if err := emailSendFn(config, email); err != nil {
		message := "The e-mail could not be sent: " + smtpError(err)
		var next *time.Time
		if auto && doc.EmailAttempts+1 < maxEmailAttempts {
			next = timePtr(s.now.Add(emailRetryWait))
			message += " (invsys tries again in 10 minutes)"
		}
		log.Printf("[sending] e-mail issuedId=%d failed: %s", doc.IssuedID, smtpError(err))
		if err := invoiceissued.UpdateEmail(s.db, doc.CompanyID, doc.IssuedID, invoiceissued.EmailUpdate{Error: &message, NextAttemptAt: next}); err != nil {
			return "", err
		}
		return message, nil
	}
	sentTo := strings.Join(to, ", ")
	if err := invoiceissued.UpdateEmail(s.db, doc.CompanyID, doc.IssuedID, invoiceissued.EmailUpdate{SentTo: &sentTo}); err != nil {
		return "", err
	}
	text := "Enviado por correo a " + sentTo
	if err := invoiceissued.InsertEvent(s.db, doc.IssuedID, invoiceissued.EventEmailed, &text, nil, ""); err != nil {
		return "", err
	}
	return "E-mailed to " + sentTo + ".", nil
}

// BEmailDocument is "Resend e-mail": an accepted document, to the addresses
// typed (or the ones of the customer).
func BEmailDocument(companyID string, issuedID int64, input EmailInput) (*SendingResultView, error) {
	companyID = strings.TrimSpace(companyID)
	to, err := cleanEmails([]string{input.To})
	if err != nil {
		return nil, err
	}
	unlock, ok := lockDocument(issuedID)
	if !ok {
		return nil, ErrSendingBusy
	}
	message, err := func() (string, error) {
		defer unlock()
		db, err := dbmanager.GetPostgresDB()
		if err != nil {
			return "", err
		}
		doc, err := invoiceissued.SelectDocument(db, companyID, issuedID, false)
		if err != nil {
			return "", err
		}
		if doc == nil {
			return "", ErrNotFound
		}
		if !doc.Electronic || doc.HaciendaStatus != invoiceissued.HaciendaAccepted {
			return "", invalid("only documents accepted by Hacienda are e-mailed")
		}
		if len(to) == 0 {
			to = documentEmails(doc)
		}
		if len(to) == 0 {
			return "", invalid("the customer has no e-mail; type an e-mail address")
		}
		s := &sender{db: db, doc: doc, manual: true, now: sendNow()}
		return s.deliver(to, false)
	}()
	if err != nil {
		return nil, err
	}
	return resultOf(companyID, issuedID, message)
}
