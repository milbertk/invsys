package blinvoiceissued

import (
	"testing"

	"github.com/milbertk/invsys/dataBasesLedger/invoiceissued"
)

// Filters of the "Issued documents" window (invsys #22).
func TestBuildFilter(t *testing.T) {
	f, page, size, err := buildFilter(ListQuery{Kinds: "invoice, annulment", Category: "sale", CustomerID: "12",
		Number: "001-00001 01", Hacienda: "not_sent", DateFrom: "2026-12-01", DateTo: "2026-12-31", Page: 3, PageSize: 25})
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Kinds) != 2 || f.Kinds[1] != "ANNULMENT" || f.Category != "SALE" || *f.CustomerID != 12 || f.Number != "0010000101" || f.Hacienda != "NOT_SENT" {
		t.Errorf("filter = %+v", f)
	}
	if page != 3 || size != 25 || f.Offset != 50 || f.Limit != 25 {
		t.Errorf("page %d size %d offset %d", page, size, f.Offset)
	}
	if f.From.Format("2006-01-02T15:04:05-07:00") != "2026-12-01T00:00:00-06:00" || f.To.Format("2006-01-02") != "2027-01-01" {
		t.Errorf("dates %v %v", f.From, f.To)
	}
	if _, _, size, _ := buildFilter(ListQuery{PageSize: 100}); size != 50 {
		t.Errorf("page size 100 must become 50, got %d", size)
	}
	for _, bad := range []ListQuery{{Kinds: "X"}, {Category: "OTHER"}, {Hacienda: "LOST"}, {CustomerID: "a"},
		{DateFrom: "2026-13-01"}, {DateFrom: "2026-12-02", DateTo: "2026-12-01"}} {
		if _, _, _, err := buildFilter(bad); err == nil {
			t.Errorf("%+v must fail", bad)
		}
	}
}

// invsys #43: the Origin filter of Issued documents and the other systems.
func TestParseOriginAndChannel(t *testing.T) {
	cases := []struct{ in, channel, source string }{
		{"", "", ""}, {"form", "FORM", ""}, {"POS", "POS", ""}, {" voice ", "VOICE", ""},
		{"IMPORT", "IMPORT", ""}, {"EXTERNAL", "EXTERNAL", ""}, {"service_hub", "EXTERNAL", "SERVICE_HUB"},
	}
	for _, c := range cases {
		channel, source, err := ParseOrigin(c.in)
		if err != nil || channel != c.channel || source != c.source {
			t.Fatalf("%q: %q %q %v", c.in, channel, source, err)
		}
	}
	for _, bad := range []string{"INVSYS", "A", "with space", "9X"} {
		if _, _, err := ParseOrigin(bad); err == nil {
			t.Fatalf("%q accepted", bad)
		}
	}
	f, _, _, err := buildFilter(ListQuery{Origin: "RESTAURANT"})
	if err != nil || f.Channel != "EXTERNAL" || f.Source != "RESTAURANT" {
		t.Fatalf("filter: %+v %v", f, err)
	}
	if !FromOtherSystem("service_hub") || FromOtherSystem("") || FromOtherSystem("INVSYS") || FromOtherSystem("IMPORT") {
		t.Fatal("FromOtherSystem")
	}
	channels := map[[2]string]string{
		{"", ""}: "FORM", {"INVSYS", "POS"}: "POS", {"INVSYS", "VOICE"}: "VOICE", {"INVSYS", "X"}: "FORM",
		{"IMPORT", ""}: "IMPORT", {"IMPORT", "POS"}: "IMPORT", {"SERVICE_HUB", ""}: "EXTERNAL", {"SERVICE_HUB", "POS"}: "EXTERNAL",
	}
	for in, want := range channels {
		if got := invoiceissued.ChannelOf(in[0], in[1]); got != want {
			t.Fatalf("ChannelOf%v = %q, want %q", in, got, want)
		}
	}
}
