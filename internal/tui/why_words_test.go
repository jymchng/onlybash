package tui

import (
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/i18n"
)

func TestRefusalInGerman(t *testing.T) {
	rule := map[string]any{"by": "rule", "rule": "Bash(rm *)", "source": "/home/p/.onlybash/settings.json"}
	if got := refusalWords(rule); got != "" {
		t.Errorf("English has the daemon's words: %q", got)
	}
	inGerman(t)
	for _, c := range []struct {
		refusal map[string]any
		want    string
	}{
		{rule, "Nicht ausgeführt: Die Regel Bash(rm *) in /home/p/.onlybash/settings.json lehnt es ab. Die Regeln stehen in /permissions."},
		{map[string]any{"by": "rule", "rule": "Bash(rm *)"}, "Nicht ausgeführt: Die Regel Bash(rm *) lehnt es ab. Die Regeln stehen in /permissions."},
		{map[string]any{"by": "hook", "reason": "no pushes on Friday"}, "Nicht ausgeführt: Ein Hook hat es abgelehnt. Seine Begründung: no pushes on Friday"},
		{map[string]any{"by": "auto_mode"}, "Vom Auto-Modus blockiert: Es könnte etwas zerstören oder über das Projekt hinausreichen. /permissions kann es erlauben."},
		{map[string]any{"by": "somebody new"}, ""},
		{nil, ""},
	} {
		if got := refusalWords(c.refusal); got != c.want {
			t.Errorf("%v: %q, want %q", c.refusal, got, c.want)
		}
	}
}

func TestFailureInGerman(t *testing.T) {
	failed := func(data map[string]any) *core.Event { return &core.Event{Type: "task.failed", Data: data} }
	const said = "The provider is overloaded. Try again."
	server := failed(map[string]any{"reason": "api_error", "failure": "server_error"})
	budget := failed(map[string]any{"reason": "budget_exhausted", "limit": map[string]any{"kind": "cost", "used": 1.25, "max": 1.0, "session": true}})
	for _, ev := range []*core.Event{server, budget} {
		if got := failureWords(ev, said); got != said {
			t.Errorf("English changed: %q", got)
		}
	}
	inGerman(t)
	if got := failureWords(server, said); !strings.HasPrefix(got, "Der Anbieter hat eine Störung") || !strings.HasSuffix(got, "Im Wortlaut: "+said) {
		t.Errorf("%q", got)
	}
	if got := failureWords(budget, said); !strings.HasPrefix(got, "Diese Unterhaltung hat 1,2500 $ von ihren 1,00 $ gekostet") || strings.Contains(got, said) {
		t.Errorf("%q", got)
	}
	// What no code explains stays as the daemon said it.
	for _, data := range []map[string]any{{}, {"reason": "api_error"}, {"reason": "hook_stopped"}, {"reason": "budget_exhausted"}, {"limit": map[string]any{"kind": "new"}}} {
		if got := failureWords(failed(data), said); got != said {
			t.Errorf("%v: %q", data, got)
		}
	}
	i18n.Use("en")
}
