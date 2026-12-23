// Package steadytest keeps tests from failing on a slow or busy machine, or
// because of the tests beside them. Only tests import it.
package steadytest

import (
	"math"
	"net/http"
	"runtime"
	"testing"
	"time"
)

// Allocated is what one call of f allocates: how often, and how many bytes.
// Unlike its time, this does not depend on the machine. It takes the lowest of
// three tries, as other goroutines allocate too. The test must not be parallel.
func Allocated(f func()) (count, bytes uint64) {
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(1))
	const runs = 20
	f() // what only the first call allocates does not count
	count, bytes = math.MaxUint64, math.MaxUint64
	for range 3 {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		for range runs {
			f()
		}
		runtime.ReadMemStats(&after)
		count = min(count, (after.Mallocs-before.Mallocs)/runs)
		bytes = min(bytes, (after.TotalAlloc-before.TotalAlloc)/runs)
	}
	return count, bytes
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
