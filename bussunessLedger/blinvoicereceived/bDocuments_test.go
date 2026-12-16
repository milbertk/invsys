package blinvoicereceived

import (
	"strings"
	"testing"
)

func TestParseDay(t *testing.T) {
	day, err := parseDay("2026-11-30", "dateFrom")
	if err != nil || day == nil || day.Format("2006-01-02 15:04 -0700") != "2026-11-30 00:00 -0600" {
		t.Fatalf("Costa Rica day: %v %v", day, err)
	}
	if day, err := parseDay("  ", "dateFrom"); day != nil || err != nil {
		t.Fatal("empty date = no filter")
	}
	for _, bad := range []string{"30/11/2026", "2026-13-01", "1999-01-01", "hoy"} {
		if _, err := parseDay(bad, "dateTo"); err == nil || !strings.Contains(err.Error(), "dateTo") {
			t.Fatalf("%q must fail: %v", bad, err)
		}
	}
}

func TestListQueryValidation(t *testing.T) {
	for _, q := range []ListQuery{
		{Status: "DONE"},
		{Hacienda: "MAYBE"},
		{Search: strings.Repeat("a", 101)},
		{DateFrom: "2026-12-01", DateTo: "2026-11-01"},
		{DateFrom: "01-12-2026"},
		{Page: 100001},
		{IssuerID: strings.Repeat("1", 21)},
	} {
		if _, err := BListReceivedDocuments("C1", q); err == nil || !strings.HasPrefix(err.Error(), "invalid") {
			t.Fatalf("%+v must be invalid: %v", q, err)
		}
	}
	if !pageSizes[25] || !pageSizes[50] || !pageSizes[100] || pageSizes[500] || DefaultPageSize != 50 {
		t.Fatal("page sizes 25 / 50 / 100, default 50")
	}
}
