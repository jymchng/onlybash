// Package steadytest keeps tests from failing on a slow or busy machine, or
// because of the tests beside them. Only tests import it.
package steadytest

import (
	"math"
	"net/http"
	"runtime"
	"slices"
	"testing"
	"time"
)

// Allocated is what one call of f allocates: how often, and how many bytes.
// Unlike its time, this does not depend on the machine. It takes the lowest of
// three tries, as other goroutines allocate too. The test must not be parallel.
//
// With -race a sync.Pool, such as the one of fmt, loses by chance one in four
// of what is put back, and the next call makes it anew. There it is what a call
// allocates when nothing is lost, the lowest tenth: the mean counts the losses,
// and so does the call in the middle once f uses three pools. Without -race work
// that only some calls do counts, too.
func Allocated(f func()) (count, bytes uint64) {
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(1))
	f() // what only the first call allocates does not count
	if race {
		return lowTenth(f)
	}
	const runs = 20
	count, bytes = math.MaxUint64, math.MaxUint64
	for range 3 {
		n, b := allocated(f, runs)
		count, bytes = min(count, n/runs), min(bytes, b/runs)
	}
	return count, bytes
}

func lowTenth(f func()) (count, bytes uint64) {
	counts, sizes := make([]uint64, 101), make([]uint64, 101)
	for i := range counts {
		counts[i], sizes[i] = allocated(f, 1)
	}
	slices.Sort(counts)
	slices.Sort(sizes)
	return counts[10], sizes[10]
}

func allocated(f func(), runs int) (count, bytes uint64) {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	for range runs {
		f()
	}
	runtime.ReadMemStats(&after)
	return after.Mallocs - before.Mallocs, after.TotalAlloc - before.TotalAlloc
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
