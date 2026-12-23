// Package steadytest keeps tests from failing on a slow or busy machine, or
// because of the tests beside them. Only tests import it.
package steadytest

import (
	"math"
	"net/http"
	"testing"
	"time"
)

const (
	// tryTime is the least one try takes: Windows counts processor time in
	// steps of 16 ms.
	tryTime = 60 * time.Millisecond
	// minTries are always timed; up to maxRounds follow while the ratio is
	// over the limit.
	minTries, maxRounds = 3, 6
)

// Ratio fails the test when one call of work takes more than limit times as
// long as one of base. It counts the processor time of this process, and the
// best of several tries: other programs, and a host that takes the processor
// away, do not count. So the test must not be parallel, and neither function
// may keep state that makes its next call cheaper or dearer.
func Ratio(t testing.TB, what string, limit float64, work, base func()) {
	t.Helper()
	if got := ratio(limit, work, base); got > limit {
		t.Errorf("%s: %.2f times as long, limit %.2f", what, got, limit)
	} else {
		t.Logf("%s: %.2f times as long, limit %.2f", what, got, limit)
	}
}

func ratio(limit float64, work, base func()) float64 {
	w, b := calibrate(work), calibrate(base)
	for i := 0; i < maxRounds && w.best > limit*b.best; i++ {
		w.try()
		b.try()
	}
	return w.best / b.best
}

// timed is work timed several times, n calls at a time; best is per call.
type timed struct {
	f    func()
	n    int
	best float64
}

func (t *timed) try() {
	start := cpuTime()
	for range t.n {
		t.f()
	}
	t.best = min(t.best, float64(cpuTime()-start)/float64(t.n))
}

// calibrate finds how many calls fill a try and times them. Each of the tries
// has to be long enough: one that looks long by chance would settle on too few
// calls to measure.
func calibrate(f func()) *timed {
	t := &timed{f: f}
	for t.n = 1; ; t.n *= 2 {
		t.best = math.Inf(1)
		for range minTries {
			t.try()
			if t.best*float64(t.n) < float64(tryTime) {
				break
			}
		}
		if t.best*float64(t.n) >= float64(tryTime) {
			return t
		}
	}
}

// Within fails the test when f takes longer than limit in each of three tries.
// It is for a wait that must end early, such as a stopped command: a pause of
// the machine can make one try late, but not all of them.
func Within(t testing.TB, what string, limit time.Duration, f func()) {
	t.Helper()
	best := time.Duration(math.MaxInt64)
	for range 3 {
		start := time.Now()
		f()
		if best = min(best, time.Since(start)); best <= limit {
			return
		}
	}
	t.Errorf("%s took %v at best, limit %v", what, best, limit)
}

// SeparateConnections keeps a parallel test's server from breaking the
// requests of another test. It is for TestMain.
//
// httptest.Server.Close closes the idle connections of http.DefaultTransport,
// which most clients share. After a response without a body (a 202) the
// transport calls the connection idle just before it hands the response over,
// so a Close at that moment fails a request that was answered: "http:
// CloseIdleConnections called". A connection that is not kept is never idle.
func SeparateConnections() {
	http.DefaultTransport.(*http.Transport).DisableKeepAlives = true
}
