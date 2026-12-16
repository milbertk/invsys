package blhaciendaapi

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"unicode"
)

// Test of the ATV API user and password (invsys #48, 2026-12-11).
//
// "Test connection" in Company configuration logs in to Hacienda once with
// the user and password on the screen (or the saved ones) and shows what
// Hacienda answered, so a wrong password is found before the first invoice.
//
//   - it is always a NEW login: a token in memory or a refused password
//     remembered for a minute (#37) does not hide Hacienda's answer;
//   - only one login per ATV user at a time (same lock as the sendings);
//   - a refused user / password is remembered for a minute, like a refused
//     sending, and an accepted one is kept for the sendings (its token);
//   - the token is NEVER returned: only the result, the HTTP status and the
//     error code and description Hacienda gave.
//
// Hacienda's login is an OpenID Connect server (Keycloak). Its usual answers:
//
//	200 access_token                                   -> OK
//	401 invalid_grant  "Invalid user credentials"      -> BAD_CREDENTIALS
//	400 invalid_grant  "Account disabled"              -> ACCOUNT_DISABLED
//	400 invalid_grant  "Account temporarily disabled"  -> ACCOUNT_LOCKED
//	400 invalid_grant  "Account is not fully set up"   -> ACCOUNT_NOT_READY
//	401 invalid_client / unauthorized_client           -> WRONG_CLIENT
//	403                                                -> NOT_ALLOWED
//	no answer                                          -> TIMEOUT / UNAVAILABLE

// Codes of a login test.
const (
	LoginOK              = "OK"
	LoginBadCredentials  = "BAD_CREDENTIALS"
	LoginAccountDisabled = "ACCOUNT_DISABLED"
	LoginAccountLocked   = "ACCOUNT_LOCKED"
	LoginAccountNotReady = "ACCOUNT_NOT_READY"
	LoginWrongClient     = "WRONG_CLIENT"
	LoginNotAllowed      = "NOT_ALLOWED"
	LoginTimeout         = "TIMEOUT"
	LoginUnavailable     = "UNAVAILABLE"
)

// maxAnswerText: the longest error text of Hacienda kept for the screen.
const maxAnswerText = 300

// LoginTest is what Hacienda answered to one test login.
type LoginTest struct {
	OK         bool   `json:"ok"`
	Code       string `json:"code"`
	HTTPStatus int    `json:"httpStatus"` // 0 = Hacienda did not answer
	// Error and Description: "error" and "error_description" of Hacienda's
	// answer, as Hacienda wrote them.
	Error       string `json:"haciendaError,omitempty"`
	Description string `json:"haciendaDescription,omitempty"`
	// NetworkError: why there was no answer ("timeout", ...), never an address.
	NetworkError string `json:"networkError,omitempty"`
	// ExpiresIn: seconds the session given by Hacienda lasts (OK only).
	ExpiresIn int `json:"expiresInSeconds,omitempty"`
	// Account: the name of the account in Hacienda's session, when it has one
	// (OK only).
	Account    string `json:"account,omitempty"`
	DurationMs int64  `json:"durationMs"`
}

// TestLogin logs in to Hacienda once and describes the answer. The error is
// only for a wrong environment or a login that could not be built.
func TestLogin(c Credentials) (*LoginTest, error) {
	if strings.TrimSpace(c.Username) == "" || c.Password == "" {
		return nil, ErrBadCredentials
	}
	if _, err := For(c.Environment); err != nil {
		return nil, err
	}
	key := tokenCacheKey(c)
	lock := loginLock(key)
	lock.Lock()
	defer lock.Unlock()

	start := apiNow()
	status, body, err := postLogin(c)
	result := &LoginTest{HTTPStatus: status, DurationMs: apiNow().Sub(start).Milliseconds()}
	if err != nil {
		var netErr *loginNetError
		if !errors.As(err, &netErr) {
			return nil, err
		}
		result.NetworkError = networkKind(netErr.kind)
		result.Code = LoginUnavailable
		if netErr.kind == "timeout" {
			result.Code = LoginTimeout
		}
		return result, nil
	}

	var answer struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
		Error       string `json:"error"`
		Description string `json:"error_description"`
	}
	_ = json.Unmarshal(body, &answer)
	result.Error = cleanAnswerText(answer.Error)
	result.Description = cleanAnswerText(answer.Description)

	now := apiNow()
	switch {
	case status == http.StatusOK && strings.TrimSpace(answer.AccessToken) != "":
		result.OK = true
		result.Code = LoginOK
		result.ExpiresIn = answer.ExpiresIn
		result.Account = accountOf(answer.AccessToken)
		refusedMu.Lock()
		delete(refusedUntil, key)
		refusedMu.Unlock()
		storeToken(key, answer.AccessToken, answer.ExpiresIn, now)
	case status == http.StatusBadRequest || status == http.StatusUnauthorized:
		result.Code = refusedCode(result.Error, result.Description)
		if result.Code != LoginWrongClient {
			rememberRefused(key, now)
			forgetToken(c)
		}
	case status == http.StatusForbidden:
		result.Code = LoginNotAllowed
	default:
		// 200 without a token, 5xx...: Hacienda did not give a usable answer.
		result.Code = LoginUnavailable
	}
	return result, nil
}

// networkKind keeps only the kind of network problem, without addresses
// (pure, tested).
func networkKind(text string) string {
	t := strings.ToLower(text)
	switch {
	case t == "timeout" || strings.Contains(t, "timeout"):
		return "timeout"
	case strings.Contains(t, "no such host"):
		return "address not found (DNS)"
	case strings.Contains(t, "connection refused"):
		return "connection refused"
	case strings.Contains(t, "connection reset"):
		return "connection reset"
	case strings.Contains(t, "certificate") || strings.Contains(t, "tls"):
		return "secure connection (TLS) failed"
	case strings.Contains(t, "network is unreachable") || strings.Contains(t, "no route"):
		return "network unreachable"
	default:
		return "network error"
	}
}

// refusedCode reads why Hacienda refused the login (pure, tested).
func refusedCode(code, description string) string {
	code = strings.ToLower(strings.TrimSpace(code))
	text := strings.ToLower(description)
	switch {
	case code == "invalid_client" || code == "unauthorized_client":
		return LoginWrongClient
	case strings.Contains(text, "temporarily"):
		return LoginAccountLocked
	case strings.Contains(text, "disabled"):
		return LoginAccountDisabled
	case strings.Contains(text, "not fully set up"):
		return LoginAccountNotReady
	default:
		return LoginBadCredentials
	}
}

// cleanAnswerText keeps a short, printable text of Hacienda's answer (pure).
func cleanAnswerText(text string) string {
	text = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, text)
	text = strings.Join(strings.Fields(text), " ")
	if runes := []rune(text); len(runes) > maxAnswerText {
		text = string(runes[:maxAnswerText]) + "…"
	}
	return text
}

// accountOf reads the account name inside Hacienda's session token, only to
// show it (the token is not checked here and never returned) (pure, tested).
func accountOf(token string) string {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return ""
	}
	payload, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return ""
	}
	var claims struct {
		Name     string `json:"name"`
		Username string `json:"preferred_username"`
	}
	if json.Unmarshal(payload, &claims) != nil {
		return ""
	}
	account := cleanAnswerText(claims.Name)
	if account == "" {
		account = cleanAnswerText(claims.Username)
	}
	if runes := []rune(account); len(runes) > 120 {
		account = string(runes[:120])
	}
	return account
}
