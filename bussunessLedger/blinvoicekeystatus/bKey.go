package blinvoicekeystatus

import (
	"fmt"
	"strings"
	"time"
)

// Parts of a Hacienda key (clave numérica, 50 digits), invsys #18:
//
//	506 | ddmmyy | issuer ID (12) | consecutive (20) | situation (1) | security code (8)
//	consecutive = branch (3) + terminal (5) + document type (2) + number (10)
//
// Everything here is read from the digits; nothing is asked to Hacienda.

// KeyInfo is what the digits of a key say.
type KeyInfo struct {
	Key          string `json:"key"`
	Country      string `json:"country"`      // 506 = Costa Rica
	IssueDate    string `json:"issueDate"`    // YYYY-MM-DD
	IssuerID     string `json:"issuerId"`     // without the leading zeros
	Consecutive  string `json:"consecutive"`  // 20 digits
	Branch       string `json:"branch"`       // 3 digits
	Terminal     string `json:"terminal"`     // 5 digits
	DocumentType string `json:"documentType"` // 01..10
	KnownType    bool   `json:"knownType"`
	Number       string `json:"number"`       // 10 digits
	Situation    string `json:"situation"`    // 1 normal, 2 contingency, 3 no internet
	SecurityCode string `json:"securityCode"` // 8 digits
}

// DocumentTypes of the key (Hacienda v4.4). The screen shows the names.
var DocumentTypes = map[string]string{
	"01": "Electronic invoice",
	"02": "Electronic debit note",
	"03": "Electronic credit note",
	"04": "Electronic ticket",
	"05": "Receiver message: accepted",
	"06": "Receiver message: partially accepted",
	"07": "Receiver message: rejected",
	"08": "Electronic purchase invoice",
	"09": "Electronic export invoice",
	"10": "Electronic payment receipt",
}

// CleanKey keeps only the digits (people paste keys with spaces or dashes).
func CleanKey(raw string) string {
	var b strings.Builder
	for _, r := range raw {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// DecodeKey checks a key and returns its parts (pure, tested).
func DecodeKey(raw string) (KeyInfo, error) {
	key := CleanKey(raw)
	if key == "" {
		return KeyInfo{}, fmt.Errorf("invalid: write or paste the key (50 digits)")
	}
	if len(key) != 50 {
		return KeyInfo{}, fmt.Errorf("invalid: the key must have 50 digits; this one has %d", len(key))
	}
	if !strings.HasPrefix(key, "506") {
		return KeyInfo{}, fmt.Errorf("invalid: a Costa Rica key starts with 506")
	}
	day, month, year := key[3:5], key[5:7], key[7:9]
	date, err := time.Parse("2006-01-02", "20"+year+"-"+month+"-"+day)
	if err != nil {
		return KeyInfo{}, fmt.Errorf("invalid: the date inside the key (%s/%s/%s) is not a real date", day, month, year)
	}
	issuer := strings.TrimLeft(key[9:21], "0")
	if issuer == "" {
		return KeyInfo{}, fmt.Errorf("invalid: the key has no issuer identification")
	}
	info := KeyInfo{
		Key:          key,
		Country:      key[0:3],
		IssueDate:    date.Format("2006-01-02"),
		IssuerID:     issuer,
		Consecutive:  key[21:41],
		Branch:       key[21:24],
		Terminal:     key[24:29],
		DocumentType: key[29:31],
		Number:       key[31:41],
		Situation:    key[41:42],
		SecurityCode: key[42:50],
	}
	_, info.KnownType = DocumentTypes[info.DocumentType]
	return info, nil
}
