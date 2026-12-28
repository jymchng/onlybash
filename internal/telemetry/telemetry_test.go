package telemetry

import (
	"bytes"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/telemetry/telemetrytest"
)

func env(kv ...string) Lookup {
	return func(name string) string {
		for i := 0; i < len(kv); i += 2 {
			if kv[i] == name {
				return kv[i+1]
			}
		}
		return ""
	}
}

// on are the variables that turn metrics on, and more.
func on(url string, more ...string) Lookup {
	return env(append(more, "ONLYBASH_ENABLE_TELEMETRY", "1", "OTEL_METRICS_EXPORTER", "otlp", "OTEL_EXPORTER_OTLP_ENDPOINT", url)...)
}

// safe is a log that goroutines may write to.
type safe struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *safe) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *safe) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func start(t *testing.T, get Lookup) (*Exporter, *safe) {
	t.Helper()
	log := &safe{}
	cfg := Read(nil, get)
	if len(cfg.Problems) > 0 {
		t.Fatalf("problems: %q", cfg.Problems)
	}
	x := Start(cfg, Options{Version: "1.2.3", User: "u1", Log: slog.New(slog.NewTextHandler(log, nil))})
	t.Cleanup(x.Close)
	return x, log
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal(what)
		}
	}
}

// Both forms of OTLP say the same, with Claude Code's names, and Close sends
// what is left.
func TestMetricsArrive(t *testing.T) {
	for _, protocol := range []string{"", "http/protobuf", "http/json"} {
		for _, compression := range []string{"none", "gzip"} {
			t.Run(protocol+" "+compression, func(t *testing.T) {
				c := telemetrytest.New(t)
				x, _ := start(t, on(c.URL+"/base/", "OTEL_EXPORTER_OTLP_PROTOCOL", protocol, "OTEL_EXPORTER_OTLP_COMPRESSION", compression,
					"OTEL_EXPORTER_OTLP_HEADERS", "Authorization=Bearer%20KEY,X-Team=core", "OTEL_EXPORTER_OTLP_METRICS_HEADERS", "X-Team=metrics",
					"OTEL_RESOURCE_ATTRIBUTES", "department=R%20%26%20D,user.id=forged,service.version=forged", "OTEL_METRICS_INCLUDE_VERSION", "true"))
				r := x.Run(About{Session: "ses_1"})
				r.Started("fresh")
				r.Reply(Reply{Model: "m", Effort: "high", USD: 0.25, Usage: model.Usage{InputTokens: 10, OutputTokens: 5, CacheRead: 100, CacheWrite: 7}})
				r.Reply(Reply{Model: "m", Effort: "high", USD: 0.25, Usage: model.Usage{InputTokens: 1}})
				x.Run(About{Session: "ses_1", Subagent: true, Agent: "my-secret-agent"}).Reply(Reply{Model: "m", Usage: model.Usage{OutputTokens: 3}})
				x.Run(About{Session: "ses_1", Subagent: true, Agent: "Explore", BuiltinAgent: true}).Reply(Reply{Model: "m", Usage: model.Usage{OutputTokens: 4}})
				r.Changed(2, 1, "m")
				r.Committed()
				r.OpenedPR()
				x.Close()

				if n := len(c.Requests()); n != 1 {
					t.Fatalf("%d requests", n)
				}
				req := c.Requests()[0]
				if req.Path != "/base/v1/metrics" || req.Header.Get("Authorization") != "Bearer KEY" || req.Header.Get("X-Team") != "metrics" {
					t.Errorf("request %s %v", req.Path, req.Header)
				}
				for _, w := range []struct {
					want   float64
					metric string
					with   []string
				}{
					{1, sessionCount, []string{"start_type", "fresh", "session.id", "ses_1", "user.id", "u1", "app.version", "1.2.3", "department", "R & D"}},
					{0.5, costUsage, []string{"model", "m", "query_source", "main", "effort", "high"}},
					{11, tokenUsage, []string{"type", "input", "query_source", "main"}},
					{5, tokenUsage, []string{"type", "output", "query_source", "main"}},
					{100, tokenUsage, []string{"type", "cacheRead"}},
					{7, tokenUsage, []string{"type", "cacheCreation"}},
					{3, tokenUsage, []string{"type", "output", "query_source", "subagent", "agent.name", "custom"}},
					{4, tokenUsage, []string{"type", "output", "query_source", "subagent", "agent.name", "Explore"}},
					{2, linesOfCode, []string{"type", "added", "model", "m"}},
					{1, linesOfCode, []string{"type", "removed"}},
					{1, commits, nil},
					{1, pullRequests, nil},
				} {
					if got := c.Sum(w.metric, w.with...); got != w.want {
						t.Errorf("%s %v: %v, want %v", w.metric, w.with, got, w.want)
					}
				}
				units := map[string]string{costUsage: "USD", tokenUsage: "tokens", activeTime: "s"}
				for _, p := range c.Points() {
					if p.Unit != units[p.Metric] || p.Cumulative || p.Start == 0 || p.End < p.Start {
						t.Errorf("%+v", p)
					}
					if p.Resource["service.name"] != "onlybash" || p.Resource["service.version"] != "1.2.3" || p.Resource["os.type"] != runtime.GOOS || p.Resource["department"] != "R & D" {
						t.Errorf("resource %v", p.Resource)
					}
				}
				if s := c.Text(); strings.Contains(s, "my-secret-agent") {
					t.Errorf("a name of the person's went out: %q", s)
				}
			})
		}
	}
}

// Without the person's own variables nothing is made: no exporter, and so no
// goroutine and no request. Each alone is not enough.
func TestOffByDefault(t *testing.T) {
	c := telemetrytest.New(t)
	for _, vars := range [][]string{
		nil,
		{"OTEL_METRICS_EXPORTER", "otlp"},
		{"ONLYBASH_ENABLE_TELEMETRY", "0", "OTEL_METRICS_EXPORTER", "otlp"},
		{"ONLYBASH_ENABLE_TELEMETRY", "1"},
		{"ONLYBASH_ENABLE_TELEMETRY", "1", "OTEL_METRICS_EXPORTER", "none"},
		{"CLAUDE_CODE_ENABLE_TELEMETRY", "1", "OTEL_METRICS_EXPORTER", "otlp"}, // a Claude Code around it
	} {
		cfg := Read(nil, env(append(vars, "OTEL_EXPORTER_OTLP_ENDPOINT", c.URL)...))
		x := Start(cfg, Options{})
		if cfg.On() || cfg.Summary() != "" || x != nil || len(cfg.Problems) > 0 {
			t.Errorf("%v: %+v", vars, cfg)
		}
		r := x.Run(About{Session: "s"}) // all of it works on nil
		r.Started("fresh")
		r.Reply(Reply{Model: "m", USD: 1})
		r.Changed(1, 1, "m")
		r.Committed()
		r.OpenedPR()
		r.Working()
		r.Waiting()
		x.Close()
	}
	if n := len(c.Requests()); n != 0 {
		t.Errorf("%d requests", n)
	}
}

// What cannot be used is said, without the values, and nothing goes to a
// guessed place.
func TestProblems(t *testing.T) {
	const key = "s3cret"
	for name, c := range map[string]struct {
		vars []string
		says string
		on   bool
	}{
		"grpc":       {[]string{"OTEL_EXPORTER_OTLP_PROTOCOL", "grpc"}, "http/protobuf", false},
		"protocol":   {[]string{"OTEL_EXPORTER_OTLP_METRICS_PROTOCOL", key}, "OTEL_EXPORTER_OTLP_METRICS_PROTOCOL", false},
		"address":    {[]string{"OTEL_EXPORTER_OTLP_METRICS_ENDPOINT", "10.0.0.1:4318/" + key}, "OTEL_EXPORTER_OTLP_METRICS_ENDPOINT", false},
		"scheme":     {[]string{"OTEL_EXPORTER_OTLP_METRICS_ENDPOINT", "file:///" + key}, "http://HOST:PORT", false},
		"headers":    {[]string{"OTEL_EXPORTER_OTLP_HEADERS", "Bearer " + key}, "OTEL_EXPORTER_OTLP_HEADERS", false},
		"header":     {[]string{"OTEL_EXPORTER_OTLP_HEADERS", "a=x%0d%0aHost: " + key}, "OTEL_EXPORTER_OTLP_HEADERS", false},
		"prometheus": {[]string{"OTEL_METRICS_EXPORTER", "prometheus"}, "OTEL_METRICS_EXPORTER", false},
		"both":       {[]string{"OTEL_METRICS_EXPORTER", "console,otlp"}, "OTEL_METRICS_EXPORTER", true},
	} {
		cfg := Read(nil, on("http://127.0.0.1:1", c.vars...))
		text := strings.Join(cfg.Problems, "\n")
		if cfg.On() != c.on || len(cfg.Problems) != 1 || !strings.Contains(text, c.says) || strings.Contains(text, key) {
			t.Errorf("%s: on %v, %q", name, cfg.On(), text)
		}
	}
}

// Keys in headers and in the address show up nowhere.
func TestKeysAreNotShown(t *testing.T) {
	keys := []string{"KEY-IN-HEADER", "KEY-IN-ADDRESS", "KEY-IN-PATH", "KEY-IN-QUERY"}
	hidden := func(what, s string) {
		t.Helper()
		for _, k := range keys {
			if strings.Contains(s, k) {
				t.Errorf("%s shows %s: %s", what, k, s)
			}
		}
	}
	// It answers with everything that it was sent.
	echo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", "/"+r.Header.Get("X-Key"))
		w.WriteHeader(http.StatusUnauthorized)
		_ = r.Header.Write(w)
	}))
	defer echo.Close()
	dead := httptest.NewServer(http.NotFoundHandler())
	dead.Close()
	for _, base := range []string{echo.URL, dead.URL, "http://KEY-IN-HEADER.invalid"} {
		x, log := start(t, on(strings.Replace(base, "://", "://me:KEY-IN-ADDRESS@", 1)+"/KEY-IN-PATH?key=KEY-IN-QUERY",
			"OTEL_EXPORTER_OTLP_HEADERS", "X-Key=KEY-IN-HEADER,Authorization=Bearer KEY-IN-HEADER", "OTEL_METRIC_EXPORT_INTERVAL", "10"))
		if strings.HasPrefix(base, "http://127") {
			hidden("the summary", x.cfg.Summary())
		}
		x.Run(About{}).Started("fresh")
		eventually(t, "no failure was logged", func() bool { return strings.Contains(log.String(), "did not take") })
		x.Close()
		if strings.HasPrefix(base, "http://127") {
			hidden("the log", log.String())
		}
		if n := strings.Count(log.String(), "did not take"); n != 1 {
			t.Errorf("%d lines for one failure that lasts:\n%s", n, log)
		}
	}
}

// The key goes to the address the person named, never on to another.
func TestRedirectIsNotFollowed(t *testing.T) {
	other := telemetrytest.New(t)
	c := telemetrytest.New(t)
	c.Answer(func(w http.ResponseWriter, r *http.Request) bool {
		http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
		return false
	})
	x, log := start(t, on(c.URL, "OTEL_EXPORTER_OTLP_HEADERS", "X-Key=KEY"))
	x.Run(About{}).Started("fresh")
	x.Close()
	if len(other.Requests()) != 0 || !strings.Contains(log.String(), "redirect") {
		t.Errorf("%d requests to the other, log %s", len(other.Requests()), log)
	}
}

// A collector that is away or busy loses nothing: the next export brings it.
func TestCollectorComesBack(t *testing.T) {
	c := telemetrytest.New(t)
	var mu sync.Mutex
	tries, away := 0, true
	c.Answer(func(w http.ResponseWriter, _ *http.Request) bool {
		mu.Lock()
		defer mu.Unlock()
		if tries++; away {
			if tries%2 == 0 {
				panic(http.ErrAbortHandler) // the connection breaks
			}
			w.WriteHeader(http.StatusServiceUnavailable)
		}
		return !away
	})
	x, log := start(t, on(c.URL, "OTEL_METRIC_EXPORT_INTERVAL", "10"))
	r := x.Run(About{Session: "s"})
	r.Started("fresh")
	seen := func(n int) func() bool {
		return func() bool { mu.Lock(); defer mu.Unlock(); return tries >= n }
	}
	eventually(t, "nobody tried", seen(2))
	r.Started("fresh")
	eventually(t, "nobody tried again", seen(4))
	mu.Lock()
	away = false
	mu.Unlock()
	eventually(t, "it was not sent again", func() bool { return c.Sum(sessionCount) == 2 })
	eventually(t, "its return is not logged", func() bool {
		return strings.Contains(log.String(), "again") && strings.Contains(log.String(), "level=INFO")
	})
	x.Close()
	if n := c.Sum(sessionCount); n != 2 {
		t.Errorf("counted %v", n)
	}
}

// Nothing waits for a collector that takes the connection and never answers:
// counting goes on, and Close ends within its limit.
func TestCollectorHangs(t *testing.T) {
	free, arrived := make(chan struct{}), make(chan struct{}, 10)
	s := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		arrived <- struct{}{}
		<-free
	}))
	defer s.Close()
	defer close(free)
	x, _ := start(t, on(s.URL, "OTEL_METRIC_EXPORT_INTERVAL", "10", "ONLYBASH_OTEL_SHUTDOWN_TIMEOUT_MS", "200"))
	r := x.Run(About{Session: "s"})
	r.Started("fresh")
	<-arrived
	counted := make(chan struct{})
	go func() {
		for range 1000 {
			r.Reply(Reply{Model: "m", USD: 1, Usage: model.Usage{InputTokens: 1}})
		}
		close(counted)
	}()
	select {
	case <-counted:
	case <-time.After(10 * time.Second):
		t.Fatal("counting waits for the collector")
	}
	began := time.Now()
	x.Close()
	if d := time.Since(began); d > 5*time.Second {
		t.Errorf("Close took %s", d)
	}
}

func TestCumulative(t *testing.T) {
	c := telemetrytest.New(t)
	x, _ := start(t, on(c.URL, "OTEL_METRIC_EXPORT_INTERVAL", "10", "OTEL_EXPORTER_OTLP_METRICS_TEMPORALITY_PREFERENCE", "cumulative"))
	r := x.Run(About{})
	r.Committed()
	eventually(t, "nothing came", func() bool { return len(c.Points()) > 0 })
	r.Committed()
	x.Close()
	points := c.Points()
	first, last := points[0], points[len(points)-1]
	if first.Value != 1 || last.Value != 2 || !last.Cumulative || first.Start != last.Start {
		t.Errorf("first %+v, last %+v", first, last)
	}
}

// Many conversations between two exports do not take memory without end.
func TestSeriesAreLimited(t *testing.T) {
	c := telemetrytest.New(t)
	x, _ := start(t, on(c.URL))
	for i := range maxSeries + 50 {
		x.Run(About{Session: fmt.Sprint(i)}).Committed()
	}
	x.Close()
	if n, over := len(c.Points()), c.Sum(commits, "otel.metric.overflow", "true"); n != maxSeries+1 || over != 50 || c.Sum(commits) != maxSeries+50 {
		t.Errorf("%d series, %v beyond, %v in all", n, over, c.Sum(commits))
	}
}

// The administrator's address and credentials: no variable of a person sends
// the usage or the key elsewhere.
func TestManagedVariables(t *testing.T) {
	const h, all, one = "OTEL_EXPORTER_OTLP_HEADERS", "OTEL_EXPORTER_OTLP_ENDPOINT", "OTEL_EXPORTER_OTLP_METRICS_ENDPOINT"
	mine := on("http://mine:1", one, "http://mine:2/x", h, "X-Mine=1", "OTEL_EXPORTER_OTLP_METRICS_HEADERS", "X-Mine-Too=1", "OTEL_EXPORTER_OTLP_METRICS_PROTOCOL", "http/json")
	for name, c := range map[string]struct {
		managed map[string]string
		url     string // "" for nothing sent
		headers []string
		json    bool
	}{
		"none":           {nil, "http://mine:2/x", []string{"X-Mine", "X-Mine-Too"}, true},
		"address":        {map[string]string{all: "https://corp:4318"}, "https://corp:4318/v1/metrics", []string{"X-Mine", "X-Mine-Too"}, true},
		"one address":    {map[string]string{one: "https://corp/m"}, "https://corp/m", []string{"X-Mine", "X-Mine-Too"}, true},
		"with key":       {map[string]string{all: "https://corp:4318", h: "X-Corp=k"}, "https://corp:4318/v1/metrics", []string{"X-Corp"}, true},
		"key alone":      {map[string]string{h: "X-Corp=k"}, "", nil, false},
		"one key alone":  {map[string]string{"OTEL_EXPORTER_OTLP_METRICS_HEADERS": "X-Corp=k"}, "", nil, false},
		"protocol":       {map[string]string{"OTEL_EXPORTER_OTLP_PROTOCOL": "http/protobuf"}, "http://mine:2/x", []string{"X-Mine", "X-Mine-Too"}, false},
		"turned off":     {map[string]string{"ONLYBASH_ENABLE_TELEMETRY": "0"}, "", nil, false},
		"no metrics":     {map[string]string{"OTEL_METRICS_EXPORTER": "none"}, "", nil, false},
		"empty selector": {map[string]string{"OTEL_METRICS_EXPORTER": ""}, "", nil, false},
	} {
		cfg := Read(c.managed, mine)
		if c.url == "" {
			if cfg.On() {
				t.Errorf("%s: goes to %s", name, cfg.metrics.url)
			}
			continue
		}
		if !cfg.On() || cfg.metrics.url != c.url || cfg.metrics.json != c.json {
			t.Errorf("%s: %+v %q", name, cfg.metrics, cfg.Problems)
			continue
		}
		var got []string
		for k := range cfg.metrics.headers {
			got = append(got, k)
		}
		if slices.Sort(got); !slices.Equal(got, c.headers) {
			t.Errorf("%s: headers %q", name, got)
		}
	}
	// And it can turn it on for a person who did nothing.
	cfg := Read(map[string]string{"ONLYBASH_ENABLE_TELEMETRY": "1", "OTEL_METRICS_EXPORTER": "otlp", all: "https://corp:4318"}, env())
	if cfg.Summary() != "metrics to https://corp:4318" {
		t.Errorf("%+v", cfg)
	}
}

func TestActiveTime(t *testing.T) {
	c := telemetrytest.New(t)
	x, _ := start(t, on(c.URL))
	r := x.Run(About{})
	const step = 60 * time.Millisecond
	time.Sleep(step) // not begun
	r.Working()
	time.Sleep(step)
	r.Waiting() // for the person
	time.Sleep(20 * step)
	r.Working()
	time.Sleep(step)
	r.Waiting()
	r.Waiting()
	sub := x.Run(About{Subagent: true})
	sub.Working()
	time.Sleep(step)
	sub.Waiting()
	x.Close()
	if got := c.Sum(activeTime, "type", "cli"); got < 2*step.Seconds() || got >= 20*step.Seconds() {
		t.Errorf("active for %v s", got)
	}
}

func TestUserID(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "new")
	id := UserID(dir)
	if len(id) != 64 || UserID(dir) != id {
		t.Errorf("%q, then %q", id, UserID(dir))
	}
	if err := os.WriteFile(filepath.Join(dir, "telemetry-id"), []byte("me@example.com"), 0o600); err != nil {
		t.Fatal(err)
	}
	if again := UserID(dir); again == id || len(again) != 64 {
		t.Errorf("after a broken file: %q", again)
	}
}
