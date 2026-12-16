package blinvoiceproduct

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/milbertk/invsys/dataBasesLedger/invoiceproduct"
)

// CABYS check of the lines (invsys #29): cache, Hacienda lookups, service down.

func TestIsServiceCabys(t *testing.T) {
	cases := map[string]bool{
		"0111100000000": false, "4999999999999": false, "2111100000000": false,
		"5000000000000": true, "8312100000000": true, "9999999999999": true, "": false,
	}
	for code, want := range cases {
		if got := IsServiceCabys(code); got != want {
			t.Errorf("%q: got %v, want %v", code, got, want)
		}
	}
}

func withCabysFakes(t *testing.T, known map[string]invoiceproduct.CabysCodeS,
	lookup func(string) (CabysItem, bool, error)) (asked *[]string, saved *[]invoiceproduct.CabysCodeS) {
	t.Helper()
	oldLoad, oldSave, oldLookup, oldNow := cabysLoadFn, cabysSaveFn, cabysLookupFn, cabysNowFn
	t.Cleanup(func() {
		cabysLoadFn, cabysSaveFn, cabysLookupFn, cabysNowFn = oldLoad, oldSave, oldLookup, oldNow
		cabysPausedUntil = time.Time{}
	})
	cabysPausedUntil = time.Time{}
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	cabysNowFn = func() time.Time { return now }
	cabysLoadFn = func(codes []string) (map[string]invoiceproduct.CabysCodeS, error) { return known, nil }
	var a []string
	var s []invoiceproduct.CabysCodeS
	cabysLookupFn = func(code string) (CabysItem, bool, error) {
		a = append(a, code)
		return lookup(code)
	}
	cabysSaveFn = func(row *invoiceproduct.CabysCodeS) error { s = append(s, *row); return nil }
	return &a, &s
}

func rate(v float64) *float64 { return &v }

func TestCheckCabysCodes(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	known := map[string]invoiceproduct.CabysCodeS{
		"1111111111111": {CabysCode: "1111111111111", Found: true, TaxRate: rate(13), CheckedAt: now.Add(-24 * time.Hour)},     // fresh
		"2222222222222": {CabysCode: "2222222222222", Found: false, CheckedAt: now.Add(-2 * time.Hour)},                        // fresh not found
		"3333333333333": {CabysCode: "3333333333333", Found: true, TaxRate: rate(4), CheckedAt: now.Add(-40 * 24 * time.Hour)}, // old
		"4444444444444": {CabysCode: "4444444444444", Found: false, CheckedAt: now.Add(-48 * time.Hour)},                       // old not found
	}
	asked, saved := withCabysFakes(t, known, func(code string) (CabysItem, bool, error) {
		switch code {
		case "3333333333333":
			return CabysItem{Code: code, TaxRate: 13, Description: "updated"}, true, nil
		case "5555555555555":
			return CabysItem{Code: code, TaxRate: 13, Description: "a service"}, true, nil
		}
		return CabysItem{}, false, nil
	})
	got, err := CheckCabysCodes([]string{"1111111111111", "2222222222222", "3333333333333", "4444444444444",
		"5555555555555", "6666666666666", "1111111111111", "bad"})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"1111111111111": CabysFound, "2222222222222": CabysNotFound, "3333333333333": CabysFound,
		"4444444444444": CabysNotFound, "5555555555555": CabysFound, "6666666666666": CabysNotFound,
	}
	if len(got) != len(want) {
		t.Fatalf("got %d codes, want %d: %v", len(got), len(want), got)
	}
	for code, status := range want {
		if got[code].Status != status {
			t.Errorf("%s: got %s, want %s", code, got[code].Status, status)
		}
	}
	if got["3333333333333"].TaxRate == nil || *got["3333333333333"].TaxRate != 13 {
		t.Errorf("an old code must take the new rate: %+v", got["3333333333333"])
	}
	if len(*asked) != 4 || len(*saved) != 4 { // 3, 4, 5, 6 (1 and 2 are fresh)
		t.Errorf("asked %v, saved %d", *asked, len(*saved))
	}
}

func TestCheckCabysCodesServiceDown(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	known := map[string]invoiceproduct.CabysCodeS{
		"3333333333333": {CabysCode: "3333333333333", Found: true, TaxRate: rate(4), CheckedAt: now.Add(-40 * 24 * time.Hour)},
		"4444444444444": {CabysCode: "4444444444444", Found: false, CheckedAt: now.Add(-48 * time.Hour)},
	}
	asked, saved := withCabysFakes(t, known, func(code string) (CabysItem, bool, error) {
		return CabysItem{}, false, errCabysNoAnswer
	})
	got, err := CheckCabysCodes([]string{"3333333333333", "4444444444444", "5555555555555"})
	if err != nil {
		t.Fatal(err)
	}
	// Down: an old found code is still used; an old "not found" and a new code are UNVERIFIED (no stop).
	if got["3333333333333"].Status != CabysFound || got["3333333333333"].TaxRate == nil || *got["3333333333333"].TaxRate != 4 {
		t.Errorf("old found code: %+v", got["3333333333333"])
	}
	if got["4444444444444"].Status != CabysUnverified || got["5555555555555"].Status != CabysUnverified {
		t.Errorf("got %+v", got)
	}
	if len(*asked) != 1 || len(*saved) != 0 { // asks once, then stops
		t.Errorf("asked %v, saved %v", *asked, *saved)
	}
	// The next document does not ask during the pause (a slow service never makes every sale wait).
	got, _ = CheckCabysCodes([]string{"5555555555555"})
	if got["5555555555555"].Status != CabysUnverified || len(*asked) != 1 {
		t.Errorf("during the pause: %+v, asked %v", got, *asked)
	}
	// After the pause it asks again.
	cabysNowFn = func() time.Time { return now.Add(cabysDefaultPause + time.Second) }
	_, _ = CheckCabysCodes([]string{"5555555555555"})
	if len(*asked) != 2 {
		t.Errorf("after the pause it must ask again: %v", *asked)
	}
}

func TestCabysPauseSetting(t *testing.T) {
	t.Setenv("HACIENDA_CABYS_PAUSE_SECONDS", "")
	if cabysPause() != cabysDefaultPause {
		t.Error("default pause")
	}
	t.Setenv("HACIENDA_CABYS_PAUSE_SECONDS", "2")
	if cabysPause() != 2*time.Second {
		t.Error("2 seconds")
	}
	t.Setenv("HACIENDA_CABYS_PAUSE_SECONDS", "abc")
	if cabysPause() != cabysDefaultPause {
		t.Error("a wrong value keeps the default")
	}
}

func TestCheckCabysCodesLookupLimit(t *testing.T) {
	asked, _ := withCabysFakes(t, map[string]invoiceproduct.CabysCodeS{}, func(code string) (CabysItem, bool, error) {
		return CabysItem{Code: code, TaxRate: 13}, true, nil
	})
	codes := make([]string, 0, cabysMaxLookups+5)
	for i := 0; i < cabysMaxLookups+5; i++ {
		codes = append(codes, "10000000000"+string(rune('0'+i/10))+string(rune('0'+i%10)))
	}
	got, err := CheckCabysCodes(codes)
	if err != nil {
		t.Fatal(err)
	}
	unverified := 0
	for _, c := range got {
		if c.Status == CabysUnverified {
			unverified++
		}
	}
	if len(*asked) != cabysMaxLookups || unverified != 5 {
		t.Errorf("asked %d, unverified %d", len(*asked), unverified)
	}
}

func TestCheckCabysCodesDatabaseError(t *testing.T) {
	withCabysFakes(t, nil, nil)
	cabysLoadFn = func([]string) (map[string]invoiceproduct.CabysCodeS, error) { return nil, errors.New("db down") }
	if _, err := CheckCabysCodes([]string{"1111111111111"}); err == nil {
		t.Fatal("a database error must stop the document")
	}
}

func TestLookupCabysCode(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("codigo") {
		case "8312100000000":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[{"codigo":"8312100000000","descripcion":"Servicios de consultoría","impuesto":13}]`))
		case "1111111111111":
			_, _ = w.Write([]byte(`[{"codigo":"1111111111112","descripcion":"another","impuesto":13}]`))
		case "2222222222222":
			w.WriteHeader(http.StatusNotFound)
		case "3333333333333":
			w.WriteHeader(http.StatusTooManyRequests)
		default:
			_, _ = w.Write([]byte(`not json`))
		}
	}))
	defer server.Close()
	t.Setenv("HACIENDA_CABYS_URL", server.URL)

	item, found, err := lookupCabysCode("8312100000000")
	if err != nil || !found || item.TaxRate != 13 || !item.IsService {
		t.Errorf("found: %+v %v %v", item, found, err)
	}
	if _, found, err := lookupCabysCode("1111111111111"); err != nil || found {
		t.Errorf("another code in the answer is not this code: %v %v", found, err)
	}
	if _, found, err := lookupCabysCode("2222222222222"); err != nil || found {
		t.Errorf("404 = not in the catalog: %v %v", found, err)
	}
	if _, _, err := lookupCabysCode("3333333333333"); !errors.Is(err, errCabysNoAnswer) {
		t.Errorf("429 = no answer: %v", err)
	}
	if _, _, err := lookupCabysCode("4444444444444"); !errors.Is(err, errCabysNoAnswer) {
		t.Errorf("bad answer = no answer: %v", err)
	}
}
