package blinvoiceplan

import (
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"fmt"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/milbertk/invsys/dataBasesLedger/invoiceplan"
)

// Emails of the plan / API requests (invsys #8). Settings in .env (never in
// git), same names as usersAppAK plus SALES_EMAIL_TO:
//
//	SMTP_HOST, SMTP_PORT (587 = STARTTLS, 465 = TLS), SMTP_USER, SMTP_PASSWORD,
//	SMTP_FROM (default SMTP_USER), SMTP_FROM_NAME (default "AlephK Invoicing"),
//	SALES_EMAIL_TO (one or more addresses, comma separated).
//
// When they are missing the request is still saved and the log says so.

// EmailConfig is the SMTP configuration (the password is never logged).
type EmailConfig struct {
	Host     string
	Port     string
	User     string
	Password string
	From     string
	FromName string
	SalesTo  []string
}

// Email is one message to send.
type Email struct {
	To      []string
	ReplyTo string
	Subject string
	Body    string
	// FromName replaces SMTP_FROM_NAME for this message (invsys #24: the
	// name of the company that issued the document).
	FromName    string
	Attachments []Attachment // invsys #24
}

// Attachment is a file sent with an e-mail (invsys #24).
type Attachment struct {
	FileName    string
	ContentType string
	Content     []byte
}

func env(name, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(name)); v != "" {
		return v
	}
	return fallback
}

// LoadEmailConfig reads the settings from the environment.
func LoadEmailConfig() EmailConfig {
	user := env("SMTP_USER", "")
	config := EmailConfig{
		Host:     env("SMTP_HOST", ""),
		Port:     env("SMTP_PORT", "587"),
		User:     user,
		Password: os.Getenv("SMTP_PASSWORD"),
		From:     env("SMTP_FROM", user),
		FromName: env("SMTP_FROM_NAME", "AlephK Invoicing"),
	}
	for _, part := range strings.Split(env("SALES_EMAIL_TO", ""), ",") {
		if part = strings.TrimSpace(part); part != "" {
			config.SalesTo = append(config.SalesTo, part)
		}
	}
	return config
}

// Problem returns "" when the emails can be sent, otherwise what is missing
// (never a secret).
func (c EmailConfig) Problem() string {
	return c.problem(true)
}

// SMTPProblem is Problem without SALES_EMAIL_TO: e-mails to customers
// (invsys #24) do not need the sales address.
func (c EmailConfig) SMTPProblem() string {
	return c.problem(false)
}

func (c EmailConfig) problem(sales bool) string {
	missing := []string{}
	if c.Host == "" {
		missing = append(missing, "SMTP_HOST")
	}
	if c.User == "" {
		missing = append(missing, "SMTP_USER")
	}
	if c.Password == "" {
		missing = append(missing, "SMTP_PASSWORD")
	}
	if sales && len(c.SalesTo) == 0 {
		missing = append(missing, "SALES_EMAIL_TO")
	}
	if len(missing) > 0 {
		return "set " + strings.Join(missing, ", ") + " in .env"
	}
	if _, err := strconv.Atoi(c.Port); err != nil {
		return "SMTP_PORT must be a number (587 or 465)"
	}
	return ""
}

// Summary is one safe log line about the email settings (startup).
func (c EmailConfig) Summary() string {
	if problem := c.Problem(); problem != "" {
		return "off (" + problem + ")"
	}
	return fmt.Sprintf("on (%s:%s, sales: %s)", c.Host, c.Port, strings.Join(c.SalesTo, ", "))
}

// oneLine removes line breaks (no header injection from user data).
func oneLine(value string) string {
	value = strings.NewReplacer("\r", " ", "\n", " ").Replace(value)
	return strings.TrimSpace(value)
}

func dash(value string) string {
	if strings.TrimSpace(value) == "" {
		return "-"
	}
	return value
}

func strValue(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// PlanPriceText describes the price of a plan (pure, tested).
func PlanPriceText(plan *invoiceplan.PlanS, language string) string {
	if plan == nil {
		return ""
	}
	es := language == "es"
	if plan.BillingType == "POSTPAID" {
		unit := 0.0
		if plan.UnitPrice != nil {
			unit = *plan.UnitPrice
		}
		if es {
			return fmt.Sprintf("%s %.2f por documento (pospago, requiere contrato)", plan.Currency, unit)
		}
		return fmt.Sprintf("%s %.2f per document (postpaid, contract required)", plan.Currency, unit)
	}
	if plan.Price == 0 {
		if es {
			return "Gratis"
		}
		return "Free"
	}
	if es {
		return fmt.Sprintf("%s %.2f por mes", plan.Currency, plan.Price)
	}
	return fmt.Sprintf("%s %.2f per month", plan.Currency, plan.Price)
}

// PlanLimitText describes the document limit of a plan (pure, tested).
func PlanLimitText(plan *invoiceplan.PlanS, language string) string {
	if plan == nil {
		return ""
	}
	es := language == "es"
	if plan.DocumentsLimit == nil {
		if es {
			return "Documentos sin límite"
		}
		return "No document limit"
	}
	if plan.LimitPeriod == "TOTAL" {
		days := 0
		if plan.TrialDays != nil {
			days = *plan.TrialDays
		}
		if es {
			return fmt.Sprintf("%d documentos en total, %d días", *plan.DocumentsLimit, days)
		}
		return fmt.Sprintf("%d documents in total, %d days", *plan.DocumentsLimit, days)
	}
	if es {
		return fmt.Sprintf("%d documentos por mes", *plan.DocumentsLimit)
	}
	return fmt.Sprintf("%d documents per month", *plan.DocumentsLimit)
}

func planName(plan *invoiceplan.PlanS, language string) string {
	if plan == nil {
		return ""
	}
	if language == "es" {
		return plan.NameEs
	}
	return plan.NameEn
}

// BuildSalesEmail is the message for the sales team (English, all the data).
func BuildSalesEmail(c EmailConfig, r invoiceplan.PlanRequestS, plan *invoiceplan.PlanS, status string, user Requester) Email {
	lines := []string{}
	var subject string
	if r.RequestType == invoiceplan.RequestTypeAPI {
		subject = fmt.Sprintf("[Invoicing API request] %s — %s", r.RequestCode, oneLine(user.CompanyName))
		lines = append(lines, "New API access request "+r.RequestCode, "")
	} else {
		subject = fmt.Sprintf("[Invoicing plan request] %s — %s — %s", r.RequestCode, plan.PlanCode, oneLine(user.CompanyName))
		lines = append(lines,
			"New invoicing plan request "+r.RequestCode,
			"",
			"Plan: "+plan.NameEn+" ("+plan.PlanCode+", "+plan.InvoiceType+")",
			"Price: "+PlanPriceText(plan, "en"),
			"Documents: "+PlanLimitText(plan, "en"),
			"Status: "+status,
		)
		if status == invoiceplan.StatusPending {
			lines = append(lines, "Activate or reject it with invsys sql/05_activate_plan.sql.")
		} else {
			lines = append(lines, "This plan is activated automatically (auto_activate).")
		}
		lines = append(lines, "")
	}
	lines = append(lines,
		"Company: "+dash(user.CompanyName)+" ("+r.CompanyID+")",
		"User: "+dash(strValue(r.UserEmail)),
		"",
		"Contact name: "+r.ContactName,
		"Contact email: "+r.ContactEmail,
		"Contact phone: "+dash(strValue(r.ContactPhone)),
		"Preferred contact: "+r.PreferredContact,
		"Customer language: "+r.Language,
		"",
		"Message:",
		dash(strValue(r.Message)),
	)
	return Email{To: c.SalesTo, ReplyTo: r.ContactEmail, Subject: subject, Body: strings.Join(lines, "\n")}
}

// BuildCustomerEmail is the confirmation for the customer (their language).
func BuildCustomerEmail(c EmailConfig, r invoiceplan.PlanRequestS, plan *invoiceplan.PlanS, status string, user Requester) Email {
	es := r.Language == "es"
	lines := []string{}
	var subject string
	hello := "Hello " + r.ContactName + ","
	if es {
		hello = "Hola " + r.ContactName + ","
	}
	lines = append(lines, hello, "")

	switch {
	case r.RequestType == invoiceplan.RequestTypeAPI && es:
		subject = "Recibimos su solicitud de acceso a la API — " + r.RequestCode
		lines = append(lines,
			"Recibimos su solicitud de acceso a la API del sistema de facturación AlephK para "+dash(user.CompanyName)+".",
			"Nuestro equipo de ventas le contactará pronto.",
		)
	case r.RequestType == invoiceplan.RequestTypeAPI:
		subject = "We received your API access request — " + r.RequestCode
		lines = append(lines,
			"We received your API access request for the AlephK invoicing system for "+dash(user.CompanyName)+".",
			"Our sales team will contact you soon.",
		)
	case status == invoiceplan.StatusActive && es:
		subject = "Su plan " + plan.NameEs + " está activo — " + r.RequestCode
		lines = append(lines,
			"Su plan "+plan.NameEs+" del sistema de facturación AlephK ya está activo para "+dash(user.CompanyName)+".",
			"Precio: "+PlanPriceText(plan, "es"),
			"Documentos: "+PlanLimitText(plan, "es"),
		)
	case status == invoiceplan.StatusActive:
		subject = "Your " + plan.NameEn + " plan is active — " + r.RequestCode
		lines = append(lines,
			"Your "+plan.NameEn+" plan of the AlephK invoicing system is now active for "+dash(user.CompanyName)+".",
			"Price: "+PlanPriceText(plan, "en"),
			"Documents: "+PlanLimitText(plan, "en"),
		)
	case es:
		subject = "Recibimos su solicitud del plan " + plan.NameEs + " — " + r.RequestCode
		lines = append(lines,
			"Recibimos su solicitud del plan "+plan.NameEs+" del sistema de facturación AlephK para "+dash(user.CompanyName)+".",
			"Precio: "+PlanPriceText(plan, "es"),
			"Documentos: "+PlanLimitText(plan, "es"),
			"",
			"Su plan está PENDIENTE DE ACTIVACIÓN. Nuestro equipo de ventas le contactará pronto",
			"y, cuando el plan esté activo, podrá usar todas las opciones del sistema.",
		)
	default:
		subject = "We received your " + plan.NameEn + " plan request — " + r.RequestCode
		lines = append(lines,
			"We received your "+plan.NameEn+" plan request for the AlephK invoicing system for "+dash(user.CompanyName)+".",
			"Price: "+PlanPriceText(plan, "en"),
			"Documents: "+PlanLimitText(plan, "en"),
			"",
			"Your plan is PENDING ACTIVATION. Our sales team will contact you soon,",
			"and when the plan is active you can use every option of the system.",
		)
	}

	if es {
		lines = append(lines, "", "Número de solicitud: "+r.RequestCode,
			"Si tiene preguntas, responda a este correo.", "", "AlephK — Kuantum K")
	} else {
		lines = append(lines, "", "Request number: "+r.RequestCode,
			"If you have questions, reply to this email.", "", "AlephK — Kuantum K")
	}
	replyTo := ""
	if len(c.SalesTo) > 0 {
		replyTo = c.SalesTo[0]
	}
	return Email{To: []string{r.ContactEmail}, ReplyTo: replyTo, Subject: subject, Body: strings.Join(lines, "\n")}
}

// Message returns the raw RFC 5322 message (pure, tested). With attachments
// it is multipart/mixed: the text, then each file in base64 (invsys #24).
func (c EmailConfig) Message(e Email, now time.Time) []byte {
	fromName := c.FromName
	if strings.TrimSpace(e.FromName) != "" {
		fromName = e.FromName
	}
	from := (&mail.Address{Name: oneLine(fromName), Address: c.From}).String()
	headers := []string{
		"From: " + from,
		"To: " + strings.Join(e.To, ", "),
	}
	if e.ReplyTo != "" {
		headers = append(headers, "Reply-To: "+oneLine(e.ReplyTo))
	}
	headers = append(headers,
		"Subject: "+mime.QEncoding.Encode("UTF-8", oneLine(e.Subject)),
		"Date: "+now.Format(time.RFC1123Z),
		"MIME-Version: 1.0",
	)
	body := strings.ReplaceAll(strings.ReplaceAll(e.Body, "\r\n", "\n"), "\n", "\r\n")
	if len(e.Attachments) == 0 {
		headers = append(headers,
			"Content-Type: text/plain; charset=\"UTF-8\"",
			"Content-Transfer-Encoding: 8bit",
		)
		return []byte(strings.Join(headers, "\r\n") + "\r\n\r\n" + body + "\r\n")
	}

	boundary := fmt.Sprintf("alephk-%x", sha256.Sum256([]byte(e.Subject+now.String())))[:40]
	headers = append(headers, `Content-Type: multipart/mixed; boundary="`+boundary+`"`)
	var b strings.Builder
	b.WriteString(strings.Join(headers, "\r\n") + "\r\n\r\n")
	b.WriteString("--" + boundary + "\r\n")
	b.WriteString("Content-Type: text/plain; charset=\"UTF-8\"\r\nContent-Transfer-Encoding: 8bit\r\n\r\n")
	b.WriteString(body + "\r\n")
	for _, a := range e.Attachments {
		name := strings.Map(func(r rune) rune {
			if r < 32 || r == '"' || r == '\\' || r == '/' {
				return '_'
			}
			return r
		}, a.FileName)
		contentType := a.ContentType
		if contentType == "" {
			contentType = "application/octet-stream"
		}
		b.WriteString("--" + boundary + "\r\n")
		b.WriteString("Content-Type: " + contentType + `; name="` + mime.QEncoding.Encode("UTF-8", name) + `"` + "\r\n")
		b.WriteString("Content-Transfer-Encoding: base64\r\n")
		b.WriteString(`Content-Disposition: attachment; filename="` + mime.QEncoding.Encode("UTF-8", name) + `"` + "\r\n\r\n")
		encoded := base64.StdEncoding.EncodeToString(a.Content)
		for len(encoded) > 76 {
			b.WriteString(encoded[:76] + "\r\n")
			encoded = encoded[76:]
		}
		b.WriteString(encoded + "\r\n")
	}
	b.WriteString("--" + boundary + "--\r\n")
	return []byte(b.String())
}

// Send delivers one message: port 465 = TLS from the start, any other port =
// STARTTLS (like usersAppAK). invsys #24: both with time limits (connect 20 s,
// the whole message 2 minutes), so a mail server that does not answer never
// stops the sending job.
func (c EmailConfig) Send(e Email) error {
	if len(e.To) == 0 {
		return fmt.Errorf("no recipient")
	}
	message := c.Message(e, time.Now())
	auth := smtp.PlainAuth("", c.User, c.Password, c.Host)
	address := net.JoinHostPort(c.Host, c.Port)
	dialer := &net.Dialer{Timeout: 20 * time.Second}

	var conn net.Conn
	var err error
	if c.Port == "465" {
		conn, err = tls.DialWithDialer(dialer, "tcp", address, &tls.Config{ServerName: c.Host})
		if err != nil {
			return fmt.Errorf("tls connection: %w", err)
		}
	} else {
		conn, err = dialer.Dial("tcp", address)
		if err != nil {
			return fmt.Errorf("connection: %w", err)
		}
	}
	_ = conn.SetDeadline(time.Now().Add(2 * time.Minute))
	client, err := smtp.NewClient(conn, c.Host)
	if err != nil {
		_ = conn.Close()
		return fmt.Errorf("smtp client: %w", err)
	}
	defer client.Close()
	if c.Port != "465" {
		if ok, _ := client.Extension("STARTTLS"); ok {
			if err := client.StartTLS(&tls.Config{ServerName: c.Host}); err != nil {
				return fmt.Errorf("starttls: %w", err)
			}
		}
	}
	if ok, _ := client.Extension("AUTH"); ok {
		if err := client.Auth(auth); err != nil {
			return fmt.Errorf("smtp auth: %w", err)
		}
	}
	if err := client.Mail(c.From); err != nil {
		return err
	}
	for _, to := range e.To {
		if err := client.Rcpt(to); err != nil {
			return err
		}
	}
	writer, err := client.Data()
	if err != nil {
		return err
	}
	if _, err := writer.Write(message); err != nil {
		return err
	}
	if err := writer.Close(); err != nil {
		return err
	}
	return client.Quit()
}
