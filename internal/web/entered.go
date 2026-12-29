package web

import (
	"net/http"
	"sync"
	"time"
)

// againLife is how long the answer to a sign-in can be asked for again.
const againLife = time.Minute

// entered remembers for a moment who signed in with which code, for a page
// whose answer was lost: by a reload, or on a bad connection. The page has
// made a secret of its own for its try, so that somebody who only knows the
// used code gets nothing.
type entered struct {
	mu   sync.Mutex
	list []lately
}

type lately struct {
	code, attempt string // hashed
	device        Device
	cookie, key   string
	until         time.Time
}

// signIn uses up the code, or finds the answer to the same try.
func (e *entered) signIn(devices *Devices, code, attempt, name string) (Device, string, string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	now := time.Now()
	kept := e.list[:0]
	for _, x := range e.list {
		if now.Before(x.until) {
			kept = append(kept, x)
		}
	}
	clear(e.list[len(kept):])
	e.list = kept
	d, cookie, key, err := devices.signIn(code, name)
	if attempt == "" {
		return d, cookie, key, err
	}
	if err == nil {
		e.list = append(e.list, lately{code: hashed(code), attempt: hashed(attempt), device: d, cookie: cookie, key: key, until: now.Add(againLife)})
		return d, cookie, key, nil
	}
	for _, x := range e.list {
		if same(x.code, code) && same(x.attempt, attempt) && devices.signedIn(x.device.ID) {
			return x.device, x.cookie, x.key, nil
		}
	}
	return d, "", "", err
}

// checkAttempt is for a secret that is none.
func checkAttempt(s string) error {
	if s != "" && (!validID(s) || len(s) < 32 || len(s) > 64) {
		return refuse(http.StatusBadRequest, "invalid_request", "attempt is 32 to 64 letters and digits.")
	}
	return nil
}
