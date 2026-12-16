package blinvoicereceived

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/emersion/go-message/charset"
)

// Reading the Hacienda XML files (v4.4, also older 4.3 files): the supplier
// document (factura, notas, tiquete...) and the answer of Hacienda
// (MensajeHacienda). encoding/xml never loads external entities.

// Kinds of XML.
const (
	xmlDocument = "DOCUMENT" // a supplier document
	xmlHacienda = "HACIENDA" // MensajeHacienda (answer of Hacienda to the supplier)
	xmlOther    = "OTHER"    // anything else (MensajeReceptor, unknown files): ignored
)

// documentRoots are the electronic documents (root element -> type code).
var documentRoots = map[string]string{
	"FacturaElectronica":            "01",
	"NotaDebitoElectronica":         "02",
	"NotaCreditoElectronica":        "03",
	"TiqueteElectronico":            "04",
	"FacturaElectronicaCompra":      "08",
	"FacturaElectronicaExportacion": "09",
	"ReciboElectronicoPago":         "10",
}

var keyPattern = regexp.MustCompile(`^[0-9]{50}$`)

type party struct {
	IDType string
	ID     string
	Name   string
	Email  string
}

// haciendaXML is what invsys keeps of one XML file.
type haciendaXML struct {
	Kind         string
	Root         string
	Key          string
	DocumentType string
	Consecutive  string
	IssueDate    *time.Time
	Issuer       party
	Receiver     *party
	Currency     string
	ExchangeRate *float64
	TotalTax     *float64
	Total        *float64
	// Answer of Hacienda (MensajeHacienda).
	HaciendaStatus string
	HaciendaDetail string
}

type xmlIdentification struct {
	Tipo   string `xml:"Tipo"`
	Numero string `xml:"Numero"`
}

type xmlParty struct {
	Nombre         string            `xml:"Nombre"`
	Identificacion xmlIdentification `xml:"Identificacion"`
	Correo         []string          `xml:"CorreoElectronico"`
}

type xmlElectronicDocument struct {
	Clave             string    `xml:"Clave"`
	NumeroConsecutivo string    `xml:"NumeroConsecutivo"`
	FechaEmision      string    `xml:"FechaEmision"`
	Emisor            xmlParty  `xml:"Emisor"`
	Receptor          *xmlParty `xml:"Receptor"`
	Resumen           struct {
		Moneda struct {
			Codigo     string `xml:"CodigoMoneda"`
			TipoCambio string `xml:"TipoCambio"`
		} `xml:"CodigoTipoMoneda"`
		TotalImpuesto    string `xml:"TotalImpuesto"`
		TotalComprobante string `xml:"TotalComprobante"`
	} `xml:"ResumenFactura"`
}

type xmlMensajeHacienda struct {
	Clave                      string `xml:"Clave"`
	NombreEmisor               string `xml:"NombreEmisor"`
	TipoIdentificacionEmisor   string `xml:"TipoIdentificacionEmisor"`
	NumeroCedulaEmisor         string `xml:"NumeroCedulaEmisor"`
	NombreReceptor             string `xml:"NombreReceptor"`
	TipoIdentificacionReceptor string `xml:"TipoIdentificacionReceptor"`
	NumeroCedulaReceptor       string `xml:"NumeroCedulaReceptor"`
	Mensaje                    string `xml:"Mensaje"`
	DetalleMensaje             string `xml:"DetalleMensaje"`
	MontoTotalImpuesto         string `xml:"MontoTotalImpuesto"`
	TotalFactura               string `xml:"TotalFactura"`
}

// parseHaciendaXML reads an XML file. Unknown XML files return Kind OTHER.
func parseHaciendaXML(data []byte) (*haciendaXML, error) {
	data = bytes.TrimPrefix(data, []byte("\xEF\xBB\xBF"))
	valid := utf8.Valid(data)
	decoder := xml.NewDecoder(bytes.NewReader(data))
	decoder.CharsetReader = func(label string, input io.Reader) (io.Reader, error) {
		// The mail reader may already have converted the text to UTF-8.
		if valid || strings.EqualFold(label, "utf-8") {
			return input, nil
		}
		return charset.Reader(label, input)
	}

	var start xml.StartElement
	for {
		token, err := decoder.Token()
		if err != nil {
			return nil, errors.New("the file is not a valid XML")
		}
		if element, ok := token.(xml.StartElement); ok {
			start = element
			break
		}
	}

	root := start.Name.Local
	result := &haciendaXML{Kind: xmlOther, Root: root}

	if code, ok := documentRoots[root]; ok {
		var doc xmlElectronicDocument
		if err := decoder.DecodeElement(&doc, &start); err != nil {
			return nil, errors.New("the electronic document XML could not be read")
		}
		result.Kind = xmlDocument
		result.Key = digits(doc.Clave)
		result.DocumentType = code
		result.Consecutive = digits(doc.NumeroConsecutivo)
		result.IssueDate = parseDate(doc.FechaEmision)
		result.Issuer = toParty(doc.Emisor)
		if doc.Receptor != nil && (strings.TrimSpace(doc.Receptor.Identificacion.Numero) != "" || strings.TrimSpace(doc.Receptor.Nombre) != "") {
			receiver := toParty(*doc.Receptor)
			result.Receiver = &receiver
		}
		result.Currency = strings.ToUpper(strings.TrimSpace(doc.Resumen.Moneda.Codigo))
		if result.Currency == "" {
			result.Currency = "CRC"
		}
		result.ExchangeRate = number(doc.Resumen.Moneda.TipoCambio)
		result.TotalTax = number(doc.Resumen.TotalImpuesto)
		result.Total = number(doc.Resumen.TotalComprobante)
		if !keyPattern.MatchString(result.Key) {
			return nil, errors.New("the electronic document has no valid key (Clave of 50 digits)")
		}
		return result, nil
	}

	if root == "MensajeHacienda" {
		var msg xmlMensajeHacienda
		if err := decoder.DecodeElement(&msg, &start); err != nil {
			return nil, errors.New("the Hacienda answer XML could not be read")
		}
		result.Kind = xmlHacienda
		result.Key = digits(msg.Clave)
		result.DocumentType = typeFromKey(result.Key)
		result.Issuer = party{IDType: strings.TrimSpace(msg.TipoIdentificacionEmisor), ID: digits(msg.NumeroCedulaEmisor), Name: clean(msg.NombreEmisor, 200)}
		if strings.TrimSpace(msg.NumeroCedulaReceptor) != "" {
			result.Receiver = &party{IDType: strings.TrimSpace(msg.TipoIdentificacionReceptor), ID: digits(msg.NumeroCedulaReceptor), Name: clean(msg.NombreReceptor, 200)}
		}
		result.TotalTax = number(msg.MontoTotalImpuesto)
		result.Total = number(msg.TotalFactura)
		result.HaciendaDetail = clean(msg.DetalleMensaje, 1000)
		switch strings.TrimSpace(msg.Mensaje) {
		case "1", "2":
			result.HaciendaStatus = "ACCEPTED"
		case "3":
			result.HaciendaStatus = "REJECTED"
		default:
			result.HaciendaStatus = "NONE"
		}
		if !keyPattern.MatchString(result.Key) {
			return nil, errors.New("the Hacienda answer has no valid key (Clave of 50 digits)")
		}
		return result, nil
	}

	return result, nil // MensajeReceptor or another XML: ignored
}

// typeFromKey returns the document type inside a key: country (3) + date (6)
// + identification (12) + consecutive (branch 3, terminal 5, TYPE 2, number
// 10) + situation (1) + security code (8).
func typeFromKey(key string) string {
	if len(key) != 50 {
		return ""
	}
	return key[29:31]
}

func toParty(p xmlParty) party {
	email := ""
	if len(p.Correo) > 0 {
		email = clean(p.Correo[0], 200)
	}
	return party{
		IDType: strings.TrimSpace(p.Identificacion.Tipo),
		ID:     digits(p.Identificacion.Numero),
		Name:   clean(p.Nombre, 200),
		Email:  email,
	}
}

func digits(value string) string {
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, value)
}

func number(value string) *float64 {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	n, err := strconv.ParseFloat(value, 64)
	if err != nil {
		return nil
	}
	return &n
}

var dateLayouts = []string{
	time.RFC3339Nano,
	"2006-01-02T15:04:05",
	"2006-01-02T15:04:05.999999999",
	"2006-01-02",
}

func parseDate(value string) *time.Time {
	value = strings.TrimSpace(value)
	costaRica := time.FixedZone("CST", -6*3600)
	for _, layout := range dateLayouts {
		if t, err := time.ParseInLocation(layout, value, costaRica); err == nil {
			return &t
		}
	}
	return nil
}

// sameIdentification compares two identification numbers (digits, leading
// zeros ignored).
func sameIdentification(a, b string) bool {
	a = strings.TrimLeft(digits(a), "0")
	b = strings.TrimLeft(digits(b), "0")
	return a != "" && a == b
}
