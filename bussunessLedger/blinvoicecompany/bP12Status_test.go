package blinvoicecompany

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/milbertk/invsys/dataBasesLedger/invoicecompany"
)

// invsys #9 (2026-11-26): .p12 key status and expired upload.

func TestP12StatusOf(t *testing.T) {
	now := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	day := 24 * time.Hour
	cases := []struct {
		name       string
		validUntil time.Time
		wantStatus string
		wantDays   int
	}{
		{"far away", now.Add(400 * day), P12StatusValid, 400},
		{"31 days", now.Add(31*day + time.Hour), P12StatusValid, 31},
		{"exactly 30 days", now.Add(30 * day), P12StatusExpiresSoon, 30},
		{"10 days", now.Add(10*day + time.Hour), P12StatusExpiresSoon, 10},
		{"last day", now.Add(5 * time.Hour), P12StatusExpiresSoon, 0},
		{"expires right now", now, P12StatusExpired, 0},
		{"expired 1 hour ago", now.Add(-time.Hour), P12StatusExpired, -1},
		{"expired 3 days ago", now.Add(-3 * day), P12StatusExpired, -3},
	}
	for _, c := range cases {
		status, days := P12StatusOf(c.validUntil, now)
		if status != c.wantStatus || days != c.wantDays {
			t.Errorf("%s: got %s/%d, want %s/%d", c.name, status, days, c.wantStatus, c.wantDays)
		}
	}
}

func TestApplyP12Status(t *testing.T) {
	now := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)

	applyP12Status(nil, now) // must not panic

	none := &HaciendaView{}
	applyP12Status(none, now)
	if none.P12Status != "" || none.P12DaysLeft != nil || none.P12WarningDays != 0 || none.P12Expired {
		t.Fatalf("no key must have no status: %+v", none)
	}

	soon := now.Add(12 * 24 * time.Hour)
	view := &HaciendaView{HasP12: true}
	view.P12ValidUntil = &soon
	applyP12Status(view, now)
	if view.P12Status != P12StatusExpiresSoon || view.P12DaysLeft == nil || *view.P12DaysLeft != 12 ||
		view.P12WarningDays != P12WarningDays || view.P12Expired {
		t.Fatalf("expires soon: %+v", view)
	}

	past := now.Add(-48 * time.Hour)
	view.P12ValidUntil = &past
	applyP12Status(view, now)
	if view.P12Status != P12StatusExpired || !view.P12Expired || *view.P12DaysLeft != -2 {
		t.Fatalf("expired: %+v", view)
	}

	// A date without the key (file or PIN removed) shows no status.
	view.HasP12 = false
	applyP12Status(view, now)
	if view.P12Status != "" || view.P12Expired {
		t.Fatalf("date without key: %+v", view)
	}
}

func TestApplyP12RefusesExpiredKey(t *testing.T) {
	expiredOn := time.Now().Add(-30 * time.Minute).Truncate(time.Second)
	data := testP12(t, "1234", expiredOn)

	config := &invoicecompany.HaciendaConfigS{}
	result := &HaciendaSaveResult{}
	err := applyP12(config, false, "1234", &P12Upload{FileName: "old.p12", Data: data}, result)
	if !errors.Is(err, ErrP12Expired) {
		t.Fatalf("expired key must be ErrP12Expired, got %v", err)
	}
	var expired *P12ExpiredError
	if !errors.As(err, &expired) || !expired.ValidUntil.Equal(expiredOn.UTC()) {
		t.Fatalf("the error must carry the date, got %#v", err)
	}
	// Same text as before invsys #9.
	want := "invalid P12: the certificate expired on " + expiredOn.UTC().Format("2006-01-02")
	if err.Error() != want {
		t.Fatalf("message %q, want %q", err.Error(), want)
	}
	if config.P12FileEnc != nil || config.P12PinEnc != nil || config.P12ValidUntil != nil {
		t.Fatalf("nothing may be saved for an expired key: %+v", config)
	}
}

func TestApplyP12AcceptsKeyThatExpiresSoon(t *testing.T) {
	t.Setenv("INVSYS_ENCRYPTION_KEY", strings.Repeat("k", 40))
	until := time.Now().Add(10 * 24 * time.Hour).Truncate(time.Second)
	data := testP12(t, "1234", until)

	config := &invoicecompany.HaciendaConfigS{}
	result := &HaciendaSaveResult{}
	if err := applyP12(config, false, "1234", &P12Upload{FileName: "soon.p12", Data: data}, result); err != nil {
		t.Fatalf("a key that expires in 10 days is still valid: %v", err)
	}
	if config.P12ValidUntil == nil || !config.P12ValidUntil.Equal(until.UTC()) || !result.P12Replaced {
		t.Fatalf("key not applied: %+v / %+v", config, result)
	}
	view := &HaciendaView{HaciendaConfigS: *config, HasP12: true}
	applyP12Status(view, time.Now())
	if view.P12Status != P12StatusExpiresSoon {
		t.Fatalf("status after upload: %q", view.P12Status)
	}
}

func TestErrorDetails(t *testing.T) {
	until := time.Date(2025, 3, 10, 18, 0, 0, 0, time.UTC)
	wrapped := fmt.Errorf("save: %w", &P12ExpiredError{ValidUntil: until})
	got := ErrorDetails(wrapped)
	if got["code"] != "P12_EXPIRED" || got["validUntil"] != "2025-03-10" {
		t.Fatalf("details %v", got)
	}
	if ErrorDetails(ErrInvalidP12) != nil || ErrorDetails(nil) != nil {
		t.Fatal("other errors must have no details")
	}
}
