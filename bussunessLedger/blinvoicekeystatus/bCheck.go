package blinvoicekeystatus

import (
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/milbertk/invsys/bussunessLedger/blhaciendaapi"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicecompany"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicereceived"
	"github.com/milbertk/invsys/dataBasesLedger/invoicecompany"
	emailnotifier "github.com/milbertk/invsys/shared"
)

// Check a key (invsys #18, 2026-12-02): the user pastes the key of ANY
// electronic document (sent to the company or not) and invsys asks Hacienda
// its status with the ATV API user of the company. Nothing new is saved in
// the database; when the key is a document the company already received, its
// Hacienda status is updated (Receiver messages shows it too).
//
// Limits: 60 questions to Hacienda per company and hour. Final answers
// (accepted / rejected) are kept in memory 1 hour, the others 1 minute.

// Status of a checked key.
const (
	StatusAccepted      = "ACCEPTED"       // aceptado
	StatusRejected      = "REJECTED"       // rechazado
	StatusProcessing    = "PROCESSING"     // recibido / procesando
	StatusNotRegistered = "NOT_REGISTERED" // Hacienda never received that key
	StatusError         = "ERROR"          // Hacienda could not process it (ind-estado "error")
	StatusUnknown       = "UNKNOWN"        // another answer of Hacienda
)

const (
	ChecksPerHour = 60
	finalCacheTTL = time.Hour
	shortCacheTTL = time.Minute
	cacheLimit    = 2000
)

// Party is the issuer or the receiver of the checked document.
type Party = blinvoicereceived.AnswerParty

// KeyStatusResult is the answer of GET .../invoicing/key-status?key=
type KeyStatusResult struct {
	Key               string    `json:"key"`
	Status            string    `json:"status"`
	HaciendaState     string    `json:"haciendaState"` // ind-estado as Hacienda wrote it
	HaciendaDate      string    `json:"haciendaDate"`
	Detail            string    `json:"detail"` // DetalleMensaje, or why Hacienda did not find it
	Issuer            *Party    `json:"issuer"`
	Receiver          *Party    `json:"receiver"`
	TotalTax          *float64  `json:"totalTax"`
	Total             *float64  `json:"total"`
	HaciendaXMLBase64 string    `json:"haciendaXmlBase64,omitempty"` // MensajeHacienda (download)
	KeyInfo           KeyInfo   `json:"keyInfo"`
	Environment       string    `json:"environment"` // SANDBOX | PRODUCTION (of the company)
	ReceivedID        *int64    `json:"receivedId"`  // the document in Receiver messages, if any
	ReceivedUpdated   bool      `json:"receivedUpdated"`
	CheckedAt         time.Time `json:"checkedAt"`
	Cached            bool      `json:"cached"`
	ChecksLeft        int       `json:"checksLeft"` // questions to Hacienda left this hour
}

type cacheEntry struct {
	result  KeyStatusResult
	expires time.Time
}

var (
	nowFn         = time.Now
	statusFn      = blhaciendaapi.GetStatus
	credentialsFn = companyCredentials
	applyFn       = blinvoicereceived.BApplyHaciendaAnswer

	mu      sync.Mutex
	cache   = map[string]cacheEntry{}
	history = map[string][]time.Time{} // questions to Hacienda per company (last hour)
)

// BCheckKey checks a key for the company.
func BCheckKey(companyID, rawKey string) (*KeyStatusResult, error) {
	info, err := DecodeKey(rawKey)
	if err != nil {
		return nil, err
	}
	creds, err := credentialsFn(companyID)
	if err != nil {
		return nil, err
	}

	now := nowFn()
	cacheKey := companyID + "|" + strings.ToUpper(creds.Environment) + "|" + info.Key
	mu.Lock()
	if entry, ok := cache[cacheKey]; ok && now.Before(entry.expires) {
		result := entry.result
		result.Cached = true
		result.ChecksLeft = checksLeftLocked(companyID, now)
		mu.Unlock()
		return &result, nil
	}
	if checksLeftLocked(companyID, now) <= 0 {
		mu.Unlock()
		return nil, ErrTooManyChecks
	}
	history[companyID] = append(history[companyID], now)
	mu.Unlock()

	answer, err := statusFn(creds, info.Key)
	if err != nil {
		return nil, err
	}
	result := buildResult(info, creds.Environment, answer, now)

	receivedStatus := ""
	switch result.Status {
	case StatusAccepted:
		receivedStatus = "ACCEPTED"
	case StatusRejected:
		receivedStatus = "REJECTED"
	}
	receivedID, updated, err := applyFn(companyID, info.Key, receivedStatus, result.Detail, answer.AnswerXML)
	if err != nil {
		return nil, fmt.Errorf("failed to update the received document: %w", err)
	}
	result.ReceivedID, result.ReceivedUpdated = receivedID, updated

	ttl := shortCacheTTL
	if result.Status == StatusAccepted || result.Status == StatusRejected {
		ttl = finalCacheTTL
	}
	mu.Lock()
	if len(cache) >= cacheLimit {
		for k, e := range cache {
			if !now.Before(e.expires) {
				delete(cache, k)
			}
		}
		if len(cache) >= cacheLimit {
			cache = map[string]cacheEntry{}
		}
	}
	stored := result
	stored.ReceivedUpdated = false // a cached answer changed nothing
	cache[cacheKey] = cacheEntry{result: stored, expires: now.Add(ttl)}
	result.ChecksLeft = checksLeftLocked(companyID, now)
	mu.Unlock()
	return &result, nil
}

// buildResult turns the Hacienda answer into the screen result (pure, tested).
func buildResult(info KeyInfo, environment string, answer *blhaciendaapi.StatusAnswer, now time.Time) KeyStatusResult {
	result := KeyStatusResult{
		Key:          info.Key,
		KeyInfo:      info,
		Environment:  strings.ToUpper(environment),
		CheckedAt:    now,
		HaciendaDate: answer.Date,
	}
	if !answer.Found {
		result.Status = StatusNotRegistered
		result.Detail = answer.Cause
		return result
	}
	result.HaciendaState = answer.State
	switch answer.State {
	case "aceptado":
		result.Status = StatusAccepted
	case "rechazado":
		result.Status = StatusRejected
	case "recibido", "procesando":
		result.Status = StatusProcessing
	case "error":
		result.Status = StatusError
	default:
		result.Status = StatusUnknown
	}
	if len(answer.AnswerXML) > 0 {
		result.HaciendaXMLBase64 = base64.StdEncoding.EncodeToString(answer.AnswerXML)
		if parsed, err := blinvoicereceived.ReadHaciendaAnswer(answer.AnswerXML); err == nil {
			result.Detail = parsed.Detail
			issuer := parsed.Issuer
			result.Issuer = &issuer
			result.Receiver = parsed.Receiver
			result.TotalTax = parsed.TotalTax
			result.Total = parsed.Total
		}
	}
	return result
}

// checksLeftLocked removes the questions older than 1 hour and returns how
// many are left (mu must be locked).
func checksLeftLocked(companyID string, now time.Time) int {
	list := history[companyID]
	kept := list[:0]
	for _, t := range list {
		if now.Sub(t) < time.Hour {
			kept = append(kept, t)
		}
	}
	if len(kept) == 0 {
		delete(history, companyID)
	} else {
		history[companyID] = kept
	}
	left := ChecksPerHour - len(kept)
	if left < 0 {
		left = 0
	}
	return left
}

// companyCredentials loads the environment and the ATV API user of the
// company (the password is decrypted only in memory).
func companyCredentials(companyID string) (blhaciendaapi.Credentials, error) {
	mode, err := blinvoicecompany.CompanyBillingMode(companyID)
	if errors.Is(err, blinvoicecompany.ErrNoInvoicingSetup) {
		return blhaciendaapi.Credentials{}, ErrNotHacienda
	}
	if err != nil {
		return blhaciendaapi.Credentials{}, err
	}
	if mode != blinvoicecompany.BillingModeHacienda {
		return blhaciendaapi.Credentials{}, ErrNotHacienda
	}
	config := invoicecompany.HaciendaConfigS{CompanyID: companyID}
	if err := config.Select(); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return blhaciendaapi.Credentials{}, ErrNoCredentials
		}
		return blhaciendaapi.Credentials{}, fmt.Errorf("failed to load Hacienda configuration: %w", err)
	}
	if config.AtvUsername == nil || strings.TrimSpace(*config.AtvUsername) == "" ||
		config.AtvPasswordEnc == nil || *config.AtvPasswordEnc == "" {
		return blhaciendaapi.Credentials{}, ErrNoCredentials
	}
	password, err := emailnotifier.DecryptSecret(*config.AtvPasswordEnc)
	if err != nil {
		return blhaciendaapi.Credentials{}, fmt.Errorf("failed to read the ATV password: %w", err)
	}
	environment := strings.ToUpper(strings.TrimSpace(config.Environment))
	if environment == "" {
		environment = blhaciendaapi.EnvironmentSandbox
	}
	return blhaciendaapi.Credentials{
		Environment: environment,
		Username:    strings.TrimSpace(*config.AtvUsername),
		Password:    password,
	}, nil
}
