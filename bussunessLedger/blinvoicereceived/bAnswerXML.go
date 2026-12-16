package blinvoicereceived

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// The MensajeReceptor v4.4 of an answer (invsys #39, 2026-12-07). The order
// of the elements is the order of MensajeReceptor_V4.4.xsd; the signature
// (ds:Signature) is added by blhaciendasign.
//
//	Clave                        key of the supplier document
//	NumeroCedulaEmisor           identification of the supplier
//	FechaEmisionDoc              date of the answer
//	Mensaje                      1 accepted, 2 partially accepted, 3 rejected
//	DetalleMensaje               reason (up to 160)
//	MontoTotalImpuesto           total tax of the document (when it has tax)
//	CodigoActividad              activity of the company (up to 6)
//	CondicionImpuesto            01..05 (not for a rejection)
//	MontoTotalImpuestoAcreditar  VAT credit (not for a rejection)
//	MontoTotalDeGastoAplicable   expense (not for a rejection)
//	TotalFactura                 total of the document
//	NumeroCedulaReceptor         identification of the company (9 to 12 digits)
//	NumeroConsecutivoReceptor    consecutive of the answer (20 digits)

const answerNamespace = "https://cdn.comprobanteselectronicos.go.cr/xml-schemas/v4.4/mensajeReceptor"

// messageCodes: answer type of the company -> Mensaje of the XML.
var messageCodes = map[string]string{"05": "1", "06": "2", "07": "3"}

var (
	answerKeyPattern         = regexp.MustCompile(`^[0-9]{50}$`)
	answerReceiverPattern    = regexp.MustCompile(`^[0-9]{9,12}$`)
	answerConsecutivePattern = regexp.MustCompile(`^[0-9]{20}$`)
)

// answerMessage is everything the MensajeReceptor needs.
type answerMessage struct {
	Key          string
	IssuerID     string // supplier
	IssuedAt     time.Time
	MessageType  string // 05 | 06 | 07
	Detail       string
	TaxUnits     *int64 // total tax of the document (nil = the document has no tax)
	Activity     string
	Condition    string // 01..05 (not for 07)
	CreditUnits  int64
	ExpenseUnits int64
	TotalUnits   int64 // total of the document
	ReceiverID   string
	Consecutive  string
}

// answerConsecutive builds the 20 digits of the answer: branch (3), terminal
// (5), type 05 / 06 / 07 and the number (10).
func answerConsecutive(branch, terminal, messageType string, number int64) (string, error) {
	branch, terminal = strings.TrimSpace(branch), strings.TrimSpace(terminal)
	if !regexp.MustCompile(`^[0-9]{1,3}$`).MatchString(branch) || !regexp.MustCompile(`^[0-9]{1,5}$`).MatchString(terminal) {
		return "", invalid("the branch and terminal of the answer must be numbers")
	}
	if _, ok := messageCodes[messageType]; !ok {
		return "", invalid("messageType must be 05, 06 or 07")
	}
	if number <= 0 || number > 9999999999 {
		return "", invalid("the number of the answer is out of range")
	}
	return fmt.Sprintf("%03s%05s%s%010d", branch, terminal, messageType, number), nil
}

// buildAnswerXML writes the MensajeReceptor without signature (pure, tested
// against the XSD).
func buildAnswerXML(m answerMessage) ([]byte, error) {
	code, ok := messageCodes[m.MessageType]
	if !ok {
		return nil, invalid("messageType must be 05, 06 or 07")
	}
	if !answerKeyPattern.MatchString(m.Key) {
		return nil, invalid("the document has no valid key (50 digits)")
	}
	issuer := strings.TrimSpace(m.IssuerID)
	if issuer == "" || len(issuer) > 20 {
		return nil, invalid("the document has no valid identification of the supplier")
	}
	if !answerReceiverPattern.MatchString(m.ReceiverID) {
		return nil, invalid("the identification of the company must have 9 to 12 digits (Company configuration)")
	}
	if !answerConsecutivePattern.MatchString(m.Consecutive) {
		return nil, invalid("the consecutive of the answer must have 20 digits")
	}
	if m.TotalUnits < 0 {
		return nil, invalid("the total of the document can not be negative")
	}
	detail := strings.TrimSpace(m.Detail)
	if r := []rune(detail); len(r) > 160 {
		detail = string(r[:160])
	}

	var b bytes.Buffer
	b.WriteString(`<?xml version="1.0" encoding="utf-8"?>` + "\n")
	// Only the namespace of the message: blhaciendasign adds ds:Signature.
	b.WriteString(`<MensajeReceptor xmlns="` + answerNamespace + `">`)
	leaf := func(name, value string) {
		b.WriteString("<" + name + ">")
		_ = xml.EscapeText(&b, []byte(value))
		b.WriteString("</" + name + ">")
	}
	leaf("Clave", m.Key)
	leaf("NumeroCedulaEmisor", issuer)
	leaf("FechaEmisionDoc", m.IssuedAt.In(costaRica).Format("2006-01-02T15:04:05-07:00"))
	leaf("Mensaje", code)
	if detail != "" {
		leaf("DetalleMensaje", detail)
	}
	if m.TaxUnits != nil {
		leaf("MontoTotalImpuesto", unitsText(*m.TaxUnits))
	}
	if activity := strings.TrimSpace(m.Activity); activity != "" && len(activity) <= 6 {
		leaf("CodigoActividad", activity)
	}
	if m.MessageType != "07" {
		if !taxCreditConditions[m.Condition] {
			return nil, invalid("taxCreditCondition must be 01 to 05")
		}
		if m.CreditUnits < 0 || m.ExpenseUnits < 0 {
			return nil, invalid("the credit and the expense can not be negative")
		}
		if m.TaxUnits != nil && m.CreditUnits > *m.TaxUnits {
			return nil, invalid("the VAT credit can not be more than the tax of the document")
		}
		leaf("CondicionImpuesto", m.Condition)
		leaf("MontoTotalImpuestoAcreditar", unitsText(m.CreditUnits))
		leaf("MontoTotalDeGastoAplicable", unitsText(m.ExpenseUnits))
	}
	leaf("TotalFactura", unitsText(m.TotalUnits))
	leaf("NumeroCedulaReceptor", m.ReceiverID)
	leaf("NumeroConsecutivoReceptor", m.Consecutive)
	b.WriteString("</MensajeReceptor>")
	return b.Bytes(), nil
}

func answerFileName(key string) string {
	return key + "_mensaje_receptor.xml"
}

func answerHaciendaFileName(key string) string {
	return key + "_respuesta_mensaje_receptor.xml"
}
