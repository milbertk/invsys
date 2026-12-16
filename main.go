package main

import (
	"log"
	"net/http"
	"os"
	"strings"
	// The official time zone database inside the binary, like shao.
	_ "time/tzdata"

	"github.com/joho/godotenv"
	"github.com/milbertk/invsys/bussunessLedger/blhaciendaapi"
	"github.com/milbertk/invsys/bussunessLedger/blhealth"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicebrand"
	"github.com/milbertk/invsys/bussunessLedger/blinvoiceissued"
	"github.com/milbertk/invsys/bussunessLedger/blinvoiceplan"
	"github.com/milbertk/invsys/bussunessLedger/blinvoicereceived"
	"github.com/milbertk/invsys/router"
	emailnotifier "github.com/milbertk/invsys/shared"
)

// invsys — AlephK invoicing core (2026-11-16, invsys #1).
// A separate platform: other systems (AlephTelos, restaurants, a future
// cashier / POS) call it to create invoices. Step 1 = company setup only.
func main() {
	// .env is optional: locally it gives JWT_SECRET, INVSYS_ENCRYPTION_KEY...
	// On a server the real environment wins (godotenv never overwrites).
	if err := godotenv.Load(); err == nil {
		log.Println("Loaded settings from .env")
	}

	emailnotifier.SetupLogger()

	// Fail fast (invsys #4): both databases (invsys + usersAK), their tables,
	// INVSYS_ENCRYPTION_KEY and JWT_SECRET must be OK before serving.
	report := blhealth.Run()
	for _, check := range report.Checks {
		if check.Err == nil {
			log.Printf("Startup check %s: ok", check.Name)
		}
	}
	if !report.Ready() {
		for _, line := range report.Problems() {
			log.Printf("Startup check FAILED %s", line)
		}
		log.Fatal("invsys can not start: fix the problems above (see SETUP_README.md)")
	}

	// Rights on the tables (invsys #32): a script run as another database user
	// creates tables invsys can not use; warn, never stop.
	if problems, err := blhealth.TablesWithoutRights(); err != nil {
		log.Printf("Startup check rights: could not check: %v", err)
	} else if len(problems) > 0 {
		for _, problem := range problems {
			log.Printf("Startup check WARNING rights: the invsys database user can not use %s", problem)
		}
		log.Printf("Startup check WARNING rights: run the sql/ scripts as the invsys user, or see SETUP_README.md section 2 (rights)")
	} else {
		log.Printf("Startup check rights: ok")
	}

	// Which Hacienda addresses this server uses (invsys #7).
	if config, source, err := blhaciendaapi.Current(); err == nil {
		log.Printf("Hacienda addresses from %s: sandbox=%s production=%s",
			source, config.Sandbox.ReceptionURL, config.Production.ReceptionURL)
	}

	// Plan / API request emails (invsys #8): optional, never stops invsys.
	log.Printf("Plan request emails: %s", blinvoiceplan.LoadEmailConfig().Summary())

	// Brand logos in Firebase Storage (invsys #45): optional bucket check.
	if bucket := blinvoicebrand.FirebaseBucket(); bucket != "" {
		log.Printf("Brand logos: Firebase Storage bucket %s", bucket)
	} else {
		log.Printf("Brand logos: any Firebase Storage bucket (set FIREBASE_STORAGE_BUCKET to accept only yours)")
	}

	// invsys #37: INVSYS_RUN_MODE = all (default: screens / API and the
	// background work), api (only screens / API; documents wait in the
	// queue) or sender (only the background work, no HTTP port).
	mode, modeErr := blinvoiceissued.ParseRunMode(os.Getenv("INVSYS_RUN_MODE"))
	if modeErr != nil {
		log.Printf("Run mode WARNING: %v; running as %s", modeErr, mode)
	}
	log.Printf("Run mode: %s", mode)

	if mode != blinvoiceissued.RunModeAPI {
		// Receiver messages (invsys #15): reads the mailboxes of the companies
		// (own or the shared AlephK mailbox) in the background; never stops invsys.
		log.Printf("Received documents: %s", blinvoicereceived.Summary())
		blinvoicereceived.StartMailboxChecker()

		// Issued documents (invsys #24, queue #37): a saved electronic document
		// waits in the sending queue; the workers sign and send it, ask for the
		// answer, retry and e-mail the customer.
		blinvoiceissued.StartSendingJob()
		log.Printf("Sending to Hacienda: %s", blinvoiceissued.SendingSummary())

		// Answers to received documents (invsys #39): the signed
		// MensajeReceptor is sent and checked in the background.
		blinvoicereceived.StartAnswerSender()
		log.Printf("Receiver answers: %s", blinvoicereceived.AnswerSenderSummary())
	} else {
		log.Printf("Received documents: off in this process (INVSYS_RUN_MODE=api); the invsys with INVSYS_RUN_MODE=sender reads the mailboxes")
		log.Printf("Sending to Hacienda: saved documents wait in the queue; the invsys with INVSYS_RUN_MODE=sender sends them")
		log.Printf("Receiver answers: they wait in the queue; the invsys with INVSYS_RUN_MODE=sender sends them")
	}

	if mode == blinvoiceissued.RunModeSender {
		log.Println("invsys sender running (no HTTP port): Hacienda sending queue and mailboxes")
		select {} // the background work runs until the process is stopped
	}

	r := router.NewRouter()

	// PORT (default 8083). shao uses 8081 and usersAppAK 8080.
	port := ":8083"
	if value := strings.TrimSpace(os.Getenv("PORT")); value != "" {
		port = ":" + strings.TrimPrefix(value, ":")
	}

	log.Println("invsys (invoicing) backend running on http://localhost" + port)

	if err := http.ListenAndServe(port, r); err != nil {
		log.Fatal("Server error:", err)
	}
}
