package blinvoicecompany

import "testing"

func TestNormalizeFiscal(t *testing.T) {
	p := func(v float64) *float64 { return &v }
	y := func(v int) *int { return &v }
	if percent, year, err := normalizeFiscal(FiscalSettingsInput{}); err != nil || percent != nil || year != nil {
		t.Errorf("empty: %v %v %v", percent, year, err)
	}
	percent, year, err := normalizeFiscal(FiscalSettingsInput{ProportionalityPercent: p(83.123456), ProportionalityYear: y(2026)})
	if err != nil || *percent != "83.12346" || *year != 2026 {
		t.Errorf("83.123456: %v %v %v", percent, year, err)
	}
	for _, bad := range []FiscalSettingsInput{
		{ProportionalityPercent: p(-1), ProportionalityYear: y(2026)},
		{ProportionalityPercent: p(100.1), ProportionalityYear: y(2026)},
		{ProportionalityPercent: p(50)},
		{ProportionalityPercent: p(50), ProportionalityYear: y(2018)},
	} {
		if _, _, err := normalizeFiscal(bad); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
}
