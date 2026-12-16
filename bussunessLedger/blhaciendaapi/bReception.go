package blhaciendaapi

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// Sending a signed document to Hacienda (invsys #24, 2026-12-03).
//
//	POST {receptionUrl}recepcion   Authorization: Bearer {token}
//	{"clave": "...", "fecha": "2026-12-03T10:30:00-06:00",
//	 "emisor":   {"tipoIdentificacion": "02", "numeroIdentificacion": "3101123456"},
//	 "receptor": {"tipoIdentificacion": "01", "numeroIdentificacion": "109990999"},   (when the XML has one)
//	 "comprobanteXml": "<base64 of the signed XML>"}
//	-> 202 received (the answer comes later: GetStatus)
//	-> 400 with X-Error-Cause: refused (for example "ya fue recibido" or a wrong field)
//
// The emisor and receptor are read from the signed XML itself (Emisor /
// Receptor -> Identificacion), so they always match the document (in a
// purchase invoice the emisor is the supplier).

// Submission is what is sent for one document.
type Submission struct {
	Key       string
	Date      string // FechaEmision of the XML
	Issuer    Identification
	Receiver  *Identification
	SignedXML []byte
	// ReceiverConsecutive: only for the answer of a receiver (MensajeReceptor,
	// invsys #39): its 20-digit consecutive ("consecutivoReceptor"). Key is
	// then the key of the supplier document, Issuer the supplier and
	// Receiver the company that answers.
	ReceiverConsecutive string
}

// Identification of the emisor or receptor.
type Identification struct {
	Type   string `json:"tipoIdentificacion"`
	Number string `json:"numeroIdentificacion"`
}

// SendResult is the answer of Hacienda to a sending.
type SendResult struct {
	Received        bool   // 202
	AlreadyReceived bool   // Hacienda already had that key (sent before)
	Refused         bool   // 400: Hacienda refused it (Cause says why)
	Cause           string // X-Error-Cause
	HTTPStatus      int
}

type xmlIdentification struct {
	Type   string `xml:"Tipo"`
	Number string `xml:"Numero"`
}

type xmlDocumentHead struct {
	Key      string             `xml:"Clave"`
	Date     string             `xml:"FechaEmision"`
	Issuer   *xmlIdentification `xml:"Emisor>Identificacion"`
	Receiver *xmlIdentification `xml:"Receptor>Identificacion"`
}

// SubmissionFromXML builds the submission of a signed XML (pure, tested).
func SubmissionFromXML(signed []byte) (Submission, error) {
	var head xmlDocumentHead
	decoder := xml.NewDecoder(bytes.NewReader(signed))
	decoder.Strict = true
	if err := decoder.Decode(&head); err != nil {
		return Submission{}, fmt.Errorf("invalid: the signed XML can not be read: %w", err)
	}
	s := Submission{Key: strings.TrimSpace(head.Key), Date: strings.TrimSpace(head.Date), SignedXML: signed}
	if !keyDigits.MatchString(s.Key) {
		return Submission{}, errors.New("invalid: the signed XML has no valid Clave")
	}
	if s.Date == "" {
		return Submission{}, errors.New("invalid: the signed XML has no FechaEmision")
	}
	if head.Issuer == nil || strings.TrimSpace(head.Issuer.Type) == "" || strings.TrimSpace(head.Issuer.Number) == "" {
		return Submission{}, errors.New("invalid: the signed XML has no Emisor identification")
	}
	s.Issuer = Identification{Type: strings.TrimSpace(head.Issuer.Type), Number: strings.TrimSpace(head.Issuer.Number)}
	if head.Receiver != nil && strings.TrimSpace(head.Receiver.Type) != "" && strings.TrimSpace(head.Receiver.Number) != "" {
		s.Receiver = &Identification{Type: strings.TrimSpace(head.Receiver.Type), Number: strings.TrimSpace(head.Receiver.Number)}
	}
	return s, nil
}

// submissionBody is the JSON of the POST (pure, tested).
func submissionBody(s Submission) ([]byte, error) {
	body := map[string]any{
		"clave":          s.Key,
		"fecha":          s.Date,
		"emisor":         s.Issuer,
		"comprobanteXml": base64.StdEncoding.EncodeToString(s.SignedXML),
	}
	if s.Receiver != nil {
		body["receptor"] = s.Receiver
	}
	if s.ReceiverConsecutive != "" {
		body["consecutivoReceptor"] = s.ReceiverConsecutive
	}
	return json.Marshal(body)
}

// alreadyReceived: the X-Error-Cause says Hacienda already has the key.
func alreadyReceived(cause string) bool {
	c := strings.ToLower(cause)
	return strings.Contains(c, "ya fue recibido") || strings.Contains(c, "ya existe") ||
		strings.Contains(c, "already") || strings.Contains(c, "duplicad")
}

// Send posts a signed document with the credentials of the company. A
// refused token is asked again once.
func Send(c Credentials, s Submission) (*SendResult, error) {
	endpoints, err := For(c.Environment)
	if err != nil {
		return nil, err
	}
	body, err := submissionBody(s)
	if err != nil {
		return nil, fmt.Errorf("failed to build the sending: %w", err)
	}
	for attempt := 0; attempt < 2; attempt++ {
		token, err := Token(c)
		if err != nil {
			return nil, err
		}
		req, err := http.NewRequest(http.MethodPost, endpoints.ReceptionURL+"recepcion", bytes.NewReader(body))
		if err != nil {
			return nil, fmt.Errorf("failed to build the sending: %w", err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json")
		resp, err := apiHTTP.Do(req)
		if err != nil {
			return nil, fmt.Errorf("%w (sending: %v)", ErrUnavailable, safeNetError(err))
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxAnswerBytes))
		resp.Body.Close()
		cause := cleanCause(resp.Header.Get("X-Error-Cause"))

		switch {
		case resp.StatusCode == http.StatusAccepted || resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusCreated:
			return &SendResult{Received: true, HTTPStatus: resp.StatusCode}, nil
		case resp.StatusCode == http.StatusConflict:
			return &SendResult{AlreadyReceived: true, Cause: cause, HTTPStatus: resp.StatusCode}, nil
		case resp.StatusCode == http.StatusBadRequest && alreadyReceived(cause):
			return &SendResult{AlreadyReceived: true, Cause: cause, HTTPStatus: resp.StatusCode}, nil
		case resp.StatusCode == http.StatusBadRequest:
			if cause == "" {
				cause = "Hacienda refused the document (HTTP 400) without a reason"
			}
			return &SendResult{Refused: true, Cause: cause, HTTPStatus: resp.StatusCode}, nil
		case resp.StatusCode == http.StatusUnauthorized && attempt == 0:
			forgetToken(c)
			continue
		case resp.StatusCode == http.StatusUnauthorized:
			return nil, ErrBadCredentials
		case resp.StatusCode == http.StatusForbidden:
			return nil, ErrNotAllowed
		default:
			return nil, fmt.Errorf("%w (sending answered HTTP %d)", ErrUnavailable, resp.StatusCode)
		}
	}
	return nil, ErrBadCredentials
}
