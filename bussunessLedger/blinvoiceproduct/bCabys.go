package blinvoiceproduct

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// CABYS search through Hacienda's public service (invsys #10).
//
//	https://api.hacienda.go.cr/fe/cabys?q=<text>&top=<n>   (q: 3+ characters)
//	https://api.hacienda.go.cr/fe/cabys?codigo=<13 digits>
//
// The answer is a list, or an object with a "cabys" list; each item has
// codigo, descripcion, impuesto (%) and categorias. Both shapes are read.
// Hacienda blocks an IP for 10 minutes after too many queries, so answers are
// kept in memory for 1 hour and the screen asks only when the user searches.
// HACIENDA_CABYS_URL changes the address (tests); no API key is needed.

// DefaultCabysURL is Hacienda's public CABYS service.
const DefaultCabysURL = "https://api.hacienda.go.cr/fe/cabys"

// CabysItem is one CABYS code for the screens.
type CabysItem struct {
	Code        string   `json:"code"`
	Description string   `json:"description"`
	TaxRate     float64  `json:"taxRate"`     // VAT % of the code
	IvaRateCode string   `json:"ivaRateCode"` // suggested CodigoTarifaIVA ("" when the user must choose, e.g. 0%)
	IsService   bool     `json:"isService"`   // CABYS sections 5 to 9 are services
	Categories  []string `json:"categories,omitempty"`
}

// CabysResult is the answer of GET .../invoicing/cabys.
type CabysResult struct {
	Query  string      `json:"query"`
	Count  int         `json:"count"`
	Items  []CabysItem `json:"items"`
	Cached bool        `json:"cached"`
}

var cabysCodePattern = regexp.MustCompile(`^[0-9]{13}$`)

const (
	cabysTimeout    = 8 * time.Second
	cabysCacheTTL   = time.Hour
	cabysCacheLimit = 500
	cabysDefaultTop = 20
	cabysMaxTop     = 50
)

type cabysCacheEntry struct {
	items   []CabysItem
	expires time.Time
}

var (
	cabysHTTP   = &http.Client{Timeout: cabysTimeout}
	cabysMu     sync.Mutex
	cabysCache  = map[string]cabysCacheEntry{}
	cabysNowFn  = time.Now
	cabysURLFor = func() string {
		if v := strings.TrimSpace(os.Getenv("HACIENDA_CABYS_URL")); v != "" {
			return v
		}
		return DefaultCabysURL
	}
)

// cabysRaw: the fields Hacienda sends (impuesto may come as number or text).
type cabysRaw struct {
	Codigo      string          `json:"codigo"`
	Descripcion string          `json:"descripcion"`
	Impuesto    json.RawMessage `json:"impuesto"`
	Categorias  []string        `json:"categorias"`
}

// ParseCabysAnswer reads Hacienda's answer in either shape (pure, tested).
func ParseCabysAnswer(body []byte) ([]CabysItem, error) {
	var list []cabysRaw
	trimmed := strings.TrimSpace(string(body))
	switch {
	case strings.HasPrefix(trimmed, "["):
		if err := json.Unmarshal(body, &list); err != nil {
			return nil, err
		}
	case strings.HasPrefix(trimmed, "{"):
		var wrapper struct {
			Cabys []cabysRaw `json:"cabys"`
		}
		if err := json.Unmarshal(body, &wrapper); err != nil {
			return nil, err
		}
		list = wrapper.Cabys
	default:
		return nil, errors.New("unexpected CABYS answer")
	}

	items := make([]CabysItem, 0, len(list))
	for _, raw := range list {
		code := strings.TrimSpace(raw.Codigo)
		if !cabysCodePattern.MatchString(code) {
			continue
		}
		rate := parseRate(raw.Impuesto)
		items = append(items, CabysItem{
			Code:        code,
			Description: strings.TrimSpace(raw.Descripcion),
			TaxRate:     rate,
			IvaRateCode: IvaCodeForRate(rate),
			IsService:   code[0] >= '5',
			Categories:  raw.Categorias,
		})
	}
	return items, nil
}

// parseRate accepts 13, 13.0, "13" or "13%".
func parseRate(raw json.RawMessage) float64 {
	text := strings.Trim(strings.TrimSpace(string(raw)), `"%`)
	text = strings.TrimSuffix(strings.TrimSpace(text), "%")
	text = strings.ReplaceAll(text, ",", ".")
	rate, err := strconv.ParseFloat(strings.TrimSpace(text), 64)
	if err != nil || rate < 0 || rate > 100 {
		return 0
	}
	return rate
}

// normalizeCabysQuery: 13 digits = code lookup; otherwise 3 to 100 characters.
func normalizeCabysQuery(query string) (text string, isCode bool, err error) {
	text = strings.Join(strings.Fields(query), " ")
	if cabysCodePattern.MatchString(text) {
		return text, true, nil
	}
	if n := utf8.RuneCountInString(text); n < 3 || n > 100 || hasControlChars(text) {
		return "", false, ErrCabysQuery
	}
	return text, false, nil
}

// SearchCabys searches Hacienda's CABYS catalog by text or 13-digit code.
func SearchCabys(query string, top int) (*CabysResult, error) {
	text, isCode, err := normalizeCabysQuery(query)
	if err != nil {
		return nil, err
	}
	if top <= 0 {
		top = cabysDefaultTop
	}
	if top > cabysMaxTop {
		top = cabysMaxTop
	}

	cacheKey := strings.ToLower(text) + "|" + strconv.Itoa(top)
	now := cabysNowFn()
	cabysMu.Lock()
	if entry, ok := cabysCache[cacheKey]; ok && now.Before(entry.expires) {
		cabysMu.Unlock()
		return &CabysResult{Query: text, Count: len(entry.items), Items: entry.items, Cached: true}, nil
	}
	cabysMu.Unlock()

	params := url.Values{}
	if isCode {
		params.Set("codigo", text)
	} else {
		params.Set("q", text)
		params.Set("top", strconv.Itoa(top))
	}
	req, err := http.NewRequest(http.MethodGet, cabysURLFor()+"?"+params.Encode(), nil)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrCabysUnavailable, err)
	}
	req.Header.Set("Accept", "application/json")
	resp, err := cabysHTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrCabysUnavailable, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrCabysUnavailable, err)
	}

	var items []CabysItem
	switch {
	case resp.StatusCode == http.StatusTooManyRequests:
		return nil, ErrCabysBusy
	case resp.StatusCode == http.StatusNotFound:
		items = []CabysItem{} // no code / nothing found
	case resp.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("%w: HTTP %d", ErrCabysUnavailable, resp.StatusCode)
	default:
		items, err = ParseCabysAnswer(body)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrCabysUnavailable, err)
		}
	}
	if len(items) > top {
		items = items[:top]
	}

	cabysMu.Lock()
	if len(cabysCache) >= cabysCacheLimit {
		cabysCache = map[string]cabysCacheEntry{} // simple: start again
	}
	cabysCache[cacheKey] = cabysCacheEntry{items: items, expires: now.Add(cabysCacheTTL)}
	cabysMu.Unlock()
	return &CabysResult{Query: text, Count: len(items), Items: items}, nil
}
