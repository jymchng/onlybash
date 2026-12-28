package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

// The address that a sign-in command prints is shown whole, wrapped but never
// cut, and nothing in it changes the terminal.
func TestSignInIsShown(t *testing.T) {
	m := newModel(plainOpts())
	m.running, m.width = true, 60
	address := "https://device.sso.eu-west-1.amazonaws.com/?user_code=ABCD-EFGH&more=" + strings.Repeat("x", 60)
	for _, line := range []string{"one", "two", "three", address, "\x1b]0;title\aThen enter ABCD-EFGH"} {
		m.readRetry(&core.Event{Type: "model.retry", Data: map[string]any{"sign_in": line, "attempt": 1.0, "max_attempts": 2.0, "delay_ms": 180000.0}}, time.Now())
	}
	got := m.liveView()
	if strings.Contains(got, "\x1b]") || strings.Contains(got, "\a") {
		t.Errorf("%q", got)
	}
	got = stripANSI(got)
	if !strings.Contains(got, "signing in again") || strings.Contains(got, "     one\n") || !strings.Contains(got, "Then enter ABCD-EFGH") {
		t.Error(got)
	}
	if joined := strings.ReplaceAll(got, "\n     ", ""); !strings.Contains(joined, address) {
		t.Errorf("the address is not whole:\n%s", got)
	}
	if next, _ := m.handleEvent(&core.Event{Type: "model.delta", Data: map[string]any{"text": "hi"}}); next.retry != nil {
		t.Error("it stays after the answer")
	}
}

func TestPickerSaysWhatACloudNeeds(t *testing.T) {
	p := &client.ProviderModels{Name: "bedrock", Auth: "aws-sigv4"}
	m := newModel(plainOpts())
	if got := m.shortHint(p); !strings.Contains(got, "AWS credentials") {
		t.Error(got)
	}
	if got := m.providerHint(p); !strings.Contains(got, "aws configure sso") {
		t.Error(got)
	}
}
