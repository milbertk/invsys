package blinvoicecustomer

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/milbertk/invsys/bussunessLedger/blinvoicecompany"
)

// Taxpayer search through Hacienda's public service (invsys #11).
//
//	https://api.hacienda.go.cr/fe/ae?identificacion=<9 to 12 digits>
//
// The answer has nombre, tipoIdentificacion, regimen {codigo, descripcion},
// situacion {moroso, omiso, estado, administracionTributaria} and actividades
// [{estado A|I, tipo P|S, codigo, descripcion}]. A taxpayer that does not
// exist answers HTTP 404 (or a JSON with "code": 404). Hacienda blocks an IP
// for some minutes after too many queries, so answers are kept in memory for
// 1 hour and the screen asks only when the user presses the button.
// HACIENDA_AE_URL changes the address (tests); no API key is needed.

// DefaultTaxpayerURL is Hacienda's public taxpayer service.
const DefaultTaxpayerURL = "https://api.hacienda.go.cr/fe/ae"

// TaxpayerActivity is one economic activity of the taxpayer.
type TaxpayerActivity struct {
	Code        string `json:"code"`
	Description string `json:"description"`
	Primary     bool   `json:"primary"` // tipo P
	Active      bool   `json:"active"`  // estado A
}

// TaxpayerResult is the answer of GET .../invoicing/taxpayers/{identification}.
type TaxpayerResult struct {
	Identification     string             `json:"identification"`
	Found              bool               `json:"found"`
	Name               string             `json:"name,omitempty"`
	IdentificationType string             `json:"identificationType,omitempty"` // 01..04 (from Hacienda or by length)
	Regime             string             `json:"regime,omitempty"`             // e.g. Régimen General
	Status             string             `json:"status,omitempty"`             // e.g. Inscrito
	Moroso             bool               `json:"moroso"`                       // has overdue debts
	Omiso              bool               `json:"omiso"`                        // missed tax returns
	TaxAdministration  string             `json:"taxAdministration,omitempty"`
	Activities         []TaxpayerActivity `json:"activities"`
	Cached             bool               `json:"cached"`
}

const (
	taxpayerTimeout    = 8 * time.Second
	taxpayerCacheTTL   = time.Hour
	taxpayerCacheLimit = 1000
)

type taxpayerCacheEntry struct {
	result  TaxpayerResult
	expires time.Time
}

var (
	taxpayerHTTP   = &http.Client{Timeout: taxpayerTimeout}
	taxpayerMu     sync.Mutex
	taxpayerCache  = map[string]taxpayerCacheEntry{}
	taxpayerNowFn  = time.Now
	taxpayerURLFor = func() string {
		if v := strings.TrimSpace(os.Getenv("HACIENDA_AE_URL")); v != "" {
			return v
		}
		return DefaultTaxpayerURL
	}
)

// taxpayerRaw: the fields Hacienda sends (codes may come as number or text).
type taxpayerRaw struct {
	Code               json.RawMessage `json:"code"`
	Nombre             string          `json:"nombre"`
	TipoIdentificacion json.RawMessage `json:"tipoIdentificacion"`
	Regimen            struct {
		Descripcion string `json:"descripcion"`
	} `json:"regimen"`
	Situacion struct {
		Moroso                   string `json:"moroso"`
		Omiso                    string `json:"omiso"`
		Estado                   string `json:"estado"`
		AdministracionTributaria string `json:"administracionTributaria"`
	} `json:"situacion"`
	Actividades []struct {
		Estado      string          `json:"estado"`
		Tipo        string          `json:"tipo"`
		Codigo      json.RawMessage `json:"codigo"`
		Descripcion string          `json:"descripcion"`
	} `json:"actividades"`
}

// rawText: "01", 1 or "1" -> the text without quotes.
func rawText(raw json.RawMessage) string {
	return strings.Trim(strings.TrimSpace(string(raw)), `"`)
}

// typeByLength: the ID type when Hacienda does not send it.
func typeByLength(identification string) string {
	switch len(identification) {
	case 9:
		return IDFisica
	case 10:
		if strings.HasPrefix(identification, "3") || strings.HasPrefix(identification, "2") || strings.HasPrefix(identification, "4") {
			return IDJuridica
		}
		return IDNite
	case 11, 12:
		return IDDimex
	}
	return ""
}

// yes: Hacienda writes "SI" / "NO" (sometimes "Sí").
func yes(value string) bool {
	v := strings.ToUpper(strings.TrimSpace(value))
	return v != "" && v != "NO"
}

// ParseTaxpayerAnswer reads Hacienda's answer (pure, tested). found is false
// when the JSON says the taxpayer does not exist.
func ParseTaxpayerAnswer(identification string, body []byte) (TaxpayerResult, error) {
	result := TaxpayerResult{Identification: identification, Activities: []TaxpayerActivity{}}
	var raw taxpayerRaw
	if err := json.Unmarshal(body, &raw); err != nil {
		return result, err
	}
	if rawText(raw.Code) == "404" || strings.TrimSpace(raw.Nombre) == "" {
		return result, nil
	}
	result.Found = true
	result.Name = cleanText(raw.Nombre)
	result.IdentificationType = padType(rawText(raw.TipoIdentificacion))
	if !IsRegistryType(result.IdentificationType) {
		result.IdentificationType = typeByLength(identification)
	}
	result.Regime = cleanText(raw.Regimen.Descripcion)
	result.Status = cleanText(raw.Situacion.Estado)
	result.Moroso = yes(raw.Situacion.Moroso)
	result.Omiso = yes(raw.Situacion.Omiso)
	result.TaxAdministration = cleanText(raw.Situacion.AdministracionTributaria)
	for _, a := range raw.Actividades {
		code := rawText(a.Codigo)
		if code == "" {
			continue
		}
		result.Activities = append(result.Activities, TaxpayerActivity{
			Code:        code,
			Description: cleanText(a.Descripcion),
			Primary:     strings.EqualFold(strings.TrimSpace(a.Tipo), "P"),
			Active:      strings.EqualFold(strings.TrimSpace(a.Estado), "A"),
		})
	}
	return result, nil
}

// normalizeTaxpayerID: 9 to 12 digits (dashes and spaces removed).
func normalizeTaxpayerID(value string) (string, error) {
	clean := strings.NewReplacer("-", "", " ", "", ".", "").Replace(strings.TrimSpace(value))
	if !digitsPattern.MatchString(clean) || len(clean) < 9 || len(clean) > 12 {
		return "", ErrTaxpayerQuery
	}
	return clean, nil
}

// LookupTaxpayer asks Hacienda for the name, situation and activities of a
// Costa Rica taxpayer (types 01 to 04). Only companies with electronic
// invoice can use it.
func LookupTaxpayer(companyID, identification string) (*TaxpayerResult, error) {
	mode, err := companyBillingMode(companyID)
	if err != nil {
		return nil, err
	}
	if mode != blinvoicecompany.BillingModeHacienda {
		return nil, ErrHaciendaOnly
	}
	return fetchTaxpayer(identification)
}

// fetchTaxpayer asks Hacienda (or the cache) for one ID (tested with a fake server).
func fetchTaxpayer(identification string) (*TaxpayerResult, error) {
	id, err := normalizeTaxpayerID(identification)
	if err != nil {
		return nil, err
	}

	now := taxpayerNowFn()
	taxpayerMu.Lock()
	if entry, ok := taxpayerCache[id]; ok && now.Before(entry.expires) {
		taxpayerMu.Unlock()
		cached := entry.result
		cached.Cached = true
		return &cached, nil
	}
	taxpayerMu.Unlock()

	req, err := http.NewRequest(http.MethodGet, taxpayerURLFor()+"?"+url.Values{"identificacion": {id}}.Encode(), nil)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrTaxpayerUnavailable, err)
	}
	req.Header.Set("Accept", "application/json")
	resp, err := taxpayerHTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrTaxpayerUnavailable, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrTaxpayerUnavailable, err)
	}

	var result TaxpayerResult
	switch {
	case resp.StatusCode == http.StatusTooManyRequests:
		return nil, ErrTaxpayerBusy
	case resp.StatusCode == http.StatusNotFound:
		result = TaxpayerResult{Identification: id, Activities: []TaxpayerActivity{}}
	case resp.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("%w: HTTP %d", ErrTaxpayerUnavailable, resp.StatusCode)
	default:
		result, err = ParseTaxpayerAnswer(id, body)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrTaxpayerUnavailable, err)
		}
	}

	taxpayerMu.Lock()
	if len(taxpayerCache) >= taxpayerCacheLimit {
		taxpayerCache = map[string]taxpayerCacheEntry{} // simple: start again
	}
	taxpayerCache[id] = taxpayerCacheEntry{result: result, expires: now.Add(taxpayerCacheTTL)}
	taxpayerMu.Unlock()
	return &result, nil
}
