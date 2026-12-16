package blhaciendaapi

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
)

// TestOneLoginAtATime: many sendings of one company at the same moment make
// ONE login to Hacienda and share its token (invsys #37).
func TestOneLoginAtATime(t *testing.T) {
	f := &fakeHacienda{}
	useFake(t, f)
	var wg sync.WaitGroup
	var failures int32
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if token, err := Token(goodCreds); err != nil || token != "tok-xxx" {
				atomic.AddInt32(&failures, 1)
			}
		}()
	}
	wg.Wait()
	if failures != 0 || atomic.LoadInt32(&f.logins) != 1 {
		t.Fatalf("want 1 login and 20 tokens, got %d logins and %d failures", f.logins, failures)
	}
}

// TestRefusedLoginIsRemembered: a wrong password is sent to Hacienda once,
// not once per waiting document; a new password is tried at once.
func TestRefusedLoginIsRemembered(t *testing.T) {
	f := &fakeHacienda{}
	useFake(t, f)
	bad := goodCreds
	bad.Password = "wrong"
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := Token(bad); !errors.Is(err, ErrBadCredentials) {
				t.Errorf("want ErrBadCredentials, got %v", err)
			}
		}()
	}
	wg.Wait()
	if n := atomic.LoadInt32(&f.logins); n != 1 {
		t.Fatalf("a refused password must reach Hacienda once, got %d logins", n)
	}
	if _, err := Token(goodCreds); err != nil || atomic.LoadInt32(&f.logins) != 2 {
		t.Fatalf("the right password is tried at once: %v (logins %d)", err, f.logins)
	}
}
