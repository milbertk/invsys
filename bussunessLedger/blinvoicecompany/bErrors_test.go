package blinvoicecompany

import (
	"fmt"
	"testing"
	"time"
)

// invsys #44: a repeated identification number has its own code for the screen.
func TestErrorDetailsCodes(t *testing.T) {
	got := ErrorDetails(fmt.Errorf("saving: %w", ErrIdentificationInUse))
	if got["code"] != ErrorCodeIdentificationInUse {
		t.Fatalf("identification in use = %v", got)
	}
	got = ErrorDetails(&P12ExpiredError{ValidUntil: time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)})
	if got["code"] != ErrorCodeP12Expired || got["validUntil"] != "2026-01-02" {
		t.Fatalf("expired = %v", got)
	}
	if ErrorDetails(ErrWrongCountry) != nil {
		t.Fatalf("other errors have no code")
	}
}
