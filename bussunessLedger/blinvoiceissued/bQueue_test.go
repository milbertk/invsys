package blinvoiceissued

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/milbertk/invsys/dataBasesLedger/invoiceissued"
)

func TestParseRunMode(t *testing.T) {
	for value, want := range map[string]string{"": RunModeAll, " ALL ": RunModeAll, "api": RunModeAPI, "Sender": RunModeSender} {
		if got, err := ParseRunMode(value); err != nil || got != want {
			t.Errorf("ParseRunMode(%q) = %q %v, want %q", value, got, err, want)
		}
	}
	if got, err := ParseRunMode("worker"); err == nil || got != RunModeAll {
		t.Errorf("an unknown mode is reported and runs as all: %q %v", got, err)
	}
}

func TestQueueConfig(t *testing.T) {
	cfg, problems := queueConfigFrom("", "")
	if cfg.Workers != 4 || cfg.PerCompany != 2 || cfg.Poll != 3*time.Second || len(problems) != 0 {
		t.Fatalf("defaults: %+v %v", cfg, problems)
	}
	cfg, problems = queueConfigFrom("8", "3")
	if cfg.Workers != 8 || cfg.PerCompany != 3 || len(problems) != 0 {
		t.Fatalf("values: %+v %v", cfg, problems)
	}
	cfg, problems = queueConfigFrom("0", "x")
	if cfg.Workers != 4 || cfg.PerCompany != 2 || len(problems) != 2 {
		t.Fatalf("wrong values keep the defaults: %+v %v", cfg, problems)
	}
	cfg, _ = queueConfigFrom("99", "")
	if cfg.Workers != 4 {
		t.Fatalf("more than 32 workers is refused: %+v", cfg)
	}
	cfg, _ = queueConfigFrom("2", "5")
	if cfg.PerCompany != 2 {
		t.Fatalf("per company is never more than the workers: %+v", cfg)
	}
}

func due(company string, id int64) invoiceissued.DueS {
	return invoiceissued.DueS{CompanyID: company, IssuedID: id}
}

func TestChooseFromQueue(t *testing.T) {
	// The database gives them by turns: A1 B1 C1 A2 B2 A3 (per company 3).
	candidates := []invoiceissued.DueS{due("A", 1), due("B", 1), due("C", 1), due("A", 2), due("B", 2), due("A", 3)}
	chosen, more := chooseFromQueue(candidates, 4, 2, map[string]int{})
	if fmt.Sprint(chosen) != fmt.Sprint([]invoiceissued.DueS{due("A", 1), due("B", 1), due("C", 1), due("A", 2)}) || !more {
		t.Fatalf("4 free workers: %v more=%v", chosen, more)
	}
	chosen, more = chooseFromQueue(candidates, 10, 2, map[string]int{"A": 2})
	if fmt.Sprint(chosen) != fmt.Sprint([]invoiceissued.DueS{due("B", 1), due("C", 1), due("B", 2)}) || !more {
		t.Fatalf("A already has 2 in progress: %v more=%v", chosen, more)
	}
	chosen, more = chooseFromQueue(candidates[:3], 10, 2, map[string]int{})
	if len(chosen) != 3 || more {
		t.Fatalf("everything fits: %v more=%v", chosen, more)
	}
}

// TestQueueLimits: a burst of 60 documents of 3 companies (one of them with
// 50) is done with never more than 4 at the same time and never more than 2
// of one company, and the small companies do not wait for the big one.
func TestQueueLimits(t *testing.T) {
	var mu sync.Mutex
	waiting := []invoiceissued.DueS{}
	for i := int64(1); i <= 50; i++ {
		waiting = append(waiting, due("BIG", i))
	}
	for i := int64(51); i <= 55; i++ {
		waiting = append(waiting, due("S1", i), due("S2", i+100))
	}
	taken := map[int64]bool{}
	running, maxRunning := 0, 0
	perCompany := map[string]int{}
	maxPerCompany := 0
	finished := []string{}

	oldCandidates, oldClaim, oldWork := queueCandidatesFn, queueClaimFn, queueWorkFn
	defer func() { queueCandidatesFn, queueClaimFn, queueWorkFn = oldCandidates, oldClaim, oldWork }()
	queueCandidatesFn = func(per, limit int) ([]invoiceissued.DueS, error) {
		mu.Lock()
		defer mu.Unlock()
		turn := map[string]int{}
		byTurn := map[int][]invoiceissued.DueS{}
		maxTurn := 0
		for _, d := range waiting {
			if taken[d.IssuedID] {
				continue
			}
			turn[d.CompanyID]++
			if turn[d.CompanyID] > per {
				continue
			}
			byTurn[turn[d.CompanyID]] = append(byTurn[turn[d.CompanyID]], d)
			if turn[d.CompanyID] > maxTurn {
				maxTurn = turn[d.CompanyID]
			}
		}
		list := []invoiceissued.DueS{}
		for n := 1; n <= maxTurn; n++ {
			list = append(list, byTurn[n]...)
		}
		if len(list) > limit {
			list = list[:limit]
		}
		return list, nil
	}
	queueClaimFn = func(d invoiceissued.DueS) (bool, error) {
		mu.Lock()
		defer mu.Unlock()
		if taken[d.IssuedID] {
			return false, nil
		}
		taken[d.IssuedID] = true
		return true, nil
	}
	queueWorkFn = func(d invoiceissued.DueS) {
		mu.Lock()
		running++
		perCompany[d.CompanyID]++
		if running > maxRunning {
			maxRunning = running
		}
		if perCompany[d.CompanyID] > maxPerCompany {
			maxPerCompany = perCompany[d.CompanyID]
		}
		mu.Unlock()
		time.Sleep(5 * time.Millisecond) // Hacienda
		mu.Lock()
		running--
		perCompany[d.CompanyID]--
		finished = append(finished, d.CompanyID)
		mu.Unlock()
	}

	q := newSendQueue(QueueConfig{Workers: 4, PerCompany: 2})
	go q.loop(0)
	q.nudge()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		done := len(finished)
		mu.Unlock()
		if done == 60 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	q.waitIdle()
	mu.Lock()
	defer mu.Unlock()
	if len(finished) != 60 {
		t.Fatalf("all 60 documents must be done, got %d", len(finished))
	}
	if maxRunning > 4 || maxPerCompany > 2 {
		t.Fatalf("limits passed: %d at the same time (max 4), %d of one company (max 2)", maxRunning, maxPerCompany)
	}
	lastSmall := 0
	for i, company := range finished {
		if company != "BIG" {
			lastSmall = i
		}
	}
	if lastSmall > 30 {
		t.Fatalf("the small companies waited for the big import: the last one finished as number %d of 60", lastSmall+1)
	}
}
