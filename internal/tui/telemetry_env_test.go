package tui

import (
	"context"
	goruntime "runtime"
	"strings"
	"testing"
)

// A command after "!" does not get the variables of the usage export.
func TestShellDoesNotGetTelemetryVariables(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("needs env")
	}
	t.Setenv("OTEL_EXPORTER_OTLP_HEADERS", "X-Key=SECRETKEY")
	t.Setenv("OB_STAYS", "yes")
	got := runShell(context.Background(), userShell(""), "env", t.TempDir())().(shellDoneMsg)
	if !strings.Contains(got.stdout, "OB_STAYS=yes") || strings.Contains(got.stdout, "OTEL_") {
		t.Errorf("%d bytes, exit code %d, with OTEL_: %v", len(got.stdout), got.exitCode, strings.Contains(got.stdout, "OTEL_"))
	}
}
