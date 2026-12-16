package blinvoiceissued

import (
	"crypto/rand"
	"fmt"
	"math/big"
	"strings"
	"time"
)

// Consecutive number and key (Clave) of a document (invsys #21).
//
//	consecutive (20 digits) = branch (3) + terminal (5) + type (2) + number (10)
//	key (50)                = 506 + ddmmyy + issuer ID (12, zeros on the left)
//	                          + consecutive (20) + situation (1 = normal)
//	                          + security code (8, random)
//
// The issuer ID of the key is always the company that makes the document
// (also in a purchase invoice, where the XML Emisor is the supplier).

// costaRica is the time zone of FechaEmision (UTC-6, no daylight saving).
var costaRica = func() *time.Location {
	if location, err := time.LoadLocation("America/Costa_Rica"); err == nil {
		return location
	}
	return time.FixedZone("CST", -6*60*60)
}()

// situationNormal: the document is sent normally (2 = contingency, 3 = no internet).
const situationNormal = "1"

// buildConsecutive returns the 20-digit consecutive number (pure, tested).
func buildConsecutive(branch, terminal, typeDigits string, number int64) (string, error) {
	if len(branch) != 3 || len(terminal) != 5 || len(typeDigits) != 2 || !digitsOnly(branch+terminal+typeDigits) {
		return "", setupMissing("the branch must have 3 digits and the terminal 5")
	}
	if number < 1 || number > 9999999999 {
		return "", fmt.Errorf("consecutive number out of range: %d", number)
	}
	return fmt.Sprintf("%s%s%s%010d", branch, terminal, typeDigits, number), nil
}

// buildKey returns the 50-character key (pure, tested; security code given).
func buildKey(issuedAt time.Time, issuerID, consecutive, securityCode string) (string, error) {
	id := strings.TrimSpace(issuerID)
	if id == "" || len(id) > 12 || !digitsOnly(id) {
		return "", setupMissing("the identification of the company must have up to 12 digits")
	}
	if len(consecutive) != 20 || !digitsOnly(consecutive) {
		return "", fmt.Errorf("invalid consecutive %q", consecutive)
	}
	if len(securityCode) != 8 || !digitsOnly(securityCode) {
		return "", fmt.Errorf("invalid security code")
	}
	local := issuedAt.In(costaRica)
	return "506" + local.Format("020106") + fmt.Sprintf("%012s", id) + consecutive + situationNormal + securityCode, nil
}

// newSecurityCode returns 8 random digits.
func newSecurityCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(100000000))
	if err != nil {
		return "", fmt.Errorf("failed to create the security code: %w", err)
	}
	return fmt.Sprintf("%08d", n.Int64()), nil
}

// xmlDateTime writes a date the way Hacienda expects it: 2026-12-02T10:15:30-06:00.
func xmlDateTime(t time.Time) string {
	return t.In(costaRica).Format("2006-01-02T15:04:05-07:00")
}

func digitsOnly(value string) bool {
	if value == "" {
		return false
	}
	for _, r := range value {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
