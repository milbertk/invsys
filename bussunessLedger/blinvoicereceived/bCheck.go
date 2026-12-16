package blinvoicereceived

import (
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/milbertk/invsys/dataBasesLedger/invoicereceived"
)

// Checking the mailboxes (invsys #15, 2026-11-30):
//   - automatically every INVSYS_MAILBOX_CHECK_MINUTES (StartMailboxChecker,
//     started by main.go): every own mailbox (mode OWN) and the shared AlephK
//     mailbox (only when a company uses it); then the old PDF files are
//     removed (INVSYS_RECEIVED_PDF_DAYS).
//   - "Check now" on the screen (BCheckNow): the mailbox of that company.
// One check at a time per mailbox; "Check now" again within 30 seconds only
// returns the last result.

// CheckResult is the answer of POST .../invoicing/mailbox/check.
type CheckResult struct {
	OK           bool   `json:"ok"`
	Message      string `json:"message"`
	EmailsRead   int    `json:"emailsRead"`
	NewDocuments int    `json:"newDocuments"` // of this company
	Updated      int    `json:"updated"`
	Skipped      bool   `json:"skipped"` // checked a moment ago (no new check)
}

type mailboxRun struct {
	EmailsRead int
	Added      map[string]int
	Updated    int
	Err        error
}

var mailboxLocks sync.Map // mailbox key -> *sync.Mutex

func lockMailbox(key string) (func(), bool) {
	value, _ := mailboxLocks.LoadOrStore(key, &sync.Mutex{})
	mutex := value.(*sync.Mutex)
	if !mutex.TryLock() {
		return nil, false
	}
	return mutex.Unlock, true
}

// runMailbox reads one mailbox and saves the result of the check.
func runMailbox(cs connSettings, key, owner string, s Settings) mailboxRun {
	run := mailboxRun{Added: map[string]int{}}
	read, err := readMailbox(cs, key, s, func(msg fetchedMessage) error {
		outcome, err := processMessage(key, owner, msg, s)
		if err != nil {
			return err
		}
		for company, n := range outcome.Added {
			run.Added[company] += n
		}
		run.Updated += outcome.Updated
		return nil
	})
	run.EmailsRead = read
	run.Err = err

	total := 0
	for _, n := range run.Added {
		total += n
	}
	message := fmt.Sprintf("%d e-mails read, %d new documents.", read, total)
	if run.Updated > 0 {
		message = fmt.Sprintf("%d e-mails read, %d new documents, %d completed.", read, total, run.Updated)
	}
	if err != nil {
		message = friendlyError(err)
		log.Printf("[mailbox] check failed: key=%s read=%d error=%v", key, read, err)
	}
	if saveErr := invoicereceived.SaveCheckResult(key, err == nil, message, total); saveErr != nil {
		log.Printf("[mailbox] saving the check result failed: key=%s error=%v", key, saveErr)
	}
	return run
}

// BCheckNow checks the mailbox of the company now.
func BCheckNow(companyID string) (*CheckResult, error) {
	companyID = strings.TrimSpace(companyID)
	if err := requireHacienda(companyID); err != nil {
		return nil, err
	}
	config, err := invoicereceived.SelectMailboxConfig(companyID)
	if err != nil {
		return nil, err
	}
	if config == nil || config.Mode == invoicereceived.ModeOff {
		return nil, ErrMailboxOff
	}
	s := LoadSettings()

	var cs connSettings
	key, owner := AlephKMailboxKey, ""
	if config.Mode == invoicereceived.ModeAlephK {
		box, _ := LoadAlephKMailbox()
		if box == nil {
			return nil, ErrAlephKUnavailable
		}
		cs = box.Conn
	} else {
		cs, err = ownConnSettings(config)
		if err != nil {
			return &CheckResult{OK: false, Message: err.Error()}, nil
		}
		key, owner = ownMailboxKey(companyID, cs), companyID
	}

	if state, err := invoicereceived.SelectMailboxState(key); err == nil && state != nil && state.LastCheckAt != nil &&
		time.Since(*state.LastCheckAt) < 30*time.Second {
		result := &CheckResult{OK: state.LastCheckOK == nil || *state.LastCheckOK, Message: deref(state.LastCheckMessage), Skipped: true}
		return result, nil
	}

	unlock, ok := lockMailbox(key)
	if !ok {
		return nil, ErrCheckRunning
	}
	defer unlock()

	run := runMailbox(cs, key, owner, s)
	if run.Err != nil {
		return &CheckResult{OK: false, Message: friendlyError(run.Err), EmailsRead: run.EmailsRead, NewDocuments: run.Added[companyID]}, nil
	}
	return &CheckResult{
		OK:           true,
		Message:      fmt.Sprintf("%d e-mails read, %d new documents.", run.EmailsRead, run.Added[companyID]),
		EmailsRead:   run.EmailsRead,
		NewDocuments: run.Added[companyID],
		Updated:      run.Updated,
	}, nil
}

// CheckAll checks every mailbox once and removes the old PDF files.
func CheckAll() {
	s := LoadSettings()
	started := time.Now()
	mailboxes, emails, documents, failed := 0, 0, 0, 0

	if box, _ := LoadAlephKMailbox(); box != nil {
		if count, err := invoicereceived.CountAlephKCompanies(); err != nil {
			log.Printf("[mailbox] %v", err)
		} else if count > 0 {
			if unlock, ok := lockMailbox(AlephKMailboxKey); ok {
				run := runMailbox(box.Conn, AlephKMailboxKey, "", s)
				unlock()
				mailboxes++
				emails += run.EmailsRead
				for _, n := range run.Added {
					documents += n
				}
				if run.Err != nil {
					failed++
				}
			}
		}
	}

	configs, err := invoicereceived.SelectOwnMailboxes()
	if err != nil {
		log.Printf("[mailbox] %v", err)
	}
	for i := range configs {
		cs, err := ownConnSettings(&configs[i])
		if err != nil {
			log.Printf("[mailbox] company %s: %v", configs[i].CompanyID, err)
			failed++
			continue
		}
		key := ownMailboxKey(configs[i].CompanyID, cs)
		unlock, ok := lockMailbox(key)
		if !ok {
			continue
		}
		run := runMailbox(cs, key, configs[i].CompanyID, s)
		unlock()
		mailboxes++
		emails += run.EmailsRead
		documents += run.Added[configs[i].CompanyID]
		if run.Err != nil {
			failed++
		}
	}

	removed, err := invoicereceived.RemoveOldPDFContent(s.PDFDays)
	if err != nil {
		log.Printf("[mailbox] %v", err)
	}
	if mailboxes > 0 || removed > 0 {
		log.Printf("[mailbox] checked %d mailboxes in %s: %d e-mails, %d new documents, %d failed; %d old PDF removed",
			mailboxes, time.Since(started).Round(time.Second), emails, documents, failed, removed)
	}
}

var checkerOnce sync.Once

// StartMailboxChecker starts the automatic check (one goroutine). With
// INVSYS_MAILBOX_CHECK_MINUTES=0 only the old PDF files are removed (daily).
func StartMailboxChecker() {
	checkerOnce.Do(func() {
		s := LoadSettings()
		interval := time.Duration(s.CheckMinutes) * time.Minute
		go func() {
			time.Sleep(time.Minute) // let invsys start first
			if interval <= 0 {
				for {
					if removed, err := invoicereceived.RemoveOldPDFContent(s.PDFDays); err != nil {
						log.Printf("[mailbox] %v", err)
					} else if removed > 0 {
						log.Printf("[mailbox] %d old PDF removed", removed)
					}
					time.Sleep(24 * time.Hour)
				}
			}
			for {
				safeCheckAll()
				time.Sleep(interval)
			}
		}()
	})
}

// safeCheckAll runs CheckAll; a panic is logged and the next run goes on.
func safeCheckAll() {
	defer func() {
		if p := recover(); p != nil {
			log.Printf("[mailbox] check stopped by a panic: %v", p)
		}
	}()
	CheckAll()
}
