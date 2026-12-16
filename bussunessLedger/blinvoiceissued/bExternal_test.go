package blinvoiceissued

import (
	"strings"
	"testing"
)

// invsys #29: source + externalId of a document from another system.
func TestNormalizeSource(t *testing.T) {
	ok := map[[2]string][2]string{
		{"", ""}:                          {"INVSYS", ""},
		{" service_hub ", " ORDER-1 "}:    {"SERVICE_HUB", "ORDER-1"},
		{"API", "a/b c#1"}:                {"API", "a/b c#1"},
		{"ALEPHTELOS", ""}:                {"ALEPHTELOS", ""},
		{"api", strings.Repeat("x", 100)}: {"API", strings.Repeat("x", 100)},
	}
	for in, want := range ok {
		source, external, err := normalizeSource(in[0], in[1])
		if err != nil || source != want[0] || external != want[1] {
			t.Errorf("%q: got %q %q %v, want %v", in, source, external, err, want)
		}
	}
	bad := map[[2]string]string{
		{"", "ORDER-1"}:                   "needs the source",
		{"INVSYS", "ORDER-1"}:             "needs the source",
		{"A", ""}:                         "source",
		{"1API", ""}:                      "source",
		{"SERVICE-HUB", ""}:               "source",
		{"API", strings.Repeat("x", 101)}: "externalId",
		{"API", "bad\nid"}:                "externalId",
	}
	for in, want := range bad {
		if _, _, err := normalizeSource(in[0], in[1]); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: want an error with %q, got %v", in, want, err)
		}
	}
}
