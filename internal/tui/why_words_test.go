package tui

import (
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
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
		{map[string]any{"by": "rule", "rule": "Bash(rm *)", "from": "the skill tidy"}, "Nicht ausgeführt: Die Regel Bash(rm *) lehnt es ab. Woher sie kommt, im Wortlaut: the skill tidy"},
		{map[string]any{"by": "auto_mode", "writes": []any{map[string]any{"files": "/etc/hosts", "why": "outside"}, map[string]any{"files": ".git/config", "why": "protected"}, map[string]any{"why": "name_unknown"}}},
			"Vom Auto-Modus blockiert: Es könnte etwas zerstören oder über das Projekt hinausreichen. Geschrieben würde: /etc/hosts (außerhalb des Projekts) und .git/config (eine geschützte Datei) und eine Datei, deren Name erst bekannt ist, wenn er läuft. /permissions kann es erlauben."},
		{map[string]any{"by": "auto_mode", "writes": []any{map[string]any{"files": "x", "why": "a new code"}}}, ""}, // the daemon's own words have the reason
		{map[string]any{"by": "rule", "rule": "Read(.env)", "source": "/s.json", "path": "/p/.env"}, "Nicht ausgeführt: Die Regel Read(.env) in /s.json lehnt es ab. Die Regeln stehen in /permissions. Es geht um /p/.env."},
		{map[string]any{"by": "auto_mode_unchecked", "reason": "no answer", "approval": "nobody can be asked here"}, "Nicht ausgeführt: Der Auto-Modus konnte es nicht prüfen: no answer\nEs brauchte deine Erlaubnis. Im Wortlaut: nobody can be asked here"},
		{map[string]any{"by": "outside", "path": "/etc", "setting": "permissions.blockReadsOutsideWorkingDirectories"}, "Nicht ausgeführt: /etc liegt außerhalb der Arbeitsordner, und die Einstellung permissions.blockReadsOutsideWorkingDirectories hält OnlyBash in ihnen. /add-dir fügt einen hinzu."},
		{map[string]any{"by": "somebody new"}, ""},
		{nil, ""},
	} {
		if got := refusalWords(c.refusal); got != c.want {
			t.Errorf("%v: %q, want %q", c.refusal, got, c.want)
		}
	}
}

// The screen has the German reason under the call and in /permissions.
func TestRefusedCallOnTheGermanScreen(t *testing.T) {
	inGerman(t)
	permEnv(t, "", "")
	m := newModel(plainOpts())
	m.width, m.height, m.running = 110, 40, true
	m = update(t, m,
		eventMsg{ev: &core.Event{Type: "tool.start", Data: map[string]any{"tool": "bash", "name": "bash", "tool_call_id": "c1", "command": "rm victim.txt"}}},
		eventMsg{ev: &core.Event{Type: "tool.end", Data: map[string]any{"tool_call_id": "c1", "is_error": true, "summary": "Error: some words",
			"refusal": map[string]any{"by": "rule", "rule": "Bash(rm *)"}}}})
	const want = "Die Regel Bash(rm *) lehnt es ab"
	if v := stripANSI(m.View()); !strings.Contains(v, want) || strings.Contains(v, "some words") {
		t.Errorf("under the call:\n%s", v)
	}
	if len(m.permBlocks) != 1 || !strings.Contains(m.permBlocks[0].reason, want) {
		t.Errorf("recently blocked: %+v", m.permBlocks)
	}
	m.permPanel = &permSheet{blocks: []core.AutoBlock{{Tool: "bash", Detail: "rm -rf x", Reason: "Auto mode: some words", Refusal: map[string]any{"by": "auto_mode"}}, {Tool: "network", Detail: "a.example", Reason: "as it came"}}}
	for i, want := range []string{"Vom Auto-Modus blockiert", "as it came"} {
		if rows := m.blockRows(); !strings.HasPrefix(rows[len(rows)-2+i].reason, want) {
			t.Errorf("row %d: %+v", i, rows)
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
	// After half an answer the advice is to go on, not to send it again.
	server.Data["partial_output"] = "The first half"
	if got := failureWords(server, said); !strings.HasPrefix(got, "Die Antwort des Anbieters ist abgebrochen. Die Antwort oben") || strings.Contains(got, "noch einmal") {
		t.Errorf("half an answer: %q", got)
	}
	budget.Data["limit"].(map[string]any)["max"] = 0.005
	if got := failureWords(budget, said); !strings.Contains(got, "von ihren 0,0050 $") {
		t.Errorf("a limit below a cent: %q", got)
	}
	// What no code explains stays as the daemon said it.
	for _, data := range []map[string]any{{}, {"reason": "api_error"}, {"reason": "hook_stopped"}, {"reason": "budget_exhausted"}, {"limit": map[string]any{"kind": "new"}}, {"limit": map[string]any{"kind": "tokens"}}} {
		if got := failureWords(failed(data), said); got != said {
			t.Errorf("%v: %q", data, got)
		}
	}
}
