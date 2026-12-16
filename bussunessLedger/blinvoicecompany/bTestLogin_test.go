package blinvoicecompany

import (
	"errors"
	"testing"
	"time"

	"github.com/milbertk/invsys/bussunessLedger/blhaciendaapi"
)

// fakeLoginTest replaces the saved configuration and Hacienda (invsys #48).
func fakeLoginTest(t *testing.T, saved *savedLogin) *[]blhaciendaapi.Credentials {
	t.Helper()
	calls := &[]blhaciendaapi.Credentials{}
	prevSaved, prevLogin, prevNow := savedLoginFn, testLoginFn, loginTestNow
	savedLoginFn = func(string) (*savedLogin, error) { return saved, nil }
	testLoginFn = func(c blhaciendaapi.Credentials) (*blhaciendaapi.LoginTest, error) {
		*calls = append(*calls, c)
		if c.Password == "right" {
			return &blhaciendaapi.LoginTest{OK: true, Code: blhaciendaapi.LoginOK, HTTPStatus: 200}, nil
		}
		return &blhaciendaapi.LoginTest{Code: blhaciendaapi.LoginBadCredentials, HTTPStatus: 401, Error: "invalid_grant"}, nil
	}
	now := time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)
	loginTestNow = func() time.Time { return now }
	loginTestsMu.Lock()
	loginTests = map[string][]time.Time{}
	loginTestsMu.Unlock()
	t.Cleanup(func() { savedLoginFn, testLoginFn, loginTestNow = prevSaved, prevLogin, prevNow })
	return calls
}

const stagUser = "cpj-3-101-123456@stag.comprobanteselectronicos.go.cr"

func TestLoginTestUsesScreenOrSaved(t *testing.T) {
	calls := fakeLoginTest(t, &savedLogin{Environment: "SANDBOX", Username: stagUser, Password: "right", IdentificationNumber: "3101123456"})

	// Nothing typed: the saved user and password.
	r, err := BTestHaciendaLogin("c1", HaciendaLoginTestInput{})
	if err != nil || !r.OK || r.Code != "OK" || !r.UsedSavedUser || !r.UsedSavedPassword || !r.CalledHacienda || len(r.Warnings) != 0 {
		t.Fatalf("saved values: %+v %v", r, err)
	}
	// A typed password is tested, not the saved one.
	r, err = BTestHaciendaLogin("c1", HaciendaLoginTestInput{AtvPassword: "typed"})
	if err != nil || r.OK || r.Code != blhaciendaapi.LoginBadCredentials || r.UsedSavedPassword || !r.UsedSavedUser {
		t.Fatalf("typed password: %+v %v", r, err)
	}
	if len(*calls) != 2 || (*calls)[1].Password != "typed" || (*calls)[1].Environment != "SANDBOX" {
		t.Fatalf("calls: %+v", *calls)
	}
	if r.TestsLeft != loginTestLimit-2 {
		t.Fatalf("tests left: %d", r.TestsLeft)
	}
}

func TestLoginTestLocalChecks(t *testing.T) {
	calls := fakeLoginTest(t, nil) // nothing saved

	if r, _ := BTestHaciendaLogin("c1", HaciendaLoginTestInput{AtvPassword: "x"}); r.Code != LoginTestNoUser || r.CalledHacienda {
		t.Fatalf("no user: %+v", r)
	}
	if r, _ := BTestHaciendaLogin("c1", HaciendaLoginTestInput{AtvUsername: stagUser}); r.Code != LoginTestNoPassword {
		t.Fatalf("no password: %+v", r)
	}
	// A sandbox user with Production: Hacienda is not called.
	r, err := BTestHaciendaLogin("c1", HaciendaLoginTestInput{Environment: "PRODUCTION", AtvUsername: stagUser, AtvPassword: "right"})
	if err != nil || r.Code != LoginTestWrongEnvironment || r.UserEnvironment != "SANDBOX" || r.CalledHacienda || r.Login != nil {
		t.Fatalf("wrong environment: %+v %v", r, err)
	}
	// Another identification: a warning, the test still runs.
	r, err = BTestHaciendaLogin("c1", HaciendaLoginTestInput{AtvUsername: stagUser, AtvPassword: "right", IdentificationNumber: "3-101-999999"})
	if err != nil || !r.OK || len(r.Warnings) != 1 || r.Warnings[0] != LoginWarningIdentification {
		t.Fatalf("identification warning: %+v %v", r, err)
	}
	if len(*calls) != 1 {
		t.Fatalf("only the last test reaches Hacienda: %d", len(*calls))
	}
	if _, err := BTestHaciendaLogin("c1", HaciendaLoginTestInput{Environment: "MARS"}); err == nil {
		t.Fatal("unknown environment")
	}
	if _, err := BTestHaciendaLogin("c1", HaciendaLoginTestInput{AtvUsername: "a b"}); err == nil {
		t.Fatal("user with spaces")
	}
}

func TestLoginTestLimit(t *testing.T) {
	calls := fakeLoginTest(t, &savedLogin{Username: stagUser, Password: "wrong"})
	start := loginTestNow()
	for i := 0; i < loginTestLimit; i++ {
		if _, err := BTestHaciendaLogin("c1", HaciendaLoginTestInput{}); err != nil {
			t.Fatalf("test %d: %v", i+1, err)
		}
	}
	_, err := BTestHaciendaLogin("c1", HaciendaLoginTestInput{})
	var tooMany *TooManyLoginTestsError
	if !errors.As(err, &tooMany) || !errors.Is(err, ErrTooManyLoginTests) || tooMany.RetryAfter != loginTestWindow {
		t.Fatalf("6th test: %v", err)
	}
	details := ErrorDetails(err)
	if details["code"] != ErrorCodeTooManyLoginTests || details["retryAfterSeconds"] != "600" {
		t.Fatalf("details: %v", details)
	}
	if len(*calls) != loginTestLimit {
		t.Fatalf("the refused test does not reach Hacienda: %d", len(*calls))
	}
	// Another company is not affected.
	if _, err := BTestHaciendaLogin("c2", HaciendaLoginTestInput{}); err != nil {
		t.Fatalf("other company: %v", err)
	}
	// After the window, the company can test again.
	loginTestNow = func() time.Time { return start.Add(loginTestWindow + time.Second) }
	if r, err := BTestHaciendaLogin("c1", HaciendaLoginTestInput{}); err != nil || r.TestsLeft != loginTestLimit-1 {
		t.Fatalf("after the window: %+v %v", r, err)
	}
}

func TestUserEnvironment(t *testing.T) {
	cases := map[string]string{
		stagUser: "SANDBOX",
		"cpf-01-0234-0567@prod.comprobanteselectronicos.go.cr": "PRODUCTION",
		"CPJ-3-101-1@PROD.comprobanteselectronicos.go.cr":      "PRODUCTION",
		"someone@example.com":                                  "",
		"no-domain":                                            "",
	}
	for user, want := range cases {
		if got := UserEnvironment(user); got != want {
			t.Errorf("%s: want %q, got %q", user, want, got)
		}
	}
}

func TestIdentificationMatches(t *testing.T) {
	cases := []struct {
		user, id string
		want     bool
	}{
		{stagUser, "3101123456", true},
		{stagUser, "3-101-123456", true},
		{stagUser, "3101999999", false},
		{"cpf-01-0234-0567@stag.comprobanteselectronicos.go.cr", "102340567", true},
		{"cpf-01-0234-0567@stag.comprobanteselectronicos.go.cr", "102340568", false},
		{"other-user@stag.comprobanteselectronicos.go.cr", "3101123456", true}, // nothing to compare
		{stagUser, "", true},
	}
	for _, c := range cases {
		if got := IdentificationMatches(c.user, c.id); got != c.want {
			t.Errorf("%s / %s: want %v", c.user, c.id, c.want)
		}
	}
	if RetryAfterSeconds(1500*time.Millisecond) != 2 || RetryAfterSeconds(0) != 1 {
		t.Fatal("RetryAfterSeconds rounds up")
	}
}
