package blinvoiceproduct

import (
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/milbertk/invsys/dataBasesLedger/invoiceproduct"
)

// CABYS check of the lines of a document (invsys #29, 2026-12-06).
//
// Every code of an electronic document must exist in Hacienda's current
// CABYS catalog (Hacienda rejects a document with an unknown code). invsys
// keeps the codes it already checked in tbl_inv_cabys_code (sql/19) and asks
// Hacienda's public service only for new or old ones:
//
//	found        kept 30 days, then asked again
//	not found    kept 1 day (a new catalog version may add it)
//
// When the service does not answer, the document is NOT stopped: a code
// already known is used as it was; an unknown one is UNVERIFIED (a warning;
// Hacienda checks it anyway when the document is sent). Then invsys does not
// ask again for a few minutes (HACIENDA_CABYS_PAUSE_SECONDS, default 300), so a
// slow or blocked service never makes every sale wait. At most
// cabysMaxLookups new codes are asked per document, because Hacienda blocks an
// IP for 10 minutes after too many queries.

// Result of the check of one code.
const (
	CabysFound      = "FOUND"
	CabysNotFound   = "NOT_FOUND"
	CabysUnverified = "UNVERIFIED"
)

// CabysCheck is what invsys knows of one CABYS code.
type CabysCheck struct {
	Code        string
	Status      string   // FOUND | NOT_FOUND | UNVERIFIED
	Description string   // FOUND
	TaxRate     *float64 // FOUND: VAT % of the code in the catalog
}

// IsServiceCabys: CABYS sections 5 to 9 are services, 0 to 4 goods (the catalog
// follows the UN Central Product Classification) (pure, tested).
func IsServiceCabys(code string) bool {
	code = strings.TrimSpace(code)
	return len(code) > 0 && code[0] >= '5' && code[0] <= '9'
}

const (
	cabysFoundTTL     = 30 * 24 * time.Hour
	cabysMissingTTL   = 24 * time.Hour
	cabysCheckTimeout = 3 * time.Second
	cabysMaxLookups   = 20
	cabysDefaultPause = 5 * time.Minute
)

var (
	// cabysPausedUntil: after the service did not answer, no question until then.
	cabysPauseMu     sync.Mutex
	cabysPausedUntil time.Time
)

// cabysPause: how long invsys waits before asking again after the service did
// not answer (HACIENDA_CABYS_PAUSE_SECONDS, 0 = ask every time; tests).
func cabysPause() time.Duration {
	if v := strings.TrimSpace(os.Getenv("HACIENDA_CABYS_PAUSE_SECONDS")); v != "" {
		if seconds, err := strconv.Atoi(v); err == nil && seconds >= 0 && seconds <= 3600 {
			return time.Duration(seconds) * time.Second
		}
	}
	return cabysDefaultPause
}

func cabysServicePaused(now time.Time) bool {
	cabysPauseMu.Lock()
	defer cabysPauseMu.Unlock()
	return now.Before(cabysPausedUntil)
}

func pauseCabysService(now time.Time) {
	cabysPauseMu.Lock()
	cabysPausedUntil = now.Add(cabysPause())
	cabysPauseMu.Unlock()
}

var (
	cabysCheckHTTP = &http.Client{Timeout: cabysCheckTimeout}
	// errCabysNoAnswer: the service did not answer (or blocked us): stop asking.
	errCabysNoAnswer = errors.New("cabys service not available")
	// cabysLookupFn asks Hacienda for one code (replaced in tests).
	cabysLookupFn = lookupCabysCode
	// cabysStoreFn loads / saves the known codes (replaced in tests).
	cabysLoadFn = invoiceproduct.SelectCabysCodes
	cabysSaveFn = func(row *invoiceproduct.CabysCodeS) error { return row.Upsert() }
)

// CheckCabysCodes checks the codes of a document (13 digits; others are
// ignored: the caller checks the format). A database error is returned;
// Hacienda not answering is not an error (UNVERIFIED).
func CheckCabysCodes(codes []string) (map[string]CabysCheck, error) {
	unique := make([]string, 0, len(codes))
	seen := map[string]bool{}
	for _, code := range codes {
		code = strings.TrimSpace(code)
		if !cabysCodePattern.MatchString(code) || seen[code] {
			continue
		}
		seen[code] = true
		unique = append(unique, code)
	}
	result := make(map[string]CabysCheck, len(unique))
	if len(unique) == 0 {
		return result, nil
	}
	known, err := cabysLoadFn(unique)
	if err != nil {
		return nil, err
	}

	now := cabysNowFn()
	lookups, available := 0, !cabysServicePaused(now)
	for _, code := range unique {
		row, have := known[code]
		if have && fresh(row, now) {
			result[code] = checkOf(code, &row)
			continue
		}
		if available && lookups < cabysMaxLookups {
			lookups++
			item, found, err := cabysLookupFn(code)
			if err == nil {
				saved := invoiceproduct.CabysCodeS{CabysCode: code, Found: found}
				if found {
					rate := item.TaxRate
					description := item.Description
					saved.TaxRate, saved.Description = &rate, &description
				}
				if err := cabysSaveFn(&saved); err != nil {
					log.Printf("[CABYS] the code %s could not be saved: %v", code, err)
				}
				result[code] = checkOf(code, &saved)
				continue
			}
			available = false
			pauseCabysService(now)
			log.Printf("[CABYS] Hacienda's catalog service did not answer (no more questions for %s): %v", cabysPause(), err)
		}
		// Not asked (service down or too many new codes): use what we have.
		switch {
		case have && row.Found:
			result[code] = checkOf(code, &row)
		default:
			result[code] = CabysCheck{Code: code, Status: CabysUnverified}
		}
	}
	return result, nil
}

// fresh: the saved answer is recent enough to trust without asking again.
func fresh(row invoiceproduct.CabysCodeS, now time.Time) bool {
	ttl := cabysMissingTTL
	if row.Found {
		ttl = cabysFoundTTL
	}
	return now.Sub(row.CheckedAt) < ttl
}

func checkOf(code string, row *invoiceproduct.CabysCodeS) CabysCheck {
	if !row.Found {
		return CabysCheck{Code: code, Status: CabysNotFound}
	}
	check := CabysCheck{Code: code, Status: CabysFound, TaxRate: row.TaxRate}
	if row.Description != nil {
		check.Description = *row.Description
	}
	return check
}

// lookupCabysCode asks Hacienda's catalog for one code: (item, true, nil)
// found, (_, false, nil) not in the catalog, errCabysNoAnswer when the service
// does not answer, is busy or answers something unexpected.
func lookupCabysCode(code string) (CabysItem, bool, error) {
	req, err := http.NewRequest(http.MethodGet, cabysURLFor()+"?"+url.Values{"codigo": {code}}.Encode(), nil)
	if err != nil {
		return CabysItem{}, false, fmt.Errorf("%w: %v", errCabysNoAnswer, err)
	}
	req.Header.Set("Accept", "application/json")
	resp, err := cabysCheckHTTP.Do(req)
	if err != nil {
		return CabysItem{}, false, fmt.Errorf("%w: %v", errCabysNoAnswer, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return CabysItem{}, false, fmt.Errorf("%w: %v", errCabysNoAnswer, err)
	}
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return CabysItem{}, false, nil
	default:
		return CabysItem{}, false, fmt.Errorf("%w: HTTP %d", errCabysNoAnswer, resp.StatusCode)
	}
	items, err := ParseCabysAnswer(body)
	if err != nil {
		return CabysItem{}, false, fmt.Errorf("%w: %v", errCabysNoAnswer, err)
	}
	for _, item := range items {
		if item.Code == code {
			return item, true, nil
		}
	}
	return CabysItem{}, false, nil
}
