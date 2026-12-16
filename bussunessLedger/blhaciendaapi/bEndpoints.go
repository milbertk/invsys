package blhaciendaapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync"
)

// Hacienda API addresses (invsys #7, 2026-11-23).
//
// The addresses invsys uses to talk to Hacienda live in a FILE, not in the
// code: hacienda_endpoints.json in the invsys folder (another path with the
// HACIENDA_ENDPOINTS_FILE environment variable). When Hacienda changes an
// address, edit the file and restart invsys; no new build is needed.
//
// The file has the two environments. Each COMPANY chooses its environment in
// "Company configuration" (SANDBOX = Hacienda tests, PRODUCTION = real
// invoices), so going live = change that company to PRODUCTION with its
// production ATV user/password and production .p12 key. The file only
// changes if Hacienda changes its addresses.
//
// Without the file invsys uses the official addresses below (DefaultConfig).
// A file that exists but is wrong stops invsys at startup (blhealth).
//
// Used later by the token login and by sending documents to Hacienda.

// Environments of a company (same values as tbl_inv_hacienda_config.environment).
const (
	EnvironmentSandbox    = "SANDBOX"
	EnvironmentProduction = "PRODUCTION"
)

// DefaultFile is the file name looked for in the folder where invsys runs.
const DefaultFile = "hacienda_endpoints.json"

// FileEnvVar overrides the path of the file.
const FileEnvVar = "HACIENDA_ENDPOINTS_FILE"

// Endpoints are the addresses of ONE Hacienda environment.
type Endpoints struct {
	// TokenURL: login (OpenID Connect token) with the ATV API user and password.
	TokenURL string `json:"tokenUrl"`
	// ClientID: api-stag (tests) or api-prod (production).
	ClientID string `json:"clientId"`
	// ReceptionURL: base of the reception API (send documents, ask their status).
	ReceptionURL string `json:"receptionUrl"`
}

// Config is the content of hacienda_endpoints.json.
type Config struct {
	Comment    string    `json:"_comment,omitempty"`
	Sandbox    Endpoints `json:"sandbox"`
	Production Endpoints `json:"production"`
}

// DefaultConfig returns the official addresses (checked 2026-11-23).
// Note: in 2026 the sandbox reception moved to its own host
// (api-sandbox.comprobanteselectronicos.go.cr); the old
// api.comprobanteselectronicos.go.cr/recepcion-sandbox/v1 address fails.
// This is exactly why the addresses are in a file.
func DefaultConfig() Config {
	return Config{
		Sandbox: Endpoints{
			TokenURL:     "https://idp.comprobanteselectronicos.go.cr/auth/realms/rut-stag/protocol/openid-connect/token",
			ClientID:     "api-stag",
			ReceptionURL: "https://api-sandbox.comprobanteselectronicos.go.cr/recepcion/v1/",
		},
		Production: Endpoints{
			TokenURL:     "https://idp.comprobanteselectronicos.go.cr/auth/realms/rut/protocol/openid-connect/token",
			ClientID:     "api-prod",
			ReceptionURL: "https://api.comprobanteselectronicos.go.cr/recepcion/v1/",
		},
	}
}

// FilePath returns the path of the file (HACIENDA_ENDPOINTS_FILE or the default).
func FilePath() string {
	if path := strings.TrimSpace(os.Getenv(FileEnvVar)); path != "" {
		return path
	}
	return DefaultFile
}

// Source tells where the addresses came from (for the startup log).
type Source struct {
	Path     string // file read, or "" when the built-in addresses are used
	Defaults bool   // true = no file, official addresses
}

func (s Source) String() string {
	if s.Defaults {
		return "built-in official addresses (no " + FilePath() + ")"
	}
	return "file " + s.Path
}

// LoadFile reads and checks the file. A missing file is NOT an error: the
// official addresses are returned (Source.Defaults = true).
func LoadFile(path string) (Config, Source, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return DefaultConfig(), Source{Defaults: true}, nil
		}
		return Config{}, Source{Path: path}, fmt.Errorf("can not read %s: %w", path, err)
	}
	config, err := Parse(data)
	if err != nil {
		return Config{}, Source{Path: path}, fmt.Errorf("%s: %w", path, err)
	}
	return config, Source{Path: path}, nil
}

// Parse decodes and validates the JSON (pure, tested). Unknown keys are
// refused so a typo ("tokenUri") is not silently ignored.
func Parse(data []byte) (Config, error) {
	var config Config
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&config); err != nil {
		return Config{}, fmt.Errorf("invalid JSON: %w", err)
	}
	if err := Validate(&config); err != nil {
		return Config{}, err
	}
	return config, nil
}

// Validate cleans and checks both environments (pure, tested).
func Validate(config *Config) error {
	if err := validateEndpoints("sandbox", &config.Sandbox); err != nil {
		return err
	}
	if err := validateEndpoints("production", &config.Production); err != nil {
		return err
	}
	// Safety: a production block that points to a test address (or the
	// other way round) would send real invoices to the wrong place.
	for _, value := range []string{config.Production.TokenURL, config.Production.ClientID, config.Production.ReceptionURL} {
		v := strings.ToLower(value)
		if strings.Contains(v, "stag") || strings.Contains(v, "sandbox") {
			return fmt.Errorf("production points to a TEST address (%s): use the production addresses", value)
		}
	}
	if strings.EqualFold(config.Sandbox.ClientID, config.Production.ClientID) {
		return errors.New("sandbox and production use the same clientId: tests use api-stag, production api-prod")
	}
	return nil
}

func validateEndpoints(name string, e *Endpoints) error {
	e.TokenURL = strings.TrimSpace(e.TokenURL)
	e.ClientID = strings.TrimSpace(e.ClientID)
	e.ReceptionURL = strings.TrimSpace(e.ReceptionURL)
	if err := checkURL(name+".tokenUrl", e.TokenURL); err != nil {
		return err
	}
	if e.ClientID == "" || strings.ContainsAny(e.ClientID, " \t/") {
		return fmt.Errorf("%s.clientId is required, without spaces (e.g. api-stag)", name)
	}
	if err := checkURL(name+".receptionUrl", e.ReceptionURL); err != nil {
		return err
	}
	// One form for later: the base always ends with "/".
	if !strings.HasSuffix(e.ReceptionURL, "/") {
		e.ReceptionURL += "/"
	}
	return nil
}

func checkURL(field, value string) error {
	if value == "" {
		return fmt.Errorf("%s is required", field)
	}
	u, err := url.Parse(value)
	if err != nil || u.Host == "" {
		return fmt.Errorf("%s is not a valid address: %q", field, value)
	}
	if u.Scheme != "https" {
		return fmt.Errorf("%s must use https: %q", field, value)
	}
	return nil
}

var (
	loadOnce   sync.Once
	loaded     Config
	loadedFrom Source
	loadErr    error
)

// Current returns the addresses used by this running invsys (read once;
// restart invsys after editing the file).
func Current() (Config, Source, error) {
	loadOnce.Do(func() {
		loaded, loadedFrom, loadErr = LoadFile(FilePath())
	})
	return loaded, loadedFrom, loadErr
}

// For returns the addresses of a company environment (SANDBOX | PRODUCTION).
func For(environment string) (Endpoints, error) {
	config, _, err := Current()
	if err != nil {
		return Endpoints{}, err
	}
	return config.For(environment)
}

// For returns the addresses of one environment of this config.
func (c Config) For(environment string) (Endpoints, error) {
	switch strings.ToUpper(strings.TrimSpace(environment)) {
	case EnvironmentSandbox:
		return c.Sandbox, nil
	case EnvironmentProduction:
		return c.Production, nil
	default:
		return Endpoints{}, fmt.Errorf("invalid environment %q: use SANDBOX or PRODUCTION", environment)
	}
}
