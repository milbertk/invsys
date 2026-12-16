package blinvoiceissued

import "testing"

// 2026-12-12: the advanced search of the reference document.
func TestReferenceFilter(t *testing.T) {
	f, err := referenceFilter(ReferenceQuery{Types: "01,04", Search: "ana"})
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Types) != 2 || f.Search != "ana" || f.Limit != 20 || f.From != nil || f.To != nil {
		t.Errorf("quick search must stay the same: %+v", f)
	}

	f, err = referenceFilter(ReferenceQuery{Types: "01", Number: "001-00001 01", Customer: " Milbert ",
		DateFrom: "2026-12-01", DateTo: "2026-12-31"})
	if err != nil {
		t.Fatal(err)
	}
	if f.Number != "0010000101" || f.Customer != "Milbert" || f.Limit != 50 {
		t.Errorf("filter = %+v", f)
	}
	if f.From.Format("2006-01-02T15:04:05-07:00") != "2026-12-01T00:00:00-06:00" || f.To.Format("2006-01-02") != "2027-01-01" {
		t.Errorf("dates %v %v", f.From, f.To)
	}

	for _, bad := range []ReferenceQuery{{Types: "XX"}, {DateFrom: "2026-13-01"}, {DateFrom: "2026-12-02", DateTo: "2026-12-01"},
		{Number: "123456789012345678901234567890123456789012345678901"}} {
		if _, err := referenceFilter(bad); err == nil {
			t.Errorf("%+v must fail", bad)
		}
	}
}
