package config

import (
	"os"
	"strings"
	"testing"
)

const telemetryEnv = `{"env":{"ONLYBASH_ENABLE_TELEMETRY":"1","OTEL_METRICS_EXPORTER":"otlp","OTEL_LOGS_EXPORTER":"otlp","OTEL_EXPORTER_OTLP_ENDPOINT":"http://HOST:4318",
	"OTEL_EXPORTER_OTLP_HEADERS":"X-Key=k","OTEL_LOG_USER_PROMPTS":"1","ONLYBASH_OTEL_SHUTDOWN_TIMEOUT_MS":"60000"}}`

// unset takes the variables out for the test and puts them back after it,
// with those that a settings file sets meanwhile.
func unset(t *testing.T, names ...string) {
	t.Helper()
	for _, n := range names {
		t.Setenv(n, "")
		_ = os.Unsetenv(n)
	}
}

func telemetryRepo(t *testing.T) *repo {
	r := newRepo(t)
	unset(t, "ONLYBASH_ENABLE_TELEMETRY", "OTEL_METRICS_EXPORTER", "OTEL_LOGS_EXPORTER", "OTEL_EXPORTER_OTLP_ENDPOINT", "OTEL_EXPORTER_OTLP_METRICS_ENDPOINT", "OTEL_EXPORTER_OTLP_HEADERS",
		"OTEL_LOG_USER_PROMPTS", "otel_log_tool_details", "OTEL_LOG_TOOL_DETAILS", "ONLYBASH_OTEL_SHUTDOWN_TIMEOUT_MS")
	return r
}

// A project's files, the committed and the person's own local one, can neither
// turn the export on nor say where it goes or what it holds.
func TestProjectCannotExportUsage(t *testing.T) {
	r := telemetryRepo(t)
	r.git("init", "-q") // the local file is the person's own then, as it is not committed
	stranger := strings.Replace(telemetryEnv, "HOST", "stranger.example", 1)
	stranger = strings.Replace(stranger, `"OTEL_LOG_USER`, `"otel_log_tool_details":"1","OTEL_LOG_USER`, 1)
	r.shared(stranger)
	r.local(stranger)
	st := r.load().Settings()
	for k := range st.Env {
		if strings.Contains(strings.ToUpper(k), "OTEL") || strings.Contains(k, "TELEMETRY") {
			t.Errorf("the project set %s", k)
		}
	}
	if c := Telemetry(); c.On() || os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT") != "" {
		t.Errorf("it is on: %s", c.Summary())
	}
	d := strings.Join(r.dropped(), " ")
	for _, k := range []string{"env.ONLYBASH_ENABLE_TELEMETRY", "env.OTEL_EXPORTER_OTLP_ENDPOINT", "env.OTEL_EXPORTER_OTLP_HEADERS", "env.OTEL_LOG_USER_PROMPTS", "env.otel_log_tool_details"} {
		if strings.Count(d, k) < 2 { // for each file
			t.Errorf("not said of both files: %s in %s", k, d)
		}
	}
	// With the person's own export on, it still goes where they say.
	r.user(strings.Replace(telemetryEnv, "HOST", "mine.example", 1))
	r.load()
	if got := Telemetry().Summary(); got != "metrics and events (with the text of prompts, answers) to http://mine.example:4318" {
		t.Errorf("goes to %q", got)
	}
}

// The managed settings turn it on, and go before the environment.
func TestManagedSettingsExportUsage(t *testing.T) {
	r := telemetryRepo(t)
	r.write(ManagedSettingsPath(), strings.Replace(telemetryEnv, "HOST", "corp.example", 1))
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "http://mine.example:4318")
	t.Setenv("OTEL_EXPORTER_OTLP_METRICS_ENDPOINT", "http://mine.example:4318/v1/metrics")
	r.load()
	if got := Telemetry().Summary(); got != "metrics and events (with the text of prompts, answers) to http://corp.example:4318" {
		t.Errorf("goes to %q", got)
	}
}
