package blinvoicevoice

import (
	"testing"
	"time"
)

func intp(v int) *int { return &v }

func TestDayOfCostaRica(t *testing.T) {
	// 2026-12-08 03:00 UTC is still the 7th in Costa Rica (UTC-6).
	now := time.Date(2026, 12, 8, 3, 0, 0, 0, time.UTC)
	if got := dayOf(now); got != "2026-12-07" {
		t.Fatalf("dayOf = %s, want 2026-12-07", got)
	}
	now = time.Date(2026, 12, 8, 6, 0, 0, 0, time.UTC)
	if got := dayOf(now); got != "2026-12-08" {
		t.Fatalf("dayOf = %s, want 2026-12-08", got)
	}
}

func TestUsageView(t *testing.T) {
	v := usageView("2026-12-07", "ELE_BASIC", 12, intp(40))
	if v.Limit == nil || *v.Limit != 40 || v.Remaining == nil || *v.Remaining != 28 || !v.Included {
		t.Fatalf("unexpected view %+v", v)
	}
	v = usageView("2026-12-07", "ELE_BASIC", 45, intp(40))
	if *v.Remaining != 0 {
		t.Fatalf("remaining must not be negative: %d", *v.Remaining)
	}
	v = usageView("2026-12-07", "SIM_POSTPAID", 3, nil)
	if v.Limit != nil || v.Remaining != nil || !v.Included {
		t.Fatalf("no limit expected: %+v", v)
	}
	v = usageView("2026-12-07", "X", 0, intp(0))
	if v.Included {
		t.Fatal("a limit of 0 means not included")
	}
}

func TestPlanEnded(t *testing.T) {
	now := time.Date(2026, 12, 7, 20, 0, 0, 0, time.UTC) // 14:00 in Costa Rica
	end := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	if planEnded(&end, now) {
		t.Fatal("a plan that ends today is still active")
	}
	end = time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
	if !planEnded(&end, now) {
		t.Fatal("a plan that ended yesterday is not active")
	}
	if planEnded(nil, now) {
		t.Fatal("no end date = active")
	}
}
