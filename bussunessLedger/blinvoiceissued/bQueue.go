package blinvoiceissued

import (
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
	"github.com/milbertk/invsys/dataBasesLedger/invoiceissued"
)

// Sending queue to Hacienda (invsys #37, 2026-12-07).
//
// Saving an electronic document only puts it in the queue: the document is
// saved with hacienda_status NOT_SENT and next_attempt_at = now (sql/15), and
// the save wakes the sender up; it never waits for Hacienda and never starts
// a sending of its own. The queue is the database itself, so nothing is lost
// when invsys stops.
//
// The sender (one per invsys process, unless INVSYS_RUN_MODE=api) has a fixed
// team of workers:
//
//	INVSYS_SENDING_WORKERS       documents worked on at the same time (default 4, 1..32)
//	INVSYS_SENDING_PER_COMPANY   at most this many of ONE company at the same time
//	                             (default 2), so a big import does not make the
//	                             other companies wait
//
// It takes the due documents by turns (the first due document of every
// company, then the second one...) and every step: sign + send, ask the
// answer, e-mail the customer, the retries. Each document is taken in the
// database (Claim, a lease of 2 minutes), so two invsys processes never work
// on the same document. It looks for due steps when a document is saved, when
// a worker finishes and there is more waiting, and every 3 seconds.
//
// "Send now", "Check now" and "Resend e-mail" stay immediate: the user waits
// for that one document (they do not use the workers).
//
// INVSYS_RUN_MODE (main.go):
//
//	all     (default) the screens / API and the background work in one process
//	api     only the screens / API: documents are saved and queued; another
//	        invsys with INVSYS_RUN_MODE=sender must run to send them
//	sender  only the background work (this queue + the mailbox reader), no
//	        HTTP port; same .env and database as the api process

const (
	defaultQueueWorkers    = 4
	maxQueueWorkers        = 32
	defaultQueuePerCompany = 2
	queuePoll              = 3 * time.Second
	queueFirstPoll         = 5 * time.Second // let invsys start first
	queueCandidatesExtra   = 20
	queueCandidatesMax     = 200
	queueBusyRetry         = 5 * time.Second // a document a button is working on: look again
)

// Run modes of invsys (INVSYS_RUN_MODE).
const (
	RunModeAll    = "all"
	RunModeAPI    = "api"
	RunModeSender = "sender"
)

// ParseRunMode reads INVSYS_RUN_MODE ("" = all) (pure, tested).
func ParseRunMode(value string) (string, error) {
	switch mode := strings.ToLower(strings.TrimSpace(value)); mode {
	case "", RunModeAll:
		return RunModeAll, nil
	case RunModeAPI, RunModeSender:
		return mode, nil
	default:
		return RunModeAll, fmt.Errorf("INVSYS_RUN_MODE=%q is not all, api or sender", strings.TrimSpace(value))
	}
}

// QueueConfig is the size of the team of workers.
type QueueConfig struct {
	Workers    int
	PerCompany int
	Poll       time.Duration // 0 = only when woken up (tests)
}

// queueConfigFrom reads the two numbers; a wrong value keeps the default and
// is reported (pure, tested).
func queueConfigFrom(workers, perCompany string) (QueueConfig, []string) {
	cfg := QueueConfig{Workers: defaultQueueWorkers, PerCompany: defaultQueuePerCompany, Poll: queuePoll}
	problems := []string{}
	if text := strings.TrimSpace(workers); text != "" {
		if n, err := strconv.Atoi(text); err == nil && n >= 1 && n <= maxQueueWorkers {
			cfg.Workers = n
		} else {
			problems = append(problems, fmt.Sprintf("INVSYS_SENDING_WORKERS=%q is not a number from 1 to %d; using %d", text, maxQueueWorkers, cfg.Workers))
		}
	}
	if text := strings.TrimSpace(perCompany); text != "" {
		if n, err := strconv.Atoi(text); err == nil && n >= 1 {
			cfg.PerCompany = n
		} else {
			problems = append(problems, fmt.Sprintf("INVSYS_SENDING_PER_COMPANY=%q is not a number from 1; using %d", text, cfg.PerCompany))
		}
	}
	if cfg.PerCompany > cfg.Workers {
		cfg.PerCompany = cfg.Workers
	}
	return cfg, problems
}

// LoadQueueConfig reads the .env values.
func LoadQueueConfig() (QueueConfig, []string) {
	return queueConfigFrom(os.Getenv("INVSYS_SENDING_WORKERS"), os.Getenv("INVSYS_SENDING_PER_COMPANY"))
}

// chooseFromQueue picks up to free candidates, keeping each company under
// perCompany with what is already in progress. more = something was left
// out (pure, tested).
func chooseFromQueue(candidates []invoiceissued.DueS, free, perCompany int, inFlight map[string]int) (chosen []invoiceissued.DueS, more bool) {
	taken := map[string]int{}
	for _, d := range candidates {
		if len(chosen) >= free {
			return chosen, true
		}
		if inFlight[d.CompanyID]+taken[d.CompanyID] >= perCompany {
			more = true
			continue
		}
		taken[d.CompanyID]++
		chosen = append(chosen, d)
	}
	return chosen, more
}

// Replaced by the unit tests.
var (
	queueCandidatesFn = invoiceissued.SelectQueueCandidates
	queueClaimFn      = func(d invoiceissued.DueS) (bool, error) {
		db, err := dbmanager.GetPostgresDB()
		if err != nil {
			return false, err
		}
		return invoiceissued.Claim(db, d.CompanyID, d.IssuedID, false, sendLease)
	}
	queueWorkFn = func(d invoiceissued.DueS) { safeAdvanceClaimed(d.CompanyID, d.IssuedID) }
)

// sendQueue is the sender of this process.
type sendQueue struct {
	cfg      QueueConfig
	wake     chan struct{}
	mu       sync.Mutex
	running  int
	inFlight map[string]int
	backlog  bool // something due was left out: look again when a worker finishes
	idle     sync.Cond
}

// activeQueue is nil when this process does not send (INVSYS_RUN_MODE=api).
var activeQueue atomic.Pointer[sendQueue]

func newSendQueue(cfg QueueConfig) *sendQueue {
	q := &sendQueue{cfg: cfg, wake: make(chan struct{}, 1), inFlight: map[string]int{}}
	q.idle.L = &q.mu
	return q
}

// wakeQueue: a document was saved (or is due now) — look at the queue.
func wakeQueue() {
	if q := activeQueue.Load(); q != nil {
		q.nudge()
	}
}

func (q *sendQueue) nudge() {
	select {
	case q.wake <- struct{}{}:
	default: // already woken up
	}
}

// loop waits for a wake-up (or the poll) and takes due documents.
func (q *sendQueue) loop(firstPoll time.Duration) {
	var tick <-chan time.Time
	if q.cfg.Poll > 0 {
		time.Sleep(firstPoll)
		ticker := time.NewTicker(q.cfg.Poll)
		defer ticker.Stop()
		tick = ticker.C
		q.nudge() // what waited while invsys was stopped
	}
	for {
		select {
		case <-q.wake:
		case <-tick:
		}
		q.dispatch()
	}
}

// dispatch takes as many due documents as there are free workers.
func (q *sendQueue) dispatch() {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("[sending] panic in the queue: %v", r)
		}
	}()
	q.mu.Lock()
	free := q.cfg.Workers - q.running
	inFlight := make(map[string]int, len(q.inFlight))
	for company, n := range q.inFlight {
		inFlight[company] = n
	}
	if free <= 0 {
		q.backlog = true
		q.mu.Unlock()
		return
	}
	q.mu.Unlock()

	limit := free*q.cfg.PerCompany + queueCandidatesExtra
	if limit > queueCandidatesMax {
		limit = queueCandidatesMax
	}
	candidates, err := queueCandidatesFn(q.cfg.PerCompany, limit)
	if err != nil {
		log.Printf("[sending] %v", err)
		return
	}
	chosen, more := chooseFromQueue(candidates, free, q.cfg.PerCompany, inFlight)
	if len(candidates) == limit {
		more = true
	}
	for _, d := range chosen {
		claimed, err := queueClaimFn(d)
		if err != nil {
			log.Printf("[sending] issuedId=%d: %v", d.IssuedID, err)
			more = true
			continue
		}
		if !claimed {
			continue // another invsys (or a button) took it
		}
		q.start(d)
	}
	q.mu.Lock()
	q.backlog = more
	q.mu.Unlock()
}

// start gives one claimed document to a worker.
func (q *sendQueue) start(d invoiceissued.DueS) {
	q.mu.Lock()
	q.running++
	q.inFlight[d.CompanyID]++
	q.mu.Unlock()
	go func() {
		defer q.done(d.CompanyID)
		queueWorkFn(d)
	}()
}

// done frees the worker; with more waiting, the queue looks again at once.
func (q *sendQueue) done(companyID string) {
	q.mu.Lock()
	q.running--
	if q.inFlight[companyID]--; q.inFlight[companyID] <= 0 {
		delete(q.inFlight, companyID)
	}
	again := q.backlog
	q.idle.Broadcast()
	q.mu.Unlock()
	if again {
		q.nudge()
	}
}

// waitIdle waits until no worker is busy (tests).
func (q *sendQueue) waitIdle() {
	q.mu.Lock()
	for q.running > 0 {
		q.idle.Wait()
	}
	q.mu.Unlock()
}

// StartSendingQueue starts the sender of this process once (main.go through
// StartSendingJob, and the integration tests with Poll 0 = only when a
// document is saved).
func StartSendingQueue(cfg QueueConfig) {
	if cfg.Workers < 1 {
		cfg.Workers = 1
	}
	if cfg.PerCompany < 1 || cfg.PerCompany > cfg.Workers {
		cfg.PerCompany = cfg.Workers
	}
	q := newSendQueue(cfg)
	if !activeQueue.CompareAndSwap(nil, q) {
		return // already running
	}
	go q.loop(queueFirstPoll)
}

// WaitSendingQueue waits until the workers of this process are free (tests).
func WaitSendingQueue() {
	if q := activeQueue.Load(); q != nil {
		q.waitIdle()
	}
}

// safeAdvanceClaimed runs the due step of a document the queue already took.
func safeAdvanceClaimed(companyID string, issuedID int64) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("[sending] panic: issuedId=%d: %v", issuedID, r)
		}
	}()
	if _, err := advanceStep(companyID, issuedID, actionAuto, true); err != nil {
		log.Printf("[sending] issuedId=%d: %v", issuedID, err)
	}
}

// QueueSummary is one log line about the queue (startup).
func QueueSummary() string {
	q := activeQueue.Load()
	if q == nil {
		return "off in this process"
	}
	text := fmt.Sprintf("%d workers, at most %d per company, looks every %s", q.cfg.Workers, q.cfg.PerCompany, q.cfg.Poll)
	if now, later, err := invoiceissued.QueueSize(); err == nil {
		text += fmt.Sprintf("; waiting now: %d, later: %d", now, later)
	}
	return text
}
