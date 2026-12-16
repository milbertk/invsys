package blhaciendaapi

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Hacienda API login (invsys #18, 2026-12-02).
//
// Hacienda gives a token (OpenID Connect, "password" grant) for the ATV API
// user and password of the company:
//
//	POST {tokenUrl}  grant_type=password&client_id={clientId}&username=...&password=...
//	-> {"access_token": "...", "expires_in": 300, ...}
//
// The token is kept in memory until it is about to expire, so Hacienda is
// not asked for a new one on every call. invsys #37: only ONE login per user
// at a time (the other sendings of that company wait for its token), and a
// refused user / password is remembered for a minute, so a burst of
// documents never sends the same wrong password many times (that could lock
// the ATV user). The password is never written to
// the logs or to the tracking.

// Credentials of a company for the Hacienda API (its ATV API user).
type Credentials struct {
	Environment string // SANDBOX | PRODUCTION
	Username    string
	Password    string // decrypted only in memory
}

var (
	// ErrBadCredentials: Hacienda refused the ATV API user or password.
	ErrBadCredentials = errors.New("Hacienda refused the ATV API user or password saved in Company configuration")
	// ErrUnavailable: Hacienda did not answer (network, timeout or a Hacienda error).
	ErrUnavailable = errors.New("Hacienda is not answering right now; try again in a few minutes")
	// ErrNotAllowed: Hacienda answered 403 for this query.
	ErrNotAllowed = errors.New("Hacienda did not allow this query for the ATV API user of the company")
)

const (
	apiTimeout      = 15 * time.Second
	tokenMargin     = 30 * time.Second // ask for a new token a bit before it expires
	tokenMinimumTTL = 10 * time.Second
	maxAnswerBytes  = 2 << 20 // 2 MB: a status answer is a few KB
)

type cachedToken struct {
	value   string
	expires time.Time
}

var (
	// apiHTTP is the client for the Hacienda API (tests use the fake server client).
	apiHTTP = &http.Client{Timeout: apiTimeout}
	apiNow  = time.Now

	tokenMu    sync.Mutex
	tokenCache = map[string]cachedToken{}

	// invsys #37: one login at a time per user, and refused logins.
	loginLocks   sync.Map // tokenCacheKey -> *sync.Mutex
	refusedMu    sync.Mutex
	refusedUntil = map[string]time.Time{}
)

// refusedLoginWait: a refused user / password is not tried again during this time.
const refusedLoginWait = time.Minute

// loginLock returns the lock of one ATV user (same key as the token).
func loginLock(key string) *sync.Mutex {
	lock, _ := loginLocks.LoadOrStore(key, &sync.Mutex{})
	return lock.(*sync.Mutex)
}

// cachedTokenFor returns a valid token from memory.
func cachedTokenFor(key string, now time.Time) (string, bool) {
	tokenMu.Lock()
	defer tokenMu.Unlock()
	if t, ok := tokenCache[key]; ok && now.Before(t.expires) {
		return t.value, true
	}
	return "", false
}

// recentlyRefused: Hacienda refused this user / password less than a minute ago.
func recentlyRefused(key string, now time.Time) bool {
	refusedMu.Lock()
	defer refusedMu.Unlock()
	until, ok := refusedUntil[key]
	if ok && !now.Before(until) {
		delete(refusedUntil, key)
		return false
	}
	return ok
}

// ForgetRefused lets "Send now" / "Check now" (the user asked) try a refused
// user / password again at once (invsys #37).
func ForgetRefused(c Credentials) {
	refusedMu.Lock()
	delete(refusedUntil, tokenCacheKey(c))
	refusedMu.Unlock()
}

func rememberRefused(key string, now time.Time) {
	refusedMu.Lock()
	if len(refusedUntil) > 500 {
		for k, until := range refusedUntil {
			if !now.Before(until) {
				delete(refusedUntil, k)
			}
		}
	}
	refusedUntil[key] = now.Add(refusedLoginWait)
	refusedMu.Unlock()
}

// tokenCacheKey: environment + user + a hash of the password, so a changed
// password gets a new token (the password itself is not kept as a key).
func tokenCacheKey(c Credentials) string {
	sum := sha256.Sum256([]byte(c.Password))
	return strings.ToUpper(strings.TrimSpace(c.Environment)) + "|" + strings.TrimSpace(c.Username) + "|" + hex.EncodeToString(sum[:8])
}

// Token returns a valid access token for the credentials (from memory when
// it is still valid).
func Token(c Credentials) (string, error) {
	if strings.TrimSpace(c.Username) == "" || c.Password == "" {
		return "", ErrBadCredentials
	}
	key := tokenCacheKey(c)
	if token, ok := cachedTokenFor(key, apiNow()); ok {
		return token, nil
	}
	// One login at a time for this user: the others wait and use its token.
	lock := loginLock(key)
	lock.Lock()
	defer lock.Unlock()
	now := apiNow()
	if token, ok := cachedTokenFor(key, now); ok {
		return token, nil
	}
	if recentlyRefused(key, now) {
		return "", ErrBadCredentials
	}

	status, body, err := postLogin(c)
	if err != nil {
		return "", err
	}

	switch {
	case status == http.StatusOK:
	case status == http.StatusBadRequest || status == http.StatusUnauthorized:
		rememberRefused(key, now)
		return "", ErrBadCredentials
	case status == http.StatusForbidden:
		return "", ErrNotAllowed
	default:
		return "", fmt.Errorf("%w (login answered HTTP %d)", ErrUnavailable, status)
	}

	var answer struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.Unmarshal(body, &answer); err != nil || strings.TrimSpace(answer.AccessToken) == "" {
		return "", fmt.Errorf("%w (the login answer has no token)", ErrUnavailable)
	}
	storeToken(key, answer.AccessToken, answer.ExpiresIn, now)
	return answer.AccessToken, nil
}

// storeToken keeps a token in memory until a bit before it expires.
func storeToken(key, token string, expiresIn int, now time.Time) {
	ttl := time.Duration(expiresIn)*time.Second - tokenMargin
	if ttl < tokenMinimumTTL {
		ttl = tokenMinimumTTL
	}
	tokenMu.Lock()
	if len(tokenCache) > 500 { // many companies: drop the expired tokens
		for k, t := range tokenCache {
			if !now.Before(t.expires) {
				delete(tokenCache, k)
			}
		}
	}
	tokenCache[key] = cachedToken{value: token, expires: now.Add(ttl)}
	tokenMu.Unlock()
}

// loginNetError: the Hacienda login did not answer (network or timeout).
// Same text as before invsys #48; errors.Is(err, ErrUnavailable) is true.
type loginNetError struct{ kind string }

func (e *loginNetError) Error() string { return fmt.Sprintf("%v (login: %s)", ErrUnavailable, e.kind) }
func (e *loginNetError) Unwrap() error { return ErrUnavailable }

// postLogin sends the login to Hacienda and returns its HTTP status and body
// (invsys #48: shared by Token and TestLogin, so both log in the same way).
// The password is only in the form sent to Hacienda.
func postLogin(c Credentials) (int, []byte, error) {
	endpoints, err := For(c.Environment)
	if err != nil {
		return 0, nil, err
	}
	form := url.Values{
		"grant_type": {"password"},
		"client_id":  {endpoints.ClientID},
		"username":   {strings.TrimSpace(c.Username)},
		"password":   {c.Password},
	}
	req, err := http.NewRequest(http.MethodPost, endpoints.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return 0, nil, fmt.Errorf("failed to build the Hacienda login: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := apiHTTP.Do(req)
	if err != nil {
		return 0, nil, &loginNetError{kind: safeNetError(err)}
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, maxAnswerBytes))
	return resp.StatusCode, body, nil
}

// forgetToken removes the token of the credentials (Hacienda refused it).
func forgetToken(c Credentials) {
	tokenMu.Lock()
	delete(tokenCache, tokenCacheKey(c))
	tokenMu.Unlock()
}

// safeNetError keeps only the kind of network error (never a URL with data).
func safeNetError(err error) string {
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		if urlErr.Timeout() {
			return "timeout"
		}
		return urlErr.Err.Error()
	}
	return err.Error()
}
