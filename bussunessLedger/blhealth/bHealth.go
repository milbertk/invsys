package blhealth

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/milbertk/invsys/bussunessLedger/blhaciendaapi"
	dbmanager "github.com/milbertk/invsys/dataBasesLedger/dbManager"
	emailnotifier "github.com/milbertk/invsys/shared"
)

// Readiness of invsys (invsys #4, 2026-11-16): both database connections and
// the two secrets it needs. Used at startup (fail fast) and by GET /health/ready.
// invsys #7: also the Hacienda addresses file (hacienda_endpoints.json).

// Check is one item of the readiness report.
type Check struct {
	Name  string // invsysDB | usersDB | encryptionKey | jwtSecret
	Err   error
	Hint  string // what to fix (never a secret)
	Field string // config place to look at
}

// Report is the result of all checks.
type Report struct {
	Checks []Check
}

// Ready is true when every check passed.
func (r Report) Ready() bool {
	for _, c := range r.Checks {
		if c.Err != nil {
			return false
		}
	}
	return true
}

// Status returns "ok"/"fail" per check (safe to show publicly: no details).
func (r Report) Status() map[string]string {
	out := map[string]string{}
	for _, c := range r.Checks {
		if c.Err != nil {
			out[c.Name] = "fail"
		} else {
			out[c.Name] = "ok"
		}
	}
	return out
}

// Problems returns one readable line per failed check (for the server log only).
func (r Report) Problems() []string {
	lines := []string{}
	for _, c := range r.Checks {
		if c.Err == nil {
			continue
		}
		lines = append(lines, fmt.Sprintf("%s: %s — %s (%s)", c.Name, cleanError(c.Err), c.Hint, c.Field))
	}
	return lines
}

// cleanError keeps the useful part of a driver error and never a password.
func cleanError(err error) string {
	msg := strings.TrimSpace(err.Error())
	if i := strings.Index(strings.ToLower(msg), "password="); i >= 0 { // defensive: never print a DSN
		msg = msg[:i] + "password=***"
	}
	return msg
}

// hintFor turns common PostgreSQL errors into a fix.
func hintFor(err error, prefix string) string {
	m := strings.ToLower(err.Error())
	switch {
	case strings.Contains(m, "missing") && strings.Contains(m, "config"):
		return "create connection.json from connection.example.json"
	case strings.Contains(m, "failed to read json"):
		return "connection.json not found or not valid JSON (run invsys from its folder)"
	case strings.Contains(m, "password authentication failed"):
		return "wrong user or password: check " + prefix + "user / " + prefix + "pass"
	case strings.Contains(m, "does not exist") && strings.Contains(m, "database"):
		return "the database does not exist: check " + prefix + "database (or run sql/00 for invsys)"
	case strings.Contains(m, "connection refused"), strings.Contains(m, "no such host"), strings.Contains(m, "timeout"), strings.Contains(m, "bad connection"):
		return "PostgreSQL not reachable: check " + prefix + "host / " + prefix + "port and that PostgreSQL is running"
	case strings.Contains(m, "missing tables"):
		return "run the sql/ scripts in number order"
	default:
		return "check " + prefix + "host, " + prefix + "port, " + prefix + "user, " + prefix + "pass, " + prefix + "database"
	}
}

// Run executes every check.
func Run() Report {
	report := Report{}

	err := dbmanager.CheckInvsysDB()
	c := Check{Name: "invsysDB", Err: err, Field: "connection.json invsys* keys"}
	if err != nil {
		c.Hint = hintFor(err, "invsys")
	}
	report.Checks = append(report.Checks, c)

	err = dbmanager.CheckUsersDB()
	c = Check{Name: "usersDB", Err: err, Field: "connection.json host/port/user/pass/database (same as shao)"}
	if err != nil {
		c.Hint = hintFor(err, "")
		if strings.Contains(strings.ToLower(err.Error()), "missing tables") {
			c.Hint = "this is not the usersAK database: use the same values as shao's connection.json"
		}
	}
	report.Checks = append(report.Checks, c)

	err = emailnotifier.EncryptionKeyReady()
	report.Checks = append(report.Checks, Check{Name: "encryptionKey", Err: err, Field: ".env INVSYS_ENCRYPTION_KEY",
		Hint: "at least 32 random characters: openssl rand -base64 48"})

	err = nil
	if strings.TrimSpace(os.Getenv("JWT_SECRET")) == "" {
		err = errors.New("JWT_SECRET is empty")
	}
	report.Checks = append(report.Checks, Check{Name: "jwtSecret", Err: err, Field: ".env JWT_SECRET",
		Hint: "the same value as usersAppAK and shao"})

	// Hacienda addresses (invsys #7): no file = official addresses (ok);
	// a file that exists but is wrong stops invsys.
	_, _, err = blhaciendaapi.Current()
	report.Checks = append(report.Checks, Check{Name: "haciendaEndpoints", Err: err,
		Field: blhaciendaapi.FilePath() + " (" + blhaciendaapi.FileEnvVar + ")",
		Hint:  "fix the file (see SETUP_README), or delete it to use the official addresses"})

	return report
}

// TablesWithoutRights lists the invsys tables the database user of
// connection.json can not read, insert or update (invsys #32). Startup only
// warns about them: GET /health/ready does not run this check.
func TablesWithoutRights() ([]string, error) {
	return dbmanager.InvsysTablesWithoutRights()
}
