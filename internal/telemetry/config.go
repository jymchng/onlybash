// Package telemetry sends usage metrics and events over OpenTelemetry (OTLP over HTTP) to
// a collector of the person's own. It is off until they turn it on, sends only
// where they say, and nothing that works for them ever waits for it.
//
// The names of variables, metrics and attributes are those that Claude Code
// documents (https://code.claude.com/docs/en/monitoring-usage), so that its
// dashboards work.
package telemetry

import (
	"cmp"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/envvar"
)

// shutdownTimeout is how long the end of the program may wait.
const shutdownTimeout = "ONLYBASH_OTEL_SHUTDOWN_TIMEOUT_MS"

// Lookup returns a variable's value, "" when it is not set.
type Lookup func(name string) string

// target is where one signal goes.
type target struct {
	url     string
	shown   string // scheme and host: a path or a query can hold a key
	json    bool
	gzip    bool
	headers http.Header
	timeout time.Duration
	every   time.Duration
}

// Config is what the variables ask for.
type Config struct {
	metrics *target // nil: not sent
	logs    *target // the events

	cumulative bool
	shutdown   time.Duration
	// What an event may hold besides numbers.
	details    bool // OTEL_LOG_TOOL_DETAILS
	prompts    bool // OTEL_LOG_USER_PROMPTS
	answers    bool // OTEL_LOG_ASSISTANT_RESPONSES
	contentMax int  // of one text, in UTF-16 units

	service  string
	resource []Attr // OTEL_RESOURCE_ATTRIBUTES

	withSession, withVersion, withEntrypoint, withResource bool

	// Problems say what cannot be used, in sentences without any value that
	// could be secret.
	Problems []string
}

// On reports whether anything is sent.
func (c Config) On() bool { return c.metrics != nil || c.logs != nil }

// Summary says what goes where, "" when nothing does. It holds no header and
// of an address only the host.
func (c Config) Summary() string {
	switch {
	case c.logs == nil && c.metrics == nil:
		return ""
	case c.logs == nil:
		return "metrics to " + c.metrics.shown
	}
	events := "events" + c.texts() + " to " + c.logs.shown
	switch {
	case c.metrics == nil:
		return events
	case c.metrics.shown == c.logs.shown:
		return "metrics and " + events
	}
	return "metrics to " + c.metrics.shown + ", " + events
}

// texts says which texts the events hold: the person should see that.
func (c Config) texts() string {
	var with []string
	for _, t := range []struct {
		on   bool
		text string
	}{{c.prompts, "prompts"}, {c.answers, "answers"}, {c.details, "commands and tool arguments"}} {
		if t.on {
			with = append(with, t.text)
		}
	}
	if len(with) == 0 {
		return ""
	}
	return " (with the text of " + strings.Join(with, ", ") + ")"
}

func truthy(v string) bool {
	switch strings.ToLower(v) {
	case "", "0", "false", "no", "off":
		return false
	}
	return true
}

func falsy(v string) bool { return v != "" && !truthy(v) }

func millis(v string, otherwise time.Duration) time.Duration {
	if n, err := strconv.ParseInt(v, 10, 32); err == nil && n > 0 {
		return time.Duration(n) * time.Millisecond
	}
	return otherwise
}

// Read reads the variables. managed holds those that the administrator's
// settings set, own answers for all others (the environment, with the "env" of
// the person's settings in it).
func Read(managed map[string]string, own Lookup) Config {
	v := variables{managed: managed, own: own}
	c := Config{}
	if !truthy(v.get(envvar.EnableTelemetry)) {
		return c
	}
	c.metrics = v.target("METRICS", "metrics", &c)
	c.cumulative = strings.EqualFold(v.get("OTEL_EXPORTER_OTLP_METRICS_TEMPORALITY_PREFERENCE"), "cumulative")
	if c.metrics != nil {
		c.metrics.every = millis(v.get("OTEL_METRIC_EXPORT_INTERVAL"), time.Minute)
	}
	c.logs = v.target("LOGS", "events", &c)
	if c.logs != nil {
		c.logs.every = millis(v.get("OTEL_LOGS_EXPORT_INTERVAL"), 5*time.Second)
	}
	c.prompts = truthy(v.get("OTEL_LOG_USER_PROMPTS"))
	c.answers = c.prompts
	if s := v.get("OTEL_LOG_ASSISTANT_RESPONSES"); s != "" {
		c.answers = truthy(s)
	}
	c.contentMax = 61440
	for i, name := range []string{"ONLYBASH_OTEL_CONTENT_MAX_LENGTH", "OTEL_ATTRIBUTE_VALUE_LENGTH_LIMIT", "OTEL_LOGRECORD_ATTRIBUTE_VALUE_LENGTH_LIMIT"} {
		if n, err := strconv.Atoi(v.get(name)); err == nil && n > 0 && (i == 0 || n < c.contentMax) {
			c.contentMax = n
		}
	}
	c.shutdown = millis(v.get(shutdownTimeout), 2*time.Second)
	c.details = truthy(v.get("OTEL_LOG_TOOL_DETAILS"))
	c.withSession = !falsy(v.get("OTEL_METRICS_INCLUDE_SESSION_ID"))
	c.withVersion = truthy(v.get("OTEL_METRICS_INCLUDE_VERSION"))
	c.withEntrypoint = truthy(v.get("OTEL_METRICS_INCLUDE_ENTRYPOINT"))
	c.withResource = !falsy(v.get("OTEL_METRICS_INCLUDE_RESOURCE_ATTRIBUTES"))
	pairs, ok := parsePairs(v.get("OTEL_RESOURCE_ATTRIBUTES"))
	if !ok {
		c.problem("OTEL_RESOURCE_ATTRIBUTES has a part that is not key=value; that part is left out")
	}
	for _, p := range pairs {
		if p[0] == "service.name" {
			c.service = p[1]
			continue
		}
		c.resource = append(c.resource, Attr{p[0], p[1]})
	}
	c.service = cmp.Or(v.get("OTEL_SERVICE_NAME"), c.service, "onlybash")
	return c
}

func (c *Config) problem(format string, args ...any) {
	c.Problems = append(c.Problems, "OpenTelemetry: "+fmt.Sprintf(format, args...))
}

// variables answers with the administrator's value where there is one.
type variables struct {
	managed map[string]string
	own     Lookup
}

func (v variables) admin(name string) (string, bool) {
	s, ok := v.managed[name]
	return strings.TrimSpace(s), ok
}

func (v variables) get(name string) string {
	if s, ok := v.admin(name); ok {
		return s
	}
	return strings.TrimSpace(v.own(name))
}

const otlp = "OTEL_EXPORTER_OTLP_"

// signal is a variable that a signal can have for itself. One that the
// administrator sets for all signals goes before the person's for this one.
func (v variables) signal(signal, name string) (value, from string) {
	one, all := otlp+signal+"_"+name, otlp+name
	if s, ok := v.admin(one); ok {
		return s, one
	}
	if s, ok := v.admin(all); ok {
		return s, all
	}
	if s := v.get(one); s != "" {
		return s, one
	}
	return v.get(all), all
}

// target reads where a signal goes, nil when it goes nowhere. What is wrong is
// said, and then nothing is sent: a guess could send it to the wrong place.
func (v variables) target(signal, what string, c *Config) *target {
	exporter := "OTEL_" + signal + "_EXPORTER"
	send := false
	for _, e := range strings.Split(v.get(exporter), ",") {
		switch e = strings.ToLower(strings.TrimSpace(e)); e {
		case "", "none":
		case "otlp":
			send = true
		default:
			c.problem("%s names an exporter that OnlyBash does not have; it has otlp and none", exporter)
		}
	}
	if !send {
		return nil
	}
	t := &target{headers: http.Header{}}

	protocol, from := v.signal(signal, "PROTOCOL")
	switch strings.ToLower(protocol) {
	case "", "http/protobuf":
	case "http/json":
		t.json = true
	case "grpc":
		c.problem("%s is grpc, which OnlyBash does not speak, so no %s are sent. Set it to http/protobuf, with the collector's address for HTTP (mostly port 4318)", from, what)
		return nil
	default:
		c.problem("%s is not http/protobuf or http/json, so no %s are sent", from, what)
		return nil
	}

	one, all := otlp+signal+"_HEADERS", otlp+"HEADERS"
	_, lockedAll := v.admin(all)
	_, lockedOne := v.admin(one)
	for _, name := range []string{all, one} {
		if _, admin := v.admin(name); lockedAll && !admin {
			continue // the administrator's credentials are not mixed with others
		}
		pairs, ok := parsePairs(v.get(name))
		for _, p := range pairs {
			if !validHeader(p[0], p[1]) {
				ok = false
				continue
			}
			t.headers.Set(p[0], p[1])
		}
		if !ok {
			c.problem("%s has a part that is not name=value, so no %s are sent", name, what)
			return nil
		}
	}

	endpoint, from := v.signal(signal, "ENDPOINT")
	if _, admin := v.admin(from); !admin && (lockedAll || lockedOne) {
		c.problem("the managed settings give credentials but no address, so no %s are sent: put %s beside them", what, all[:len(all)-len("HEADERS")]+"ENDPOINT")
		return nil
	}
	if endpoint == "" {
		endpoint, from = "http://localhost:4318", otlp+"ENDPOINT" // OTLP's own default
	}
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Hostname() == "" {
		c.problem("%s is not an address, so no %s are sent. Write it as http://HOST:PORT or https://HOST:PORT", from, what)
		return nil
	}
	u.Fragment = ""
	if from == otlp+"ENDPOINT" {
		u = u.JoinPath("v1", strings.ToLower(signal))
	}
	t.url, t.shown = u.String(), u.Scheme+"://"+u.Host

	compression, from := v.signal(signal, "COMPRESSION")
	switch strings.ToLower(compression) {
	case "", "none":
	case "gzip":
		t.gzip = true
	default:
		c.problem("%s is not gzip or none; nothing is compressed", from)
	}
	timeout, _ := v.signal(signal, "TIMEOUT")
	t.timeout = millis(timeout, 10*time.Second)
	return t
}

// parsePairs reads "a=1,b=2" with percent signs decoded. ok is false when a
// part is not of that form.
func parsePairs(s string) (pairs [][2]string, ok bool) {
	ok = true
	for _, part := range strings.Split(s, ",") {
		if strings.TrimSpace(part) == "" {
			continue
		}
		k, v, found := strings.Cut(part, "=")
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if !found || k == "" {
			ok = false
			continue
		}
		if d, err := url.PathUnescape(v); err == nil {
			v = d
		}
		pairs = append(pairs, [2]string{k, v})
	}
	return pairs, ok
}

func validHeader(name, value string) bool {
	return !strings.ContainsFunc(name, func(r rune) bool { return r <= ' ' || r > '~' || strings.ContainsRune(`()<>@,;:\"/[]?={}`, r) }) &&
		!strings.ContainsFunc(value, func(r rune) bool { return r < ' ' && r != '\t' || r == 0x7f })
}
