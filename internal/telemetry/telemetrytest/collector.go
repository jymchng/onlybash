// Package telemetrytest is an OpenTelemetry collector for tests. It listens on
// 127.0.0.1 only and reads both forms of OTLP over HTTP, without the code that
// writes them.
package telemetrytest

import (
	"compress/gzip"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// Request is what arrived.
type Request struct {
	Path   string
	Header http.Header
	Body   []byte // not compressed
}

// Collector keeps what it is sent.
type Collector struct {
	URL string
	t   testing.TB

	mu       sync.Mutex
	requests []Request
	answer   func(http.ResponseWriter, *http.Request) bool
}

// New starts a collector that takes everything.
func New(t testing.TB) *Collector {
	c := &Collector{t: t}
	s := httptest.NewServer(http.HandlerFunc(c.serve))
	c.URL = s.URL
	t.Cleanup(s.Close)
	return c
}

// Answer has f answer from now on; f returns whether what came was taken.
func (c *Collector) Answer(f func(http.ResponseWriter, *http.Request) bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.answer = f
}

func (c *Collector) serve(w http.ResponseWriter, r *http.Request) {
	in := io.Reader(r.Body)
	if r.Header.Get("Content-Encoding") == "gzip" {
		z, err := gzip.NewReader(r.Body)
		if err != nil {
			c.t.Error(err)
			return
		}
		in = z
	}
	body, _ := io.ReadAll(in)
	c.mu.Lock()
	answer := c.answer
	c.mu.Unlock()
	if answer != nil && !answer(w, r) {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.requests = append(c.requests, Request{r.URL.Path, r.Header.Clone(), body})
}

// Requests are those that were taken.
func (c *Collector) Requests() []Request {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]Request(nil), c.requests...)
}

// Text is every byte that was taken, for looking for what must not be there.
func (c *Collector) Text() string {
	var b strings.Builder
	for _, r := range c.Requests() {
		b.WriteString(r.Path)
		b.Write(r.Body)
	}
	return b.String()
}

// Point is one number.
type Point struct {
	Metric, Unit string
	Cumulative   bool
	Attrs        map[string]any
	Resource     map[string]any
	Start, End   uint64
	Value        float64
}

// Points are all numbers that were sent, in order.
func (c *Collector) Points() []Point {
	c.t.Helper()
	var out []Point
	for _, r := range c.Requests() {
		if !strings.HasSuffix(r.Path, "/metrics") {
			continue
		}
		for _, rm := range list(c.document(r, metricsRequest)["resourceMetrics"]) {
			resource := attrs(get(rm, "resource"))
			for _, sm := range list(rm["scopeMetrics"]) {
				for _, m := range list(sm["metrics"]) {
					sum := get(m, "sum")
					if sum["isMonotonic"] != true {
						c.t.Errorf("%v is not monotonic", m["name"])
					}
					for _, p := range list(sum["dataPoints"]) {
						unit, _ := m["unit"].(string)
						out = append(out, Point{Metric: m["name"].(string), Unit: unit, Cumulative: sum["aggregationTemporality"] == 2.0, Attrs: attrs(p), Resource: resource,
							Start: number(p["startTimeUnixNano"]), End: number(p["timeUnixNano"]), Value: p["asDouble"].(float64)})
					}
				}
			}
		}
	}
	return out
}

func (c *Collector) document(r Request, fields map[int]kind) (doc map[string]any) {
	c.t.Helper()
	if r.Header.Get("Content-Type") != "application/json" {
		return c.decode(r.Body, fields)
	}
	if err := json.Unmarshal(r.Body, &doc); err != nil {
		c.t.Fatalf("not JSON: %v\n%s", err, r.Body)
	}
	return doc
}

// Event is one event.
type Event struct {
	Name  string // event.name
	Attrs map[string]any
}

// Events are all events that were sent, in order.
func (c *Collector) Events() []Event {
	c.t.Helper()
	var out []Event
	for _, r := range c.Requests() {
		if !strings.HasSuffix(r.Path, "/logs") {
			continue
		}
		for _, rl := range list(c.document(r, logsRequest)["resourceLogs"]) {
			if attrs(get(rl, "resource"))["service.name"] == nil {
				c.t.Error("events without service.name")
			}
			for _, sl := range list(rl["scopeLogs"]) {
				for _, l := range list(sl["logRecords"]) {
					a := attrs(l)
					name := fmt.Sprint(a["event.name"])
					if l["eventName"] != "claude_code."+name || get(l, "body")["stringValue"] != "claude_code."+name || number(l["timeUnixNano"]) == 0 {
						c.t.Errorf("event %v", l)
					}
					out = append(out, Event{name, a})
				}
			}
		}
	}
	return out
}

// Sum adds up a metric's numbers that have all of these attributes, given as
// key, value, key, value.
func (c *Collector) Sum(metric string, with ...string) (sum float64) {
	c.t.Helper()
next:
	for _, p := range c.Points() {
		if p.Metric != metric {
			continue
		}
		for i := 0; i < len(with); i += 2 {
			if fmt.Sprint(p.Attrs[with[i]]) != with[i+1] {
				continue next
			}
		}
		sum += p.Value
	}
	return sum
}

func list(v any) []map[string]any {
	var out []map[string]any
	items, _ := v.([]any)
	for _, i := range items {
		out = append(out, i.(map[string]any))
	}
	return out
}

func get(m map[string]any, key string) map[string]any {
	v, _ := m[key].(map[string]any)
	return v
}

func number(v any) uint64 {
	n, _ := strconv.ParseUint(fmt.Sprint(v), 10, 64)
	return n
}

func attrs(m map[string]any) map[string]any {
	out := map[string]any{}
	for _, kv := range list(m["attributes"]) {
		for _, v := range get(kv, "value") {
			out[kv["key"].(string)] = v
		}
	}
	return out
}

// kind is a field of OTLP's .proto files; many says that it repeats.
type kind struct {
	name string
	typ  string // message, string, bool, int, enum, double, fixed64
	many bool
	of   map[int]kind
}

var (
	value     = map[int]kind{1: {name: "stringValue", typ: "string"}, 2: {name: "boolValue", typ: "bool"}, 3: {name: "intValue", typ: "int"}, 4: {name: "doubleValue", typ: "double"}}
	keyValue  = map[int]kind{1: {name: "key", typ: "string"}, 2: {name: "value", typ: "message", of: value}}
	dataPoint = map[int]kind{2: {name: "startTimeUnixNano", typ: "fixed64"}, 3: {name: "timeUnixNano", typ: "fixed64"}, 4: {name: "asDouble", typ: "double"},
		7: {name: "attributes", typ: "message", many: true, of: keyValue}}
	sum            = map[int]kind{1: {name: "dataPoints", typ: "message", many: true, of: dataPoint}, 2: {name: "aggregationTemporality", typ: "enum"}, 3: {name: "isMonotonic", typ: "bool"}}
	metric         = map[int]kind{1: {name: "name", typ: "string"}, 2: {name: "description", typ: "string"}, 3: {name: "unit", typ: "string"}, 7: {name: "sum", typ: "message", of: sum}}
	resource       = map[int]kind{1: {name: "attributes", typ: "message", many: true, of: keyValue}}
	scope          = map[int]kind{1: {name: "name", typ: "string"}, 2: {name: "version", typ: "string"}}
	scopeMetrics   = map[int]kind{1: {name: "scope", typ: "message", of: scope}, 2: {name: "metrics", typ: "message", many: true, of: metric}}
	resourceMetric = map[int]kind{1: {name: "resource", typ: "message", of: resource}, 2: {name: "scopeMetrics", typ: "message", many: true, of: scopeMetrics}}
	logRecord      = map[int]kind{1: {name: "timeUnixNano", typ: "fixed64"}, 11: {name: "observedTimeUnixNano", typ: "fixed64"}, 2: {name: "severityNumber", typ: "enum"},
		3: {name: "severityText", typ: "string"}, 5: {name: "body", typ: "message", of: value}, 6: {name: "attributes", typ: "message", many: true, of: keyValue}, 12: {name: "eventName", typ: "string"}}
	scopeLogs      = map[int]kind{1: {name: "scope", typ: "message", of: scope}, 2: {name: "logRecords", typ: "message", many: true, of: logRecord}}
	resourceLogs   = map[int]kind{1: {name: "resource", typ: "message", of: resource}, 2: {name: "scopeLogs", typ: "message", many: true, of: scopeLogs}}
	logsRequest    = map[int]kind{1: {name: "resourceLogs", typ: "message", many: true, of: resourceLogs}}
	metricsRequest = map[int]kind{1: {name: "resourceMetrics", typ: "message", many: true, of: resourceMetric}}
)

// decode reads protobuf into what the JSON form would give. A field that the
// message does not have fails the test.
func (c *Collector) decode(b []byte, fields map[int]kind) map[string]any {
	c.t.Helper()
	out := map[string]any{}
	uvarint := func() uint64 {
		v, n := binary.Uvarint(b)
		if n <= 0 {
			c.t.Fatalf("a broken number in %x", b)
		}
		b = b[n:]
		return v
	}
	take := func(n uint64) []byte {
		if n > uint64(len(b)) {
			c.t.Fatalf("a field is cut short")
		}
		p := b[:n]
		b = b[n:]
		return p
	}
	for len(b) > 0 {
		tag := uvarint()
		f, ok := fields[int(tag>>3)]
		wire := map[string]uint64{"message": 2, "string": 2, "bool": 0, "int": 0, "enum": 0, "double": 1, "fixed64": 1}[f.typ]
		if !ok || tag&7 != wire {
			c.t.Fatalf("field %d with wire type %d", tag>>3, tag&7)
		}
		var v any
		switch f.typ {
		case "message":
			v = c.decode(take(uvarint()), f.of)
		case "string":
			v = string(take(uvarint()))
		case "bool":
			v = uvarint() == 1
		case "int":
			v = strconv.FormatInt(int64(uvarint()), 10)
		case "enum":
			v = float64(uvarint())
		case "double":
			v = math.Float64frombits(binary.LittleEndian.Uint64(take(8)))
		case "fixed64":
			v = strconv.FormatUint(binary.LittleEndian.Uint64(take(8)), 10)
		}
		if f.many {
			items, _ := out[f.name].([]any)
			v = append(items, v)
		}
		out[f.name] = v
	}
	return out
}
