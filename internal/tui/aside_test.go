package tui

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/runtime"
)

func asideRig(t *testing.T) *notifyRig {
	r := newNotifyRig(t, focusHere)
	r.m.opts.Suggestions, r.m.opts.Recap = true, true
	r.m.opts.Client, r.m.sessionID = client.New("http://127.0.0.1:1"), "ses_1"
	r.m.input.Focus()
	return r
}

// answered runs a turn that ends well.
func (r *notifyRig) answered() {
	r.m.startTurn()
	r.m.answered = &lastAnswer{at: time.Now()}
	r.update(resultMsg{res: &client.TaskResult{Output: "ok"}})
}

func (r *notifyRig) aside(kind runtime.AsideKind, text string) {
	r.update(asideMsg{kind: kind, session: r.m.sessionID, turn: r.m.turn, res: &client.Aside{Text: text}})
}

// Card #P35.
func TestSuggestionIsShownTakenAndRemoved(t *testing.T) {
	r := asideRig(t)
	r.answered()
	if r.m.aside.cancel != nil {
		t.Fatal("asked after the first turn")
	}
	shown := func() bool { return strings.Contains(stripANSI(r.m.View()), "un the tests") }
	for _, key := range []tea.KeyType{tea.KeyTab, tea.KeyRight} {
		r.answered()
		if r.m.aside.cancel == nil {
			t.Fatal("not asked")
		}
		r.aside(runtime.AsideSuggestion, "run the tests")
		if !shown() || r.m.input.Value() != "" {
			t.Fatalf("not shown, or not as a suggestion:\n%s", r.m.View())
		}
		r.update(tea.KeyMsg{Type: key})
		if r.m.input.Value() != "run the tests" || r.m.input.Position() != 13 {
			t.Fatalf("%v: prompt %q", key, r.m.input.Value())
		}
		r.m.input.Reset()
		if shown() {
			t.Fatal("still suggested after it was taken")
		}
	}
	r.answered()
	r.aside(runtime.AsideSuggestion, "run the tests")
	r.update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("x")})
	r.update(tea.KeyMsg{Type: tea.KeyBackspace})
	if shown() {
		t.Fatal("typing did not remove it")
	}
	r.answered()
	r.update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("x")})
	if r.m.aside.cancel != nil {
		t.Fatal("typing did not stop the request")
	}
	r.m.input.Reset()
	r.answered()
	r.aside(runtime.AsideSuggestion, "run the tests")
	r.m.startTurn()
	r.update(tea.FocusMsg{})
	r.update(nil)
	if shown() || r.m.aside.suggestion != "" {
		t.Fatal("still there in the next turn")
	}
}

func TestNoSuggestion(t *testing.T) {
	for name, change := range map[string]func(m *model){
		"off":           func(m *model) { m.opts.Suggestions = false },
		"screen reader": func(m *model) { m.opts.ScreenReader = "flag" },
		"plan mode":     func(m *model) { m.opts.Permission = core.PermPlan },
		"draft":         func(m *model) { m.input.SetValue("x") },
		"goal":          func(m *model) { m.goal = &goalState{paused: true} },
	} {
		r := asideRig(t)
		r.answered()
		change(&r.m)
		r.answered()
		if r.m.aside.cancel != nil {
			t.Errorf("%s: asked", name)
		}
	}
	r := asideRig(t)
	r.answered()
	r.turn(errors.New("no"))
	if r.m.aside.cancel != nil {
		t.Error("asked after an error")
	}
}

func TestRecapWhileAway(t *testing.T) {
	r := asideRig(t)
	due := func() bool { return r.m.sendRecap(recapDueMsg{r.m.turn}) != nil }
	r.answered()
	if r.m.planRecap() != nil || due() {
		t.Fatal("a recap for someone who is here")
	}
	r.update(tea.BlurMsg{})
	if r.m.planRecap() == nil {
		t.Fatal("nothing planned when the person left")
	}
	r.m.opts.Recap = false
	if r.m.planRecap() != nil || due() {
		t.Fatal("asked though it is off")
	}
	r.m.opts.Recap = true
	if !due() || due() || r.m.planRecap() != nil {
		t.Fatal("want one recap, never two in a row")
	}
	r.aside(runtime.AsideRecap, "All is done.")
	if !strings.Contains(stripANSI(strings.Join(r.m.history, "")), "※ recap: All is done.") {
		t.Fatalf("no recap: %q", r.m.history)
	}
	r.answered()
	if !due() {
		t.Fatal("no recap after the next turn")
	}
	r.answered()
	r.update(sideAnswerMsg{command: "/recap", at: -1, text: strings.Repeat("word ", 200)})
	if due() {
		t.Fatal("a second recap right after /recap")
	}
	if last := r.m.history[len(r.m.history)-1]; len(strings.Join(strings.Fields(stripANSI(last)), " ")) > runtime.RecapMax+10 {
		t.Fatalf("/recap is %d long", len(last))
	}
	r.turn(errors.New("no"))
	if due() {
		t.Fatal("a recap after an error")
	}
}

func TestAsideSwitchesInConfig(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	r := asideRig(t)
	r.m.opts.Suggestions = false
	r.update(tea.WindowSizeMsg{Width: 100, Height: 40})
	change := func(name string) { // finds a row by its name and changes it
		r.m.openInfo("Config")
		r.m.View()
		r.update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(name)})
		r.update(tea.KeyMsg{Type: tea.KeyEnter})
	}
	change("prompt sug")
	change("recap")
	if !r.m.opts.Suggestions || r.m.opts.Recap {
		t.Fatalf("suggestions %v, recap %v", r.m.opts.Suggestions, r.m.opts.Recap)
	}
	if v := stripANSI(r.m.View()); !strings.Contains(v, "Session recap:") || !strings.Contains(v, "Set awaySummaryEnabled to false") {
		t.Fatalf("not shown:\n%s", v)
	}
	t.Setenv("ONLYBASH_ENABLE_AWAY_SUMMARY", "0")
	change("recap")
	if r.m.opts.Recap || !strings.Contains(r.m.info.config.note, "ONLYBASH_ENABLE_AWAY_SUMMARY is set") {
		t.Fatalf("recap %v, %q", r.m.opts.Recap, r.m.info.config.note)
	}
}

func TestPrintSuggestion(t *testing.T) {
	asked := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/aside") {
			_, _ = w.Write([]byte("{}"))
			return
		}
		asked++
		_ = json.NewEncoder(w).Encode(client.Aside{Text: "run the tests"})
	}))
	defer srv.Close()
	print := func(o Options) string {
		var buf bytes.Buffer
		o.Out, o.Client, o.OutputFormat, o.PrintResult = &buf, client.New(srv.URL), "stream-json", true
		if err := printJSON(context.Background(), &o, "tsk_1", fakeStream(&core.Event{Type: "task.completed", SessionID: "ses_1", Data: map[string]any{"output": "ok"}})); err != nil {
			t.Fatal(err)
		}
		lines := jsonLines(t, buf.String())
		last := lines[len(lines)-1]
		if last["type"] == "prompt_suggestion" && (last["suggestion"] != "run the tests" || last["session_id"] != "ses_1" || last["uuid"] == nil) {
			t.Fatalf("%v", last)
		}
		return last["type"].(string)
	}
	if got := print(Options{}); got != "result" || asked != 0 {
		t.Fatalf("without the flag: %s, asked %d", got, asked)
	}
	if got := print(Options{Suggestions: true}); got != "prompt_suggestion" {
		t.Fatalf("with it: %s", got)
	}
}
