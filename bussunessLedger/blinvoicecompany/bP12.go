package blinvoicecompany

import (
	"math"
	"time"

	pkcs12 "software.sslmate.com/src/go-pkcs12"
)

// P12Info is what invsys reads from the Hacienda certificate (no secrets).
type P12Info struct {
	Subject    string    `json:"subject"`
	ValidUntil time.Time `json:"validUntil"`
}

// ReadP12 opens the .p12 with its PIN and returns the certificate owner and
// expiry. A wrong PIN or a damaged file -> ErrInvalidP12 (the real reason is
// not shown: it could help someone guess the PIN).
// Step 3 (signing) will use the same library to get the private key.
func ReadP12(data []byte, pin string) (*P12Info, error) {
	_, certificate, _, err := pkcs12.DecodeChain(data, pin)
	if err != nil || certificate == nil {
		return nil, ErrInvalidP12
	}
	return &P12Info{
		Subject:    certificate.Subject.String(),
		ValidUntil: certificate.NotAfter,
	}, nil
}

// Status of the saved .p12 key (invsys #9, 2026-11-26). GET setup recalculates
// it on every call with the server clock, so the Company configuration page
// and the Home page always show the current state.
const (
	P12StatusValid       = "VALID"
	P12StatusExpiresSoon = "EXPIRES_SOON" // P12WarningDays or less left
	P12StatusExpired     = "EXPIRED"
)

// P12WarningDays: the screens warn this many days before the key expires
// (decided 2026-11-26).
const P12WarningDays = 30

// P12StatusOf returns the status of a key that expires at validUntil and the
// whole days left: 0 on the last day, negative once expired (-1 = expired
// less than a day ago). Same rule as before for "expired": validUntil must be
// after now (pure, tested).
func P12StatusOf(validUntil, now time.Time) (status string, daysLeft int) {
	daysLeft = int(math.Floor(validUntil.Sub(now).Hours() / 24))
	switch {
	case !validUntil.After(now):
		return P12StatusExpired, daysLeft
	case daysLeft <= P12WarningDays:
		return P12StatusExpiresSoon, daysLeft
	default:
		return P12StatusValid, daysLeft
	}
}

// applyP12Status fills the key status of a Hacienda view (no key or no date =
// no status) (pure, tested).
func applyP12Status(view *HaciendaView, now time.Time) {
	if view == nil {
		return
	}
	view.P12Status = ""
	view.P12DaysLeft = nil
	view.P12WarningDays = 0
	if !view.HasP12 || view.P12ValidUntil == nil {
		view.P12Expired = false
		return
	}
	status, days := P12StatusOf(*view.P12ValidUntil, now)
	view.P12Status = status
	view.P12DaysLeft = &days
	view.P12WarningDays = P12WarningDays
	view.P12Expired = status == P12StatusExpired
}
