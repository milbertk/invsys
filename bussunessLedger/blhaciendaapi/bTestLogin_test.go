package blhaciendaapi

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// TestTestLoginAnswers: "Test connection" shows what Hacienda answered
// (invsys #48).
func TestTestLoginAnswers(t *testing.T) {
	f := &fakeHacienda{}
	useFake(t, f)

	ok, err := TestLogin(goodCreds)
	if err != nil || !ok.OK || ok.Code != LoginOK || ok.HTTPStatus != 200 || ok.ExpiresIn != 300 {
		t.Fatalf("good credentials: %+v %v", ok, err)
	}
	// The token is kept for the sendings: no second login.
	if token, err := Token(goodCreds); err != nil || token != "tok-xxx" || atomic.LoadInt32(&f.logins) != 1 {
		t.Fatalf("the token of the test is reused: %v (logins %d)", err, f.logins)
	}

	bad := goodCreds
	bad.Password = "wrong"
	refused, err := TestLogin(bad)
	if err != nil || refused.OK || refused.Code != LoginBadCredentials || refused.HTTPStatus != 401 || refused.Error != "invalid_grant" {
		t.Fatalf("wrong password: %+v %v", refused, err)
	}
	// A second test is a NEW login (the refused memory does not hide it)...
	if _, err := TestLogin(bad); err != nil || atomic.LoadInt32(&f.logins) != 3 {
		t.Fatalf("each test reaches Hacienda: logins %d", f.logins)
	}
	// ...but the sendings remember the refusal.
	if _, err := Token(bad); err == nil || atomic.LoadInt32(&f.logins) != 3 {
		t.Fatalf("the sendings do not retry a refused password at once: logins %d", f.logins)
	}
	if _, err := TestLogin(Credentials{Environment: "SANDBOX", Username: "x"}); err != ErrBadCredentials {
		t.Fatalf("no password: %v", err)
	}
	if _, err := TestLogin(Credentials{Environment: "MARS", Username: "x", Password: "y"}); err == nil {
		t.Fatal("unknown environment must fail")
	}
}

// TestTestLoginReasons: the reasons Hacienda gives are read and kept as text.
func TestTestLoginReasons(t *testing.T) {
	useFake(t, &fakeHacienda{})
	answers := map[string]struct {
		status int
		body   string
		code   string
	}{
		"disabled": {400, `{"error":"invalid_grant","error_description":"Account disabled"}`, LoginAccountDisabled},
		"locked":   {400, `{"error":"invalid_grant","error_description":"Account temporarily disabled"}`, LoginAccountLocked},
		"notready": {400, `{"error":"invalid_grant","error_description":"Account is not fully set up"}`, LoginAccountNotReady},
		"client":   {401, `{"error":"unauthorized_client","error_description":"Invalid client secret"}`, LoginWrongClient},
		"forbid":   {403, ``, LoginNotAllowed},
		"down":     {502, `<html>bad gateway</html>`, LoginUnavailable},
		"notoken":  {200, `{"expires_in":300}`, LoginUnavailable},
	}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		a := answers[r.Form.Get("username")]
		w.WriteHeader(a.status)
		_, _ = w.Write([]byte(a.body))
	}))
	defer srv.Close()
	loaded.Sandbox.TokenURL = srv.URL + "/token"
	apiHTTP = srv.Client()
	for user, a := range answers {
		got, err := TestLogin(Credentials{Environment: "SANDBOX", Username: user, Password: "p"})
		if err != nil || got.Code != a.code || got.HTTPStatus != a.status || got.OK {
			t.Errorf("%s: want %s/%d, got %+v %v", user, a.code, a.status, got, err)
		}
	}
	got, _ := TestLogin(Credentials{Environment: "SANDBOX", Username: "locked", Password: "p"})
	if got.Description != "Account temporarily disabled" {
		t.Errorf("Hacienda's description is kept: %q", got.Description)
	}
}

// TestTestLoginNoAnswer: Hacienda not answering is a result, not an error.
func TestTestLoginNoAnswer(t *testing.T) {
	useFake(t, &fakeHacienda{})
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	loaded.Sandbox.TokenURL = srv.URL + "/token"
	apiHTTP = srv.Client()
	srv.Close() // nobody answers
	got, err := TestLogin(goodCreds)
	if err != nil || got.Code != LoginUnavailable || got.HTTPStatus != 0 || got.NetworkError == "" {
		t.Fatalf("no answer: %+v %v", got, err)
	}
	if strings.Contains(got.NetworkError, "127.0.0.1") || strings.Contains(got.NetworkError, "http") {
		t.Fatalf("no address in the network error: %q", got.NetworkError)
	}

	slow := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { time.Sleep(300 * time.Millisecond) }))
	defer slow.Close()
	loaded.Sandbox.TokenURL = slow.URL + "/token"
	client := slow.Client()
	client.Timeout = 50 * time.Millisecond
	apiHTTP = client
	if got, err := TestLogin(goodCreds); err != nil || got.Code != LoginTimeout {
		t.Fatalf("timeout: %+v %v", got, err)
	}
}

func TestRefusedCode(t *testing.T) {
	cases := map[[2]string]string{
		{"invalid_grant", "Invalid user credentials"}:     LoginBadCredentials,
		{"invalid_grant", ""}:                             LoginBadCredentials,
		{"", ""}:                                          LoginBadCredentials,
		{"invalid_grant", "Account disabled"}:             LoginAccountDisabled,
		{"invalid_grant", "Account temporarily disabled"}: LoginAccountLocked,
		{"invalid_grant", "Account is not fully set up"}:  LoginAccountNotReady,
		{"invalid_client", "whatever"}:                    LoginWrongClient,
	}
	for in, want := range cases {
		if got := refusedCode(in[0], in[1]); got != want {
			t.Errorf("%v: want %s, got %s", in, want, got)
		}
	}
}

func TestAccountOf(t *testing.T) {
	payload := base64.RawURLEncoding.EncodeToString([]byte(`{"name":"ACME  S.A.\n","preferred_username":"cpj-3-101-999999@stag"}`))
	if got := accountOf("h." + payload + ".s"); got != "ACME S.A." {
		t.Fatalf("name: %q", got)
	}
	onlyUser := base64.RawURLEncoding.EncodeToString([]byte(`{"preferred_username":"cpj-3-101-999999@stag"}`))
	if got := accountOf("h." + onlyUser + ".s"); got != "cpj-3-101-999999@stag" {
		t.Fatalf("username: %q", got)
	}
	for _, token := range []string{"tok-xxx", "a.%%%.c", "a.e30.c"} {
		if got := accountOf(token); got != "" {
			t.Fatalf("%q: %q", token, got)
		}
	}
	if got := cleanAnswerText(strings.Repeat("a", 400)); len([]rune(got)) != maxAnswerText+1 {
		t.Fatalf("long text is cut: %d", len([]rune(got)))
	}
}
