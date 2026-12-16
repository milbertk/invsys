package blinvoicekeystatus

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/milbertk/invsys/bussunessLedger/blhaciendaapi"
)

const sampleKey = "50601122500310123456700100001010000000101100000001"

func TestDecodeKey(t *testing.T) {
	info, err := DecodeKey(" 506-011225-003101234567 0010000101 0000000101 1 00000001 ")
	if err != nil {
		t.Fatalf("valid key: %v", err)
	}
	if info.Key != sampleKey || info.IssueDate != "2025-12-01" || info.IssuerID != "3101234567" ||
		info.Branch != "001" || info.Terminal != "00001" || info.DocumentType != "01" || !info.KnownType ||
		info.Number != "0000000101" || info.Situation != "1" || info.SecurityCode != "00000001" ||
		info.Consecutive != "00100001010000000101" {
		t.Fatalf("parts: %+v", info)
	}
	for raw, want := range map[string]string{
		"":                          "write or paste",
		"5060112250031":             "50 digits",
		"1" + sampleKey[1:]:         "starts with 506",
		"506321325" + sampleKey[9:]: "not a real date",
		sampleKey[:9] + "000000000000" + sampleKey[21:]: "no issuer",
	} {
		if _, err := DecodeKey(raw); err == nil || !strings.HasPrefix(err.Error(), "invalid") || !strings.Contains(err.Error(), want) {
			t.Fatalf("%q: want %q, got %v", raw, want, err)
		}
	}
	other, _ := DecodeKey(sampleKey[:29] + "99" + sampleKey[31:])
	if other.KnownType {
		t.Fatalf("type 99 is not known")
	}
}

// fakeFlow replaces Hacienda, the credentials and the database.
type fakeFlow struct {
	calls   int
	answer  *blhaciendaapi.StatusAnswer
	err     error
	applied []string
}

func useFlow(t *testing.T, f *fakeFlow) *time.Time {
	t.Helper()
	now := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	prevNow, prevStatus, prevCreds, prevApply := nowFn, statusFn, credentialsFn, applyFn
	nowFn = func() time.Time { return now }
	credentialsFn = func(companyID string) (blhaciendaapi.Credentials, error) {
		if companyID == "no-atv" {
			return blhaciendaapi.Credentials{}, ErrNoCredentials
		}
		return blhaciendaapi.Credentials{Environment: "PRODUCTION", Username: "u", Password: "p"}, nil
	}
	statusFn = func(c blhaciendaapi.Credentials, key string) (*blhaciendaapi.StatusAnswer, error) {
		f.calls++
		if f.err != nil {
			return nil, f.err
		}
		a := *f.answer
		a.Key = key
		return &a, nil
	}
	applyFn = func(companyID, key, status, detail string, xml []byte) (*int64, bool, error) {
		f.applied = append(f.applied, status+"|"+detail)
		if companyID == "with-doc" {
			id := int64(77)
			return &id, status != "", nil
		}
		return nil, false, nil
	}
	mu.Lock()
	cache, history = map[string]cacheEntry{}, map[string][]time.Time{}
	mu.Unlock()
	t.Cleanup(func() { nowFn, statusFn, credentialsFn, applyFn = prevNow, prevStatus, prevCreds, prevApply })
	return &now
}

const acceptedXML = `<?xml version="1.0" encoding="UTF-8"?><MensajeHacienda><Clave>` + sampleKey + `</Clave>` +
	`<NombreEmisor>Distribuidora Central S.A.</NombreEmisor><TipoIdentificacionEmisor>02</TipoIdentificacionEmisor><NumeroCedulaEmisor>3101234567</NumeroCedulaEmisor>` +
	`<NombreReceptor>Mi Empresa</NombreReceptor><TipoIdentificacionReceptor>02</TipoIdentificacionReceptor><NumeroCedulaReceptor>3101999999</NumeroCedulaReceptor>` +
	`<Mensaje>1</Mensaje><DetalleMensaje>Aceptado sin observaciones</DetalleMensaje><MontoTotalImpuesto>6500</MontoTotalImpuesto><TotalFactura>56500</TotalFactura></MensajeHacienda>`

func TestCheckAcceptedLinksAndCaches(t *testing.T) {
	f := &fakeFlow{answer: &blhaciendaapi.StatusAnswer{Found: true, State: "aceptado", Date: "2025-12-01T10:20:00-06:00", AnswerXML: []byte(acceptedXML)}}
	now := useFlow(t, f)
	r, err := BCheckKey("with-doc", sampleKey)
	if err != nil {
		t.Fatal(err)
	}
	if r.Status != StatusAccepted || r.Environment != "PRODUCTION" || r.Issuer == nil || r.Issuer.Name != "Distribuidora Central S.A." ||
		r.Receiver == nil || r.Receiver.ID != "3101999999" || r.Total == nil || *r.Total != 56500 || r.TotalTax == nil || *r.TotalTax != 6500 ||
		r.Detail != "Aceptado sin observaciones" || r.HaciendaXMLBase64 == "" || r.ReceivedID == nil || *r.ReceivedID != 77 ||
		!r.ReceivedUpdated || r.Cached || r.ChecksLeft != ChecksPerHour-1 {
		t.Fatalf("result: %+v", r)
	}
	if len(f.applied) != 1 || f.applied[0] != "ACCEPTED|Aceptado sin observaciones" {
		t.Fatalf("apply: %v", f.applied)
	}
	// Same key 50 minutes later: from memory, Hacienda not asked, nothing saved again.
	*now = now.Add(50 * time.Minute)
	r2, err := BCheckKey("with-doc", sampleKey)
	if err != nil || !r2.Cached || f.calls != 1 || r2.ReceivedUpdated || len(f.applied) != 1 || r2.ReceivedID == nil {
		t.Fatalf("cached: %+v calls=%d err=%v", r2, f.calls, err)
	}
	// After 1 hour Hacienda is asked again.
	*now = now.Add(11 * time.Minute)
	if r3, err := BCheckKey("with-doc", sampleKey); err != nil || r3.Cached || f.calls != 2 {
		t.Fatalf("expired: %+v calls=%d err=%v", r3, f.calls, err)
	}
}

func TestCheckProcessingAndNotRegistered(t *testing.T) {
	f := &fakeFlow{answer: &blhaciendaapi.StatusAnswer{Found: true, State: "procesando"}}
	now := useFlow(t, f)
	r, err := BCheckKey("c1", sampleKey)
	if err != nil || r.Status != StatusProcessing || r.ReceivedID != nil || r.HaciendaXMLBase64 != "" || f.applied[0] != "|" {
		t.Fatalf("processing: %+v %v %v", r, err, f.applied)
	}
	*now = now.Add(61 * time.Second) // processing is kept only 1 minute
	f.answer = &blhaciendaapi.StatusAnswer{Found: false, Cause: "no ha sido recibido"}
	if r, err := BCheckKey("c1", sampleKey); err != nil || r.Status != StatusNotRegistered || r.Detail != "no ha sido recibido" || f.calls != 2 {
		t.Fatalf("not registered: %+v %v", r, err)
	}
	for state, want := range map[string]string{"rechazado": StatusRejected, "recibido": StatusProcessing, "error": StatusError, "otro": StatusUnknown} {
		got := buildResult(KeyInfo{Key: sampleKey}, "sandbox", &blhaciendaapi.StatusAnswer{Found: true, State: state}, *now)
		if got.Status != want || got.Environment != "SANDBOX" {
			t.Fatalf("%s -> %s (%s)", state, got.Status, want)
		}
	}
}

func TestCheckLimitsAndErrors(t *testing.T) {
	f := &fakeFlow{answer: &blhaciendaapi.StatusAnswer{Found: true, State: "procesando"}}
	now := useFlow(t, f)
	if _, err := BCheckKey("c1", "123"); err == nil || !strings.HasPrefix(err.Error(), "invalid") || f.calls != 0 {
		t.Fatalf("invalid key must not ask Hacienda: %v", err)
	}
	if _, err := BCheckKey("no-atv", sampleKey); !errors.Is(err, ErrNoCredentials) {
		t.Fatalf("no ATV: %v", err)
	}
	for i := 0; i < ChecksPerHour; i++ {
		k := sampleKey[:40] + string(rune('0'+i%10)) + sampleKey[41:]
		k = k[:39] + string(rune('0'+i/10)) + k[40:]
		if _, err := BCheckKey("c1", k); err != nil {
			t.Fatalf("check %d: %v", i, err)
		}
	}
	if _, err := BCheckKey("c1", sampleKey[:30]+"9"+sampleKey[31:]); !errors.Is(err, ErrTooManyChecks) {
		t.Fatalf("61st check must be refused: %v", err)
	}
	if _, err := BCheckKey("c2", sampleKey); err != nil {
		t.Fatalf("another company has its own limit: %v", err)
	}
	*now = now.Add(time.Hour)
	if r, err := BCheckKey("c1", sampleKey[:30]+"9"+sampleKey[31:]); err != nil || r.ChecksLeft != ChecksPerHour-1 {
		t.Fatalf("after 1 hour the limit is free again: %+v %v", r, err)
	}
	f.err = blhaciendaapi.ErrUnavailable
	if _, err := BCheckKey("c3", sampleKey); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Hacienda down: %v", err)
	}
}
