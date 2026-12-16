package healthininvsys

import (
	"encoding/json"
	"log"
	"net/http"

	"github.com/milbertk/invsys/bussunessLedger/blhealth"
)

// HReady tells whether invsys can work: both databases and both secrets
// (invsys #4, 2026-11-16).
//
//	GET /health/ready
//	200 {"ready":true,  "checks":{"invsysDB":"ok","usersDB":"ok","encryptionKey":"ok","jwtSecret":"ok"}}
//	503 {"ready":false, "checks":{... "usersDB":"fail" ...}}
//
// Public on purpose (server monitors call it without login): it only says
// ok/fail. The reason of a failure is written to the server log only.
// No `lt` tracking: it is called very often by monitors and has no user; a
// failure is logged instead.
func HReady(w http.ResponseWriter, r *http.Request) {
	report := blhealth.Run()
	status := http.StatusOK
	if !report.Ready() {
		status = http.StatusServiceUnavailable
		for _, line := range report.Problems() {
			log.Printf("[HReady] NOT READY %s", line)
		}
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"ready":  report.Ready(),
		"checks": report.Status(),
	})
}
