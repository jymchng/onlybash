package mcp

import (
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/sandbox"
)

// A server does not get the variables of the usage export, whose headers hold
// a key, unless its own settings name them.
func TestServerDoesNotGetTelemetryVariables(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("needs sh")
	}
	t.Setenv("OTEL_EXPORTER_OTLP_HEADERS", "X-Key=SECRETKEY")
	t.Setenv("ONLYBASH_OTEL_SHUTDOWN_TIMEOUT_MS", "77")
	file := filepath.Join(t.TempDir(), "env")
	s, err := startStdio(ServerConfig{Command: "/bin/sh", Args: []string{"-c", `env > "$OUT.new"; mv "$OUT.new" "$OUT"; cat >/dev/null`},
		Env: map[string]string{"OUT": file, "OTEL_SERVICE_NAME": "its-own", sandbox.InCommand: ""}}, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	var got string
	for end := time.Now().Add(20 * time.Second); got == "" && time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		b, _ := os.ReadFile(file)
		got = string(b)
	}
	if !strings.Contains(got, "OTEL_SERVICE_NAME=its-own") || strings.Contains(got, "SECRETKEY") || strings.Contains(got, "ONLYBASH_OTEL") {
		// Not the environment itself: it can hold keys.
		t.Errorf("%d bytes; its own: %v, the key: %v, the time limit: %v", len(got), strings.Contains(got, "OTEL_SERVICE_NAME=its-own"),
			strings.Contains(got, "SECRETKEY"), strings.Contains(got, "ONLYBASH_OTEL"))
	}
	if !strings.Contains("\n"+got, "\n"+sandbox.InCommand+"=1\n") {
		t.Error("an onlybash that the server runs does not know that OnlyBash runs it")
	}
}
