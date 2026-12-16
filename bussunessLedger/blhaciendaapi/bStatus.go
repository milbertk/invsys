package blhaciendaapi

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
)

// Status of a document at Hacienda (invsys #18, 2026-12-02).
//
//	GET {receptionUrl}recepcion/{clave}   Authorization: Bearer {token}
//	-> 200 {"clave": "...", "fecha": "...", "ind-estado": "aceptado", "respuesta-xml": "<base64 MensajeHacienda>"}
//	-> 404 (or 400 with the X-Error-Cause header) when Hacienda never received that key
//
// ind-estado: recibido | procesando | aceptado | rechazado | error. The
// answer XML (MensajeHacienda) comes only when Hacienda finished.

// StatusAnswer is what Hacienda answered for one key.
type StatusAnswer struct {
	Key       string
	Found     bool   // false = Hacienda has no document with that key
	State     string // ind-estado in lower case (recibido, procesando, aceptado, rechazado, error)
	Date      string // fecha
	AnswerXML []byte // MensajeHacienda (nil while Hacienda is processing)
	Cause     string // X-Error-Cause of Hacienda (not found / refused)
}

var keyDigits = regexp.MustCompile(`^[0-9]{50}$`)

// statusKey: a key, or a key and the consecutive of a receiver answer
// ("{clave}-{consecutivoReceptor}", invsys #39).
var statusKey = regexp.MustCompile(`^[0-9]{50}(-[0-9]{20})?$`)

// GetStatus asks Hacienda for the status of a key with the credentials of
// the company. A refused token is asked again once. For the answer of a
// receiver (MensajeReceptor) the key is "{clave}-{consecutivoReceptor}".
func GetStatus(c Credentials, key string) (*StatusAnswer, error) {
	if !statusKey.MatchString(key) {
		return nil, fmt.Errorf("invalid: the key must have 50 digits (and the 20 digits of a receiver answer)")
	}
	endpoints, err := For(c.Environment)
	if err != nil {
		return nil, err
	}
	for attempt := 0; attempt < 2; attempt++ {
		token, err := Token(c)
		if err != nil {
			return nil, err
		}
		req, err := http.NewRequest(http.MethodGet, endpoints.ReceptionURL+"recepcion/"+key, nil)
		if err != nil {
			return nil, fmt.Errorf("failed to build the Hacienda query: %w", err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Accept", "application/json")
		resp, err := apiHTTP.Do(req)
		if err != nil {
			return nil, fmt.Errorf("%w (status: %v)", ErrUnavailable, safeNetError(err))
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, maxAnswerBytes))
		resp.Body.Close()
		cause := cleanCause(resp.Header.Get("X-Error-Cause"))

		switch {
		case resp.StatusCode == http.StatusOK:
			return parseStatusAnswer(key, body)
		case resp.StatusCode == http.StatusUnauthorized && attempt == 0:
			forgetToken(c) // expired or revoked: one new login
			continue
		case resp.StatusCode == http.StatusUnauthorized:
			return nil, ErrBadCredentials
		case resp.StatusCode == http.StatusForbidden:
			return nil, ErrNotAllowed
		case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusBadRequest:
			return &StatusAnswer{Key: key, Found: false, Cause: cause}, nil
		default:
			return nil, fmt.Errorf("%w (status answered HTTP %d)", ErrUnavailable, resp.StatusCode)
		}
	}
	return nil, ErrBadCredentials
}

// parseStatusAnswer reads the JSON of Hacienda (pure, tested).
func parseStatusAnswer(key string, body []byte) (*StatusAnswer, error) {
	var raw map[string]any
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("%w (the status answer is not valid JSON)", ErrUnavailable)
	}
	text := func(name string) string {
		if v, ok := raw[name].(string); ok {
			return strings.TrimSpace(v)
		}
		return ""
	}
	answer := &StatusAnswer{
		Key:   key,
		Found: true,
		State: strings.ToLower(text("ind-estado")),
		Date:  text("fecha"),
	}
	if answer.State == "" {
		answer.State = strings.ToLower(text("estado"))
	}
	if encoded := text("respuesta-xml"); encoded != "" {
		data, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil {
			data, err = base64.RawStdEncoding.DecodeString(encoded)
		}
		if err == nil && len(data) > 0 {
			answer.AnswerXML = data
		}
	}
	return answer, nil
}

// cleanCause keeps the Hacienda explanation short and on one line.
func cleanCause(value string) string {
	value = strings.Join(strings.Fields(value), " ")
	if len([]rune(value)) > 300 {
		value = string([]rune(value)[:300])
	}
	return value
}
