package blhaciendaapi

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

const receptionXML = `<?xml version="1.0" encoding="UTF-8"?>
<FacturaElectronicaCompra xmlns="https://cdn.comprobanteselectronicos.go.cr/xml-schemas/v4.4/facturaElectronicaCompra">
  <Clave>50603122600310199999900100001080000000001100000001</Clave>
  <FechaEmision>2026-12-03T10:30:00-06:00</FechaEmision>
  <Emisor><Nombre>Proveedor</Nombre><Identificacion><Tipo>01</Tipo><Numero>108880888</Numero></Identificacion></Emisor>
  <Receptor><Nombre>Empresa</Nombre><Identificacion><Tipo>02</Tipo><Numero>3101999999</Numero></Identificacion></Receptor>
</FacturaElectronicaCompra>`

func TestSubmissionFromXML(t *testing.T) {
	s, err := SubmissionFromXML([]byte(receptionXML))
	if err != nil {
		t.Fatal(err)
	}
	if s.Key != "50603122600310199999900100001080000000001100000001" || s.Date != "2026-12-03T10:30:00-06:00" ||
		s.Issuer != (Identification{"01", "108880888"}) || s.Receiver == nil || *s.Receiver != (Identification{"02", "3101999999"}) {
		t.Fatalf("submission = %+v", s)
	}
	body, err := submissionBody(s)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	_ = json.Unmarshal(body, &got)
	if got["emisor"].(map[string]any)["tipoIdentificacion"] != "01" || got["receptor"].(map[string]any)["numeroIdentificacion"] != "3101999999" {
		t.Fatalf("body = %s", body)
	}
	if xml, _ := base64.StdEncoding.DecodeString(got["comprobanteXml"].(string)); string(xml) != receptionXML {
		t.Fatal("comprobanteXml must be the signed XML in base64")
	}

	// A ticket without receptor: no "receptor" in the body.
	ticket := strings.Replace(receptionXML, `<Receptor><Nombre>Empresa</Nombre><Identificacion><Tipo>02</Tipo><Numero>3101999999</Numero></Identificacion></Receptor>`, "", 1)
	s, err = SubmissionFromXML([]byte(ticket))
	if err != nil || s.Receiver != nil {
		t.Fatalf("ticket: %+v %v", s, err)
	}
	if body, _ := submissionBody(s); strings.Contains(string(body), "receptor") {
		t.Fatalf("ticket body = %s", body)
	}
	if _, err := SubmissionFromXML([]byte(`<FacturaElectronica><Clave>123</Clave></FacturaElectronica>`)); err == nil {
		t.Fatal("a wrong key must be refused")
	}
}

func TestSend(t *testing.T) {
	var posts, expired int32
	f := &fakeHacienda{}
	mux := http.NewServeMux()
	mux.Handle("/token", f.handler(t))
	mux.HandleFunc("/recepcion/v1/recepcion", func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&posts, 1)
		if r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer tok-xxx" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if n == 1 && atomic.CompareAndSwapInt32(&expired, 0, 1) {
			w.WriteHeader(http.StatusUnauthorized) // token expired: one new login
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch body["clave"].(string)[49:] {
		case "1":
			w.WriteHeader(http.StatusAccepted)
		case "2":
			w.Header().Set("X-Error-Cause", "El comprobante ya fue recibido anteriormente")
			w.WriteHeader(http.StatusBadRequest)
		case "3":
			w.Header().Set("X-Error-Cause", "El campo  fecha  no es valido")
			w.WriteHeader(http.StatusBadRequest)
		default:
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	})
	srv := httptest.NewTLSServer(mux)
	t.Cleanup(srv.Close)
	loadOnce.Do(func() {})
	loaded = Config{Sandbox: Endpoints{TokenURL: srv.URL + "/token", ClientID: "api-stag", ReceptionURL: srv.URL + "/recepcion/v1/"}}
	loadErr = nil
	apiHTTP = srv.Client()
	tokenCache = map[string]cachedToken{}

	creds := Credentials{Environment: "SANDBOX", Username: "cpj-3-101-999999@stag.comprobanteselectronicos.go.cr", Password: "secret"}
	s, _ := SubmissionFromXML([]byte(receptionXML))
	with := func(last string) Submission {
		c := s
		c.Key = c.Key[:49] + last
		return c
	}
	if r, err := Send(creds, with("1")); err != nil || !r.Received {
		t.Fatalf("202: %+v %v", r, err)
	}
	if r, err := Send(creds, with("2")); err != nil || !r.AlreadyReceived {
		t.Fatalf("already received: %+v %v", r, err)
	}
	if r, err := Send(creds, with("3")); err != nil || !r.Refused || r.Cause != "El campo fecha no es valido" {
		t.Fatalf("refused: %+v %v", r, err)
	}
	if _, err := Send(creds, with("9")); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("503 = %v, want ErrUnavailable", err)
	}
	bad := creds
	bad.Password = "wrong"
	if _, err := Send(bad, with("1")); !errors.Is(err, ErrBadCredentials) {
		t.Fatalf("bad password = %v, want ErrBadCredentials", err)
	}
}

// invsys #39: the answer of a receiver carries its consecutive.
func TestSubmissionBodyReceiverAnswer(t *testing.T) {
	s := Submission{Key: strings.Repeat("5", 50), Date: "2026-12-07T10:00:00-06:00",
		Issuer: Identification{Type: "02", Number: "3101123456"}, Receiver: &Identification{Type: "01", Number: "109990999"},
		SignedXML: []byte("<MensajeReceptor/>"), ReceiverConsecutive: "00100001050000000001"}
	body, err := submissionBody(s)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	_ = json.Unmarshal(body, &got)
	if got["consecutivoReceptor"] != "00100001050000000001" || got["clave"] != s.Key {
		t.Errorf("body: %s", body)
	}
	s.ReceiverConsecutive = ""
	body, _ = submissionBody(s)
	if strings.Contains(string(body), "consecutivoReceptor") {
		t.Errorf("a document has no consecutivoReceptor: %s", body)
	}
}
