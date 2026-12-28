package telemetry

import (
	"bytes"
	"cmp"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	goruntime "runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/calls"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/netenv"
)

// scope names what made the numbers.
const scope = "onlybash"

// maxSeries is how many different sets of attributes a metric can have between
// two exports, as OpenTelemetry's own libraries limit it. What is beyond goes
// into one that says so.
const maxSeries = 2000

// Exporter gathers what happens and sends it from goroutines of its own. A nil
// one does nothing.
type Exporter struct {
	cfg      Config
	version  string
	user     string
	resource message
	client   *http.Client
	log      *slog.Logger

	ctx    context.Context // of the requests
	cancel context.CancelFunc
	stop   chan struct{}
	wg     sync.WaitGroup
	once   sync.Once

	wake chan struct{} // a batch of events is full

	mu       sync.Mutex
	since    time.Time // the start of what is in series
	series   map[string]map[string]*point
	events   []record // that wait, oldest first
	waiting  int      // their size
	dropped  int      // what did not fit, until it is logged
	sequence int
}

type point struct {
	attrs []Attr
	sum   float64
}

// Options is what Start is told besides the variables.
type Options struct {
	Version string
	// User is a random id that stands for the person (UserID).
	User string
	Log  *slog.Logger
}

// Start returns nil when nothing is to be sent: then nothing is gathered, no
// goroutine runs and no connection is made.
func Start(cfg Config, opts Options) *Exporter {
	if !cfg.On() {
		return nil
	}
	x := &Exporter{cfg: cfg, version: opts.Version, user: opts.User, log: cmp.Or(opts.Log, slog.Default()),
		stop: make(chan struct{}), wake: make(chan struct{}, 1), since: time.Now(), series: map[string]map[string]*point{}}
	res := []Attr{{"service.name", cfg.service}, {"service.version", opts.Version}, {"os.type", goruntime.GOOS}, {"host.arch", goruntime.GOARCH}}
	for _, a := range cfg.resource {
		if !has(res, a.K) {
			res = append(res, a)
		}
	}
	x.resource = message{attributes(1, res)}
	x.client = &http.Client{
		Transport: netenv.Default(),
		// The headers hold the person's key: they go to the address the
		// person named and to no other.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	x.ctx, x.cancel = context.WithCancel(context.Background())
	x.run(cfg.metrics, "metrics", x.sendMetrics, nil)
	x.run(cfg.logs, "events", x.sendEvents, x.wake)
	return x
}

func has(attrs []Attr, key string) bool {
	return slices.ContainsFunc(attrs, func(a Attr) bool { return a.K == key })
}

// run calls send at each interval, when wake says so, and once more at the end. Of failures in a
// row only the first is logged.
func (x *Exporter) run(t *target, what string, send func() error, wake <-chan struct{}) {
	if t == nil {
		return
	}
	x.wg.Go(func() {
		tick := time.NewTicker(t.every)
		defer tick.Stop()
		failed := false
		once := func() {
			err := send()
			if err != nil && !failed {
				x.log.Warn("OpenTelemetry: the collector did not take the "+what+"; the log says when it does again", "to", t.shown, "reason", t.plain(err))
			} else if err == nil && failed {
				x.log.Info("OpenTelemetry: the collector takes the "+what+" again", "to", t.shown)
			}
			failed = err != nil
		}
		for {
			select {
			case <-tick.C:
				once()
			case <-wake:
				if !failed { // one that is away is asked at each interval only
					once()
				}
			case <-x.stop:
				once()
				return
			}
		}
	})
}

// Close sends what is left. It takes no longer than the shutdown timeout,
// whatever the collector does.
func (x *Exporter) Close() {
	if x == nil {
		return
	}
	x.once.Do(func() {
		late := time.AfterFunc(x.cfg.shutdown, x.cancel)
		defer late.Stop()
		close(x.stop)
		x.wg.Wait()
		x.cancel()
	})
}

// refused is an answer that sending the same again does not change.
type refused struct{ status int }

func (r refused) Error() string {
	if r.status >= 300 && r.status < 400 {
		return fmt.Sprintf("HTTP status %d: it redirects, which is not followed", r.status)
	}
	return fmt.Sprintf("HTTP status %d", r.status)
}

// post sends one request. The answer's text is not kept: a server can repeat
// in it what it was sent.
func (x *Exporter) post(t *target, m message) error {
	body, kind := []byte(nil), "application/x-protobuf"
	if t.json {
		body, kind = appendJSON(nil, m), "application/json"
	} else {
		body = appendProto(nil, m)
	}
	ctx, cancel := context.WithTimeout(x.ctx, t.timeout)
	defer cancel()
	if t.gzip {
		var z bytes.Buffer
		w := gzip.NewWriter(&z)
		_, _ = w.Write(body)
		_ = w.Close()
		body = z.Bytes()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.url, bytes.NewReader(body))
	if err != nil {
		return refused{}
	}
	for k, v := range t.headers {
		req.Header[k] = v
	}
	calls.SetHeader(req.Header, "Content-Type", kind)
	calls.SetHeader(req.Header, "User-Agent", "onlybash/"+x.version)
	if t.gzip {
		calls.SetHeader(req.Header, "Content-Encoding", "gzip")
	}
	resp, err := x.client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	switch resp.StatusCode {
	case http.StatusTooManyRequests, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout: // OTLP: send it again
		return errs.Errorf("HTTP status %d", resp.StatusCode)
	}
	if resp.StatusCode/100 != 2 {
		return refused{resp.StatusCode}
	}
	return nil
}

// plain is err for the log: without the address, which can hold a key, and
// without anything the headers hold.
func (t *target) plain(err error) string {
	var u *url.Error
	if errors.As(err, &u) {
		err = u.Err
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return "it did not answer in time"
	}
	text := err.Error()
	secrets := []string{t.url}
	for _, vs := range t.headers {
		for _, v := range vs {
			secrets = append(secrets, v)
			if _, key, ok := strings.Cut(v, " "); ok { // Bearer KEY
				secrets = append(secrets, key)
			}
		}
	}
	for _, s := range secrets {
		if s != "" {
			text = strings.ReplaceAll(text, s, "…")
		}
	}
	return text
}

// add counts v for a metric.
func (x *Exporter) add(metric string, v float64, attrs []Attr) {
	if x == nil || x.cfg.metrics == nil || v <= 0 {
		return
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	x.addPoint(metric, v, attrs)
}

func (x *Exporter) addPoint(metric string, v float64, attrs []Attr) {
	points := x.series[metric]
	if points == nil {
		points = map[string]*point{}
		x.series[metric] = points
	}
	key := seriesKey(attrs)
	p := points[key]
	if p == nil {
		if len(points) >= maxSeries {
			attrs = []Attr{{"otel.metric.overflow", true}}
			key = seriesKey(attrs)
			p = points[key]
		}
		if p == nil {
			p = &point{attrs: attrs}
			points[key] = p
		}
	}
	p.sum += v
}

func seriesKey(attrs []Attr) string {
	var b strings.Builder
	for _, a := range attrs { // always added in the same order
		fmt.Fprintf(&b, "%s\x00%v\x00", a.K, a.V)
	}
	return b.String()
}

// sendMetrics sends what was counted since the last time (or, when the
// collector wants totals, since the start). What a collector that is away did
// not get is sent with the next.
func (x *Exporter) sendMetrics() error {
	now := time.Now()
	x.mu.Lock()
	taken, since := x.series, x.since
	if len(taken) == 0 {
		if !x.cfg.cumulative {
			x.since = now
		}
		x.mu.Unlock()
		return nil
	}
	req := x.metricsRequest(taken, since, now)
	if !x.cfg.cumulative {
		x.series, x.since = map[string]map[string]*point{}, now
	}
	x.mu.Unlock()

	err := x.post(x.cfg.metrics, req)
	if err == nil || x.cfg.cumulative || errors.As(err, new(refused)) {
		return err
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	x.since = since
	for metric, points := range taken {
		for _, p := range points {
			x.addPoint(metric, p.sum, p.attrs)
		}
	}
	return err
}

func (x *Exporter) metricsRequest(series map[string]map[string]*point, since, now time.Time) message {
	temporality := enum(1) // delta
	if x.cfg.cumulative {
		temporality = 2
	}
	var metrics []message
	for _, d := range described {
		var points []message
		for _, p := range series[d.name] {
			points = append(points, message{attributes(7, p.attrs), {2, "startTimeUnixNano", fixed(since.UnixNano())},
				{3, "timeUnixNano", fixed(now.UnixNano())}, {4, "asDouble", p.sum}})
		}
		if len(points) == 0 {
			continue
		}
		m := message{{1, "name", d.name}, {2, "description", d.text}}
		if d.unit != "" {
			m = append(m, field{3, "unit", d.unit})
		}
		metrics = append(metrics, append(m, field{7, "sum", message{{1, "dataPoints", points}, {2, "aggregationTemporality", temporality}, {3, "isMonotonic", true}}}))
	}
	return message{{1, "resourceMetrics", []message{{{1, "resource", x.resource}, {2, "scopeMetrics", []message{{
		{1, "scope", message{{1, "name", scope}, {2, "version", x.version}}}, {2, "metrics", metrics}}}}}}}}
}
