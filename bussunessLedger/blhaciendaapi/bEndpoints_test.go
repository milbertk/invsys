package blhaciendaapi

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDefaultConfigIsValid(t *testing.T) {
	c := DefaultConfig()
	if err := Validate(&c); err != nil {
		t.Fatalf("defaults must be valid: %v", err)
	}
	if !strings.Contains(c.Sandbox.ReceptionURL, "api-sandbox.") || c.Sandbox.ClientID != "api-stag" {
		t.Fatalf("bad sandbox defaults: %+v", c.Sandbox)
	}
	if c.Production.ClientID != "api-prod" || !strings.Contains(c.Production.TokenURL, "/realms/rut/") {
		t.Fatalf("bad production defaults: %+v", c.Production)
	}
}

func TestShippedFileEqualsDefaults(t *testing.T) {
	// The hacienda_endpoints.json in the repo must keep the official addresses.
	config, source, err := LoadFile(filepath.Join("..", "..", DefaultFile))
	if err != nil {
		t.Fatalf("shipped file: %v", err)
	}
	if source.Defaults {
		t.Fatal("the repo must ship hacienda_endpoints.json")
	}
	d := DefaultConfig()
	if config.Sandbox != d.Sandbox || config.Production != d.Production {
		t.Fatalf("shipped file differs from DefaultConfig:\n%+v\n%+v", config, d)
	}
}

func TestMissingFileUsesDefaults(t *testing.T) {
	config, source, err := LoadFile(filepath.Join(t.TempDir(), "none.json"))
	if err != nil || !source.Defaults {
		t.Fatalf("missing file must use defaults: %v %+v", err, source)
	}
	if config.Production.ClientID != "api-prod" {
		t.Fatal("defaults not returned")
	}
}

func TestParseErrors(t *testing.T) {
	good := `{"sandbox":{"tokenUrl":"https://idp.x/rut-stag/token","clientId":"api-stag","receptionUrl":"https://api-sandbox.x/recepcion/v1"},
	          "production":{"tokenUrl":"https://idp.x/rut/token","clientId":"api-prod","receptionUrl":"https://api.x/recepcion/v1/"}}`
	config, err := Parse([]byte(good))
	if err != nil {
		t.Fatalf("good file: %v", err)
	}
	if config.Sandbox.ReceptionURL != "https://api-sandbox.x/recepcion/v1/" {
		t.Fatalf("receptionUrl must end with /: %q", config.Sandbox.ReceptionURL)
	}

	cases := map[string]string{
		"not json":            `{`,
		"typo key":            strings.Replace(good, `"tokenUrl"`, `"tokenUri"`, 1),
		"http":                strings.Replace(good, "https://idp.x/rut/token", "http://idp.x/rut/token", 1),
		"empty client":        strings.Replace(good, `"api-prod"`, `""`, 1),
		"prod points to stag": strings.Replace(good, "https://api.x/recepcion/v1/", "https://api-sandbox.x/recepcion/v1/", 1),
		"same client":         strings.Replace(good, `"api-stag"`, `"api-prod"`, 1),
		"no host":             strings.Replace(good, "https://idp.x/rut-stag/token", "https:///token", 1),
	}
	for name, body := range cases {
		if _, err := Parse([]byte(body)); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestForEnvironment(t *testing.T) {
	c := DefaultConfig()
	if e, err := c.For("sandbox"); err != nil || e.ClientID != "api-stag" {
		t.Fatalf("sandbox: %v %+v", err, e)
	}
	if e, err := c.For(" PRODUCTION "); err != nil || e.ClientID != "api-prod" {
		t.Fatalf("production: %v %+v", err, e)
	}
	if _, err := c.For("TEST"); err == nil {
		t.Fatal("TEST is not an environment of the backend")
	}
}

func TestFilePathEnv(t *testing.T) {
	t.Setenv(FileEnvVar, "")
	if FilePath() != DefaultFile {
		t.Fatal("default path")
	}
	p := filepath.Join(t.TempDir(), "h.json")
	t.Setenv(FileEnvVar, p)
	if FilePath() != p {
		t.Fatal("env path")
	}
	_ = os.WriteFile(p, []byte(`{}`), 0o600)
	if _, _, err := LoadFile(p); err == nil {
		t.Fatal("an empty config must fail")
	}
}
