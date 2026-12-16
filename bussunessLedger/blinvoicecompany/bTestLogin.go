package blinvoicecompany

import (
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/milbertk/invsys/bussunessLedger/blhaciendaapi"
	"github.com/milbertk/invsys/dataBasesLedger/invoicecompany"
	emailnotifier "github.com/milbertk/invsys/shared"
)

// "Test connection" of the ATV API user and password (invsys #48,
// 2026-12-11).
//
//	POST /companies/{companyId}/invoicing/setup/hacienda/test-login
//	{ environment?, atvUsername?, atvPassword?, identificationNumber? }
//
// It tests what is on the screen WITHOUT saving it; an empty field uses the
// saved value (so the saved password can be tested without typing it again).
// Before calling Hacienda it checks what can be checked here:
//   - a sandbox user (@stag...) with Production, or a production user
//     (@prod...) with Sandbox: answered at once, Hacienda is not called;
//   - the identification inside the user (cpj-3-101-123456 / cpf-01-0234-0567)
//     is not the one of the company: a warning, the test still runs.
//
// At most loginTestLimit tests that reach Hacienda per company every
// loginTestWindow: many wrong passwords in a row can make Hacienda lock the
// ATV user.

const (
	loginTestLimit  = 5
	loginTestWindow = 10 * time.Minute
)

// Codes answered without calling Hacienda (the others: blhaciendaapi.Login*).
const (
	LoginTestNoUser           = "NO_USER"
	LoginTestNoPassword       = "NO_PASSWORD"
	LoginTestWrongEnvironment = "WRONG_ENVIRONMENT"
)

// Warning codes of a login test.
const (
	LoginWarningIdentification = "IDENTIFICATION_MISMATCH"
)

// ErrorCodeTooManyLoginTests is the code of a *TooManyLoginTestsError in
// "result.code" (the screen translates it with the seconds to wait).
const ErrorCodeTooManyLoginTests = "TOO_MANY_LOGIN_TESTS"

// ErrTooManyLoginTests: the company tested the login too many times.
var ErrTooManyLoginTests = errors.New("too many connection tests: wait a few minutes before testing again (many wrong passwords can lock the ATV user)")

// TooManyLoginTestsError says how long to wait; errors.Is(err,
// ErrTooManyLoginTests) is true.
type TooManyLoginTestsError struct {
	RetryAfter time.Duration
}

func (e *TooManyLoginTestsError) Error() string {
	return fmt.Sprintf("too many connection tests: try again in %d seconds (many wrong passwords can lock the ATV user)", RetryAfterSeconds(e.RetryAfter))
}

// Is makes errors.Is(err, ErrTooManyLoginTests) work.
func (e *TooManyLoginTestsError) Is(target error) bool { return target == ErrTooManyLoginTests }

// RetryAfterSeconds rounds a wait up to whole seconds (pure).
func RetryAfterSeconds(wait time.Duration) int {
	seconds := int((wait + time.Second - 1) / time.Second)
	if seconds < 1 {
		seconds = 1
	}
	return seconds
}

// HaciendaLoginTestInput is what the screen sends (all optional).
type HaciendaLoginTestInput struct {
	Environment          string `json:"environment"`          // SANDBOX | PRODUCTION; empty = saved
	AtvUsername          string `json:"atvUsername"`          // empty = saved
	AtvPassword          string `json:"atvPassword"`          // empty = saved
	IdentificationNumber string `json:"identificationNumber"` // empty = saved (only for the warning)
}

// HaciendaLoginTestResult is the answer of a login test. The password and the
// token are never in it.
type HaciendaLoginTestResult struct {
	OK                bool                     `json:"ok"`
	Code              string                   `json:"code"`
	Environment       string                   `json:"environment"`
	UsedSavedUser     bool                     `json:"usedSavedUser"`
	UsedSavedPassword bool                     `json:"usedSavedPassword"`
	UserEnvironment   string                   `json:"userEnvironment,omitempty"` // from @stag / @prod
	Warnings          []string                 `json:"warnings"`
	Login             *blhaciendaapi.LoginTest `json:"login,omitempty"` // nil = Hacienda was not called
	TestsLeft         int                      `json:"testsLeft"`
	CalledHacienda    bool                     `json:"calledHacienda"`
}

// Replaced by the unit tests.
var (
	savedLoginFn = loadSavedLogin
	testLoginFn  = blhaciendaapi.TestLogin
	loginTestNow = time.Now
)

// savedLogin is the saved part of the configuration used by a test.
type savedLogin struct {
	Environment          string
	Username             string
	Password             string // decrypted only in memory
	IdentificationNumber string
}

// loadSavedLogin reads the saved ATV user / password (nil = nothing saved).
func loadSavedLogin(companyID string) (*savedLogin, error) {
	config := invoicecompany.HaciendaConfigS{CompanyID: strings.TrimSpace(companyID)}
	if err := config.Select(); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to load Hacienda configuration: %w", err)
	}
	saved := &savedLogin{
		Environment:          strings.ToUpper(strings.TrimSpace(config.Environment)),
		IdentificationNumber: strings.TrimSpace(config.IdentificationNumber),
	}
	if config.AtvUsername != nil {
		saved.Username = strings.TrimSpace(*config.AtvUsername)
	}
	if config.AtvPasswordEnc != nil && strings.TrimSpace(*config.AtvPasswordEnc) != "" {
		password, err := emailnotifier.DecryptSecret(*config.AtvPasswordEnc)
		if err != nil {
			return nil, fmt.Errorf("failed to read the ATV password: %w", err)
		}
		saved.Password = password
	}
	return saved, nil
}

// loginTests counts the tests of each company that reached Hacienda.
var (
	loginTestsMu sync.Mutex
	loginTests   = map[string][]time.Time{}
)

// takeLoginTest reserves one test for the company, or says how long to wait.
func takeLoginTest(companyID string, now time.Time) (left int, wait time.Duration) {
	loginTestsMu.Lock()
	defer loginTestsMu.Unlock()
	recent := loginTests[companyID][:0]
	for _, at := range loginTests[companyID] {
		if now.Sub(at) < loginTestWindow {
			recent = append(recent, at)
		}
	}
	if len(recent) >= loginTestLimit {
		loginTests[companyID] = recent
		return 0, recent[0].Add(loginTestWindow).Sub(now)
	}
	recent = append(recent, now)
	loginTests[companyID] = recent
	return loginTestLimit - len(recent), 0
}

// testsLeft: tests the company can still make now (without taking one).
func testsLeft(companyID string, now time.Time) int {
	loginTestsMu.Lock()
	defer loginTestsMu.Unlock()
	n := 0
	for _, at := range loginTests[companyID] {
		if now.Sub(at) < loginTestWindow {
			n++
		}
	}
	return loginTestLimit - n
}

// ATV users: cpj-3-101-123456@stag.comprobanteselectronicos.go.cr (tests) or
// ...@prod.comprobanteselectronicos.go.cr (production).
var atvUserIdentification = regexp.MustCompile(`^cp[fj]-([0-9-]+)$`)

// UserEnvironment says which Hacienda environment an ATV user belongs to,
// "" = unknown (pure, tested).
func UserEnvironment(username string) string {
	at := strings.LastIndex(username, "@")
	if at < 0 {
		return ""
	}
	domain := strings.ToLower(strings.TrimSpace(username[at+1:]))
	switch {
	case strings.HasPrefix(domain, "stag.") || domain == "stag":
		return blhaciendaapi.EnvironmentSandbox
	case strings.HasPrefix(domain, "prod.") || domain == "prod":
		return blhaciendaapi.EnvironmentProduction
	}
	return ""
}

// IdentificationMatches: false only when the ATV user has an identification
// and it is not the one of the company (pure, tested).
func IdentificationMatches(username, identification string) bool {
	local := strings.ToLower(strings.TrimSpace(username))
	if at := strings.Index(local, "@"); at >= 0 {
		local = local[:at]
	}
	match := atvUserIdentification.FindStringSubmatch(local)
	company := strings.TrimLeft(onlyDigits(identification), "0")
	if match == nil || company == "" {
		return true // nothing to compare
	}
	return strings.TrimLeft(onlyDigits(match[1]), "0") == company
}

func onlyDigits(value string) string {
	var b strings.Builder
	for _, r := range value {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// BTestHaciendaLogin tests the ATV API user and password of a company.
func BTestHaciendaLogin(companyID string, input HaciendaLoginTestInput) (*HaciendaLoginTestResult, error) {
	companyID = strings.TrimSpace(companyID)
	saved, err := savedLoginFn(companyID)
	if err != nil {
		return nil, err
	}
	if saved == nil {
		saved = &savedLogin{}
	}

	result := &HaciendaLoginTestResult{Warnings: []string{}}
	environment := strings.ToUpper(strings.TrimSpace(input.Environment))
	if environment == "" {
		environment = saved.Environment
	}
	if environment == "" {
		environment = blhaciendaapi.EnvironmentSandbox
	}
	if environment != blhaciendaapi.EnvironmentSandbox && environment != blhaciendaapi.EnvironmentProduction {
		return nil, errors.New("invalid environment: use SANDBOX or PRODUCTION")
	}
	result.Environment = environment

	username := strings.TrimSpace(input.AtvUsername)
	if username == "" {
		username = saved.Username
		result.UsedSavedUser = username != ""
	}
	if strings.Contains(username, " ") || len([]rune(username)) > 120 {
		return nil, errors.New("invalid atvUsername: no spaces, maximum 120 characters")
	}
	password := input.AtvPassword
	if len(password) > 200 {
		return nil, errors.New("invalid atvPassword: too long")
	}
	if password == "" {
		password = saved.Password
		result.UsedSavedPassword = password != ""
	}
	identification := strings.TrimSpace(input.IdentificationNumber)
	if identification == "" {
		identification = saved.IdentificationNumber
	}

	now := loginTestNow()
	result.TestsLeft = testsLeft(companyID, now)
	switch {
	case username == "":
		result.Code = LoginTestNoUser
		return result, nil
	case password == "":
		result.Code = LoginTestNoPassword
		return result, nil
	}
	if !IdentificationMatches(username, identification) {
		result.Warnings = append(result.Warnings, LoginWarningIdentification)
	}
	result.UserEnvironment = UserEnvironment(username)
	if result.UserEnvironment != "" && result.UserEnvironment != environment {
		result.Code = LoginTestWrongEnvironment
		return result, nil
	}

	left, wait := takeLoginTest(companyID, now)
	if wait > 0 {
		return nil, &TooManyLoginTestsError{RetryAfter: wait}
	}
	result.TestsLeft = left
	login, err := testLoginFn(blhaciendaapi.Credentials{Environment: environment, Username: username, Password: password})
	if err != nil {
		return nil, err
	}
	result.CalledHacienda = true
	result.Login = login
	result.OK = login.OK
	result.Code = login.Code
	return result, nil
}
