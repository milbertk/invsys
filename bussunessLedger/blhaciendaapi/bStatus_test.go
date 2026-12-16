package blhaciendaapi

import (
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// fakeHacienda answers the token and the status like Hacienda (invsys #18).
type fakeHacienda struct {
	logins   int32
	statuses int32
	expireAt int32 // status call number that answers 401 once
}

func (f *fakeHacienda) handler(t *testing.T) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&f.logins, 1)
		if err := r.ParseForm(); err != nil || r.Form.Get("grant_type") != "password" || r.Form.Get("client_id") != "api-stag" {
			http.Error(w, `{"error":"invalid_request"}`, http.StatusBadRequest)
			return
		}
		if r.Form.Get("username") != "cpj-3-101-999999@stag.comprobanteselectronicos.go.cr" || r.Form.Get("password") != "secret" {
			http.Error(w, `{"error":"invalid_grant"}`, http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"tok-` + strings.Repeat("x", 3) + `","expires_in":300}`))
	})
	mux.HandleFunc("/recepcion/v1/recepcion/", func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&f.statuses, 1)
		if r.Header.Get("Authorization") != "Bearer tok-xxx" || n == f.expireAt {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		key := strings.TrimPrefix(r.URL.Path, "/recepcion/v1/recepcion/")
		switch key[49:] {
		case "1":
			xml := `<MensajeHacienda><Clave>` + key + `</Clave><Mensaje>1</Mensaje></MensajeHacienda>`
			_, _ = w.Write([]byte(`{"clave":"` + key + `","fecha":"2025-12-01T10:20:00-06:00","ind-estado":"Aceptado","respuesta-xml":"` +
				base64.StdEncoding.EncodeToString([]byte(xml)) + `"}`))
		case "2":
			_, _ = w.Write([]byte(`{"clave":"` + key + `","fecha":"2025-12-01T10:20:00-06:00","ind-estado":"procesando"}`))
		case "3":
			w.Header().Set("X-Error-Cause", "El comprobante   no ha sido recibido")
			w.WriteHeader(http.StatusNotFound)
		case "4":
			w.WriteHeader(http.StatusForbidden)
		default:
			w.WriteHeader(http.StatusBadGateway)
		}
	})
	return mux
}

func useFake(t *testing.T, f *fakeHacienda) {
	t.Helper()
	srv := httptest.NewTLSServer(f.handler(t))
	t.Cleanup(srv.Close)
	loadOnce.Do(func() {})
	loaded = Config{
		Sandbox:    Endpoints{TokenURL: srv.URL + "/token", ClientID: "api-stag", ReceptionURL: srv.URL + "/recepcion/v1/"},
		Production: Endpoints{TokenURL: srv.URL + "/token", ClientID: "api-prod", ReceptionURL: srv.URL + "/recepcion/v1/"},
	}
	loadErr = nil
	previous := apiHTTP
	apiHTTP = srv.Client()
	t.Cleanup(func() { apiHTTP = previous })
	tokenMu.Lock()
	tokenCache = map[string]cachedToken{}
	tokenMu.Unlock()
	refusedMu.Lock()
	refusedUntil = map[string]time.Time{} // invsys #37
	refusedMu.Unlock()
}

var goodCreds = Credentials{Environment: "SANDBOX", Username: "cpj-3-101-999999@stag.comprobanteselectronicos.go.cr", Password: "secret"}

func testKey(last string) string {
	return "50601122500310199999900100001010000000101" + "0000000" + "0" + last
}

func TestGetStatusAccepted(t *testing.T) {
	f := &fakeHacienda{}
	useFake(t, f)
	k := testKey("1")
	if len(k) != 50 {
		t.Fatalf("test key has %d digits", len(k))
	}
	a, err := GetStatus(goodCreds, k)
	if err != nil || !a.Found || a.State != "aceptado" || !strings.Contains(string(a.AnswerXML), "<Mensaje>1</Mensaje>") || a.Date == "" {
		t.Fatalf("accepted answer: %+v err=%v", a, err)
	}
	// A second question uses the same token (one login only).
	if _, err := GetStatus(goodCreds, testKey("2")); err != nil || atomic.LoadInt32(&f.logins) != 1 {
		t.Fatalf("token not reused: logins=%d err=%v", f.logins, err)
	}
}

func TestGetStatusOtherAnswers(t *testing.T) {
	f := &fakeHacienda{}
	useFake(t, f)
	if a, err := GetStatus(goodCreds, testKey("2")); err != nil || a.State != "procesando" || a.AnswerXML != nil {
		t.Fatalf("processing: %+v %v", a, err)
	}
	if a, err := GetStatus(goodCreds, testKey("3")); err != nil || a.Found || a.Cause != "El comprobante no ha sido recibido" {
		t.Fatalf("not found: %+v %v", a, err)
	}
	if _, err := GetStatus(goodCreds, testKey("4")); !errors.Is(err, ErrNotAllowed) {
		t.Fatalf("403 must be ErrNotAllowed: %v", err)
	}
	if _, err := GetStatus(goodCreds, testKey("9")); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("502 must be ErrUnavailable: %v", err)
	}
	if _, err := GetStatus(goodCreds, "123"); err == nil || !strings.HasPrefix(err.Error(), "invalid") {
		t.Fatalf("short key must be invalid: %v", err)
	}
}

func TestGetStatusExpiredTokenAndBadPassword(t *testing.T) {
	f := &fakeHacienda{expireAt: 1}
	useFake(t, f)
	if a, err := GetStatus(goodCreds, testKey("1")); err != nil || a.State != "aceptado" || atomic.LoadInt32(&f.logins) != 2 {
		t.Fatalf("a refused token must be asked again once: logins=%d %+v %v", f.logins, a, err)
	}
	bad := goodCreds
	bad.Password = "wrong"
	if _, err := GetStatus(bad, testKey("1")); !errors.Is(err, ErrBadCredentials) {
		t.Fatalf("wrong password must be ErrBadCredentials: %v", err)
	}
	if _, err := Token(Credentials{Environment: "SANDBOX"}); !errors.Is(err, ErrBadCredentials) {
		t.Fatalf("empty credentials: %v", err)
	}
}

func TestGetStatusNetworkDown(t *testing.T) {
	f := &fakeHacienda{}
	useFake(t, f)
	loaded.Sandbox.TokenURL = "https://127.0.0.1:1/token"
	if _, err := GetStatus(goodCreds, testKey("1")); !errors.Is(err, ErrUnavailable) || strings.Contains(err.Error(), "secret") {
		t.Fatalf("network error must be ErrUnavailable without secrets: %v", err)
	}
}

func TestParseStatusAnswer(t *testing.T) {
	a, err := parseStatusAnswer("k", []byte(`{"clave":"k","estado":"RECHAZADO"}`))
	if err != nil || a.State != "rechazado" || a.AnswerXML != nil {
		t.Fatalf("estado fallback: %+v %v", a, err)
	}
	if _, err := parseStatusAnswer("k", []byte(`<html>`)); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("not JSON: %v", err)
	}
}

// invsys #39: the status of a receiver answer is asked with clave-consecutivo.
func TestStatusKeyOfReceiverAnswer(t *testing.T) {
	ok := []string{strings.Repeat("1", 50), strings.Repeat("1", 50) + "-" + strings.Repeat("2", 20)}
	bad := []string{strings.Repeat("1", 49), strings.Repeat("1", 50) + "-123", strings.Repeat("1", 50) + "-" + strings.Repeat("2", 20) + "/x", "../" + strings.Repeat("1", 50)}
	for _, k := range ok {
		if !statusKey.MatchString(k) {
			t.Errorf("%s refused", k)
		}
	}
	for _, k := range bad {
		if statusKey.MatchString(k) {
			t.Errorf("%s accepted", k)
		}
		if _, err := GetStatus(Credentials{Environment: "SANDBOX"}, k); err == nil || !strings.Contains(err.Error(), "invalid") {
			t.Errorf("%s: %v", k, err)
		}
	}
}
