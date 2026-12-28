package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/daemon"
)

func exportTo(t *testing.T, endpoint string) {
	t.Helper()
	t.Setenv("ONLYBASH_ENABLE_TELEMETRY", "1")
	t.Setenv("OTEL_METRICS_EXPORTER", "otlp")
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", endpoint)
	t.Setenv("OTEL_EXPORTER_OTLP_HEADERS", "k=S3CRET-H")
	t.Setenv("OTEL_RESOURCE_ATTRIBUTES", "a=S3CRET-A")
}

// doctor and `config env` say where usage goes and show no key.
func TestTelemetryIsShownWithoutKeys(t *testing.T) {
	configHome(t)
	exportTo(t, "http://u:S3CRET-P@127.0.0.1:9/S3CRET-Q?k=S3CRET-R")
	_, doctor, _ := run("doctor")
	if !strings.Contains(doctor, "OpenTelemetry export\n") || !strings.Contains(doctor, "metrics to http://127.0.0.1:9\n") {
		t.Errorf("doctor:\n%s", doctor)
	}
	_, env, _ := run("config", "env")
	exportTo(t, "S3CRET-E") // no address: a problem
	_, bad, _ := run("doctor")
	if !strings.Contains(bad, "OTEL_EXPORTER_OTLP_ENDPOINT is not an address") {
		t.Errorf("doctor:\n%s", bad)
	}
	for what, s := range map[string]string{"doctor": doctor, "config env": env, "doctor on a problem": bad} {
		if strings.Contains(s, "S3CRET") {
			t.Errorf("%s shows a key:\n%s", what, s)
		}
	}
}

func TestDoctorTellsOfADaemonThatExportsOtherwise(t *testing.T) {
	configHome(t)
	var out bytes.Buffer
	if issues := printTelemetry(&out, &daemon.Lock{}); len(issues) != 0 || out.Len() != 0 {
		t.Errorf("off: %q %q", issues, out.String())
	}
	exportTo(t, "http://127.0.0.1:9")
	if issues := printTelemetry(&out, &daemon.Lock{Telemetry: "metrics to http://127.0.0.1:9"}); len(issues) != 0 {
		t.Errorf("the same: %q", issues)
	}
	for _, l := range []*daemon.Lock{{}, {Telemetry: "metrics to http://other"}} {
		if issues := printTelemetry(&out, l); len(issues) != 1 || !strings.Contains(issues[0], "onlybash restart") {
			t.Errorf("%+v: %q", l, issues)
		}
	}
}
