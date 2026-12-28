package tui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
)

func settingsOf(t *testing.T, text string) *config.Settings {
	t.Helper()
	s, err := config.ParseSettingsArg(text)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestOwnTips(t *testing.T) {
	t.Parallel()
	o := plainOpts()
	o.HistoryFile = filepath.Join(t.TempDir(), "history.jsonl")
	o.Screen = settingsOf(t, `{"spinnerTipsOverride":{"label":"Acme tip","excludeDefault":true,"tips":[
		"Plain \u001b[31mred\u001b[0m\ntext",
		{"id":"gate","text":"Check the gateway","cooldownSessions":2,"priority":3},
		{"id":"bad id","text":"no"}, 7]}}`)
	// shown are the next tips of a new conversation.
	shown := func(n int) (out []string) {
		m := newModel(o)
		for range n {
			out = append(out, m.tip)
			m.nextTip()
		}
		return out
	}
	const plain, gate = "Acme tip: Plain red text", "Acme tip: Check the gateway"
	if got := shown(3); !slices.Equal(got, []string{gate, plain, plain}) {
		t.Fatalf("first: %q", got)
	}
	if got := shown(2); !slices.Equal(got, []string{plain, plain}) {
		t.Fatalf("it came back too early: %q", got)
	}
	if got := shown(2); !slices.Contains(got, gate) {
		t.Fatalf("it did not come back: %q", got)
	}

	o.Screen = settingsOf(t, `{"spinnerTipsOverride":{"excludeDefault":true,"tipsFile":"/nowhere/tips.json"}}`)
	if m := newModel(o); m.tip != WorkingTips[0] {
		t.Fatalf("no tip could be read, and it shows %q", m.tip)
	}
	o.Screen = settingsOf(t, `{"spinnerTipsOverride":{"tips":["Mine"]}}`)
	if got := shown(1 + len(WorkingTips)); !slices.Contains(got, "Tip: Mine") || !slices.Contains(got, WorkingTips[1]) {
		t.Fatalf("beside the built-in ones: %q", got)
	}
}

func TestFooterLinks(t *testing.T) {
	t.Parallel()
	o := plainOpts()
	o.Plain = false
	o.Screen = settingsOf(t, `{"footerLinksRegexes":[
		{"type":"regex","pattern":"\\b(?<key>PROJ-\\d+)\\b","url":"https://issues.example.com/browse/{key}","label":"{key}"},
		{"type":"regex","pattern":"see (?<path>\\S+)","url":"https://git.example.com/{path}?q={path}"},
		{"type":"regex","pattern":"host (?<h>\\S+)","url":"https://{h}.example.com/"},
		{"type":"regex","pattern":"(","url":"https://x.example/"},
		{"type":"regex","pattern":"run (?<c>\\w+)","url":"file:///{c}"}]}`)
	m := newModel(o)
	m.width, m.height, m.running, m.taskID = 100, 30, true, "tsk_1"
	m.opts.Plain, m.styles, m.aside.links.shows = false, newStyles(false), true
	if !strings.Contains(m.toast, "footerLinksRegexes[3] is not used") {
		t.Errorf("nobody is told of the bad pattern: %q", m.toast)
	}
	end := func(text string) {
		next, _ := m.Update(eventMsg{ev: &core.Event{TaskID: "tsk_1", Type: "tool.end", Data: map[string]any{"tool_call_id": "c1", "summary": "ran", "output": []any{text}}}})
		m = next.(model)
	}
	next, _ := m.Update(eventMsg{ev: &core.Event{TaskID: "tsk_1", Type: "tool.end", Data: map[string]any{"tool_call_id": "c0", "summary": "PROJ-7"}}})
	if m = next.(model); len(m.aside.links.found) != 1 {
		t.Error("the one line of a short result is not looked at")
	}
	m.aside.links.found = nil
	end("fixes PROJ-12 and PROJ-9, PROJ-12 again; run x")
	urls := func() (out []string) {
		for _, f := range m.aside.links.found {
			out = append(out, f.url)
		}
		return out
	}
	if got := urls(); !slices.Equal(got, []string{"https://issues.example.com/browse/PROJ-12", "https://issues.example.com/browse/PROJ-9"}) {
		t.Fatalf("%q", got)
	}
	if v := m.View(); !strings.Contains(v, "\x1b]8;;https://issues.example.com/browse/PROJ-12\x1b\\") || !strings.Contains(stripANSI(v), "PROJ-9") {
		t.Fatalf("not in the footer: %q", v)
	}
	// The text cannot lead somewhere else than its place in the address.
	m.aside.links.found = nil
	end("see ../../admin")
	end("host evil.test/#")
	if got := urls(); len(got) > 0 {
		t.Fatalf("%q", got)
	}
	end("see a/b?x=1&y@z#f")
	if got := urls(); len(got) != 1 || got[0] != "https://git.example.com/a/b%3Fx%3D1%26y%40z%23f?q=a/b%3Fx%3D1%26y%40z%23f" {
		t.Fatalf("%q", got)
	}
	// Without links in the terminal the address is written out.
	m.aside.links.shows, m.aside.links.found = false, nil
	end("PROJ-3")
	if v := m.View(); !strings.Contains(stripANSI(v), "PROJ-3 https://issues.example.com/browse/PROJ-3") || strings.Contains(v, "\x1b]8;;") {
		t.Fatalf("%s", stripANSI(v))
	}
	for i := range 40 {
		end(fmt.Sprintf("PROJ-%d", 1000+i))
	}
	if got := urls(); len(got) != footerLinksMost || !strings.HasSuffix(got[0], "-1039") {
		t.Fatalf("%q", got)
	}
	for _, line := range strings.Split(stripANSI(m.View()), "\n") {
		if n := len([]rune(line)); n > 100 {
			t.Fatalf("%d cells: %s", n, line)
		}
	}
	m.leaveConversation()
	if len(urls()) > 0 {
		t.Fatal("they stay in the next conversation")
	}
}

func TestLastAnswerInTheEditor(t *testing.T) {
	t.Parallel()
	o := plainOpts()
	m := newModel(o)
	m.answers = []string{"old", strings.Repeat("line\n", 60) + "# the \x1b[31mend"}
	if m.answerForEditor() != "" {
		t.Fatal("it is off without the setting")
	}
	m.opts.Screen = settingsOf(t, `{"externalEditorContext":true}`)
	above := m.answerForEditor()
	if !strings.HasPrefix(above, editorAnswerHead+"\n"+editorAnswerCut+"\n# line\n") || strings.Contains(above, "\x1b") || strings.Count(above, "\n") != editorAnswerMost+4 {
		t.Fatalf("%q", above)
	}
	for name, text := range map[string]string{
		"as it was":        above + "# My heading\nanswer",
		"Windows":          strings.ReplaceAll(above, "\n", "\r\n") + "# My heading\r\nanswer",
		"without the line": strings.Replace(above, editorAnswerEnd+"\n", "", 1) + "# My heading\nanswer",
	} {
		if got := withoutAnswer(text, above); got != "# My heading\nanswer" {
			t.Errorf("%s: %q", name, got)
		}
	}
	if got := withoutAnswer(above, above); strings.TrimSpace(got) != "" {
		t.Errorf("nothing was written, and it is %q", got)
	}
}

func TestIdleCompaction(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	t.Setenv("ENABLE_PROMPT_CACHING_1H", "1")
	var asked int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/compact") {
			asked++
			_ = json.NewEncoder(w).Encode(map[string]any{"tokens_before": 210000, "tokens_after": 9000})
			return
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	o := plainOpts()
	o.Client = client.New(srv.URL)
	start := time.Now()
	idle := func(change func(m *model)) model {
		m := newModel(o)
		m.width, m.height, m.sessionID, m.ctxUsed = 100, 40, "ses_1", 210_000
		m.answered = &lastAnswer{provider: "anthropic", at: start}
		if change != nil {
			change(&m)
		}
		return m
	}
	due := func(m *model) idleDueMsg { return idleDueMsg{m.conv, start} }
	off := false
	for name, change := range map[string]func(m *model){
		"short":          func(m *model) { m.ctxUsed = 190_000 },
		"turned off":     func(m *model) { m.opts.Screen = &config.Settings{IdleCompaction: &off} },
		"something came": func(m *model) { m.answered.at = start.Add(time.Minute) },
		"just compacted": func(m *model) { m.aside.idle.left = 150_000 },
		"attached":       func(m *model) { m.opts.Attached = true },
	} {
		m := idle(change)
		if m.compactIdle(due(&m), start.Add(54*time.Minute)) != nil {
			t.Errorf("%s: it is compacted", name)
		}
	}
	m := idle(nil)
	if m.compactIdle(due(&m), start.Add(61*time.Minute)) != nil {
		t.Error("the cache is gone")
	}
	was := m
	was.running = true
	if m.idleDue(&was, start) == nil || m.idleDue(&m, start) != nil {
		t.Error("the clock starts when a turn ends")
	}
	cmd := m.compactIdle(due(&m), start.Add(54*time.Minute))
	if cmd == nil || !m.compacting {
		t.Fatal("it is not compacted")
	}
	m = flowStep(t, m, cmd)
	if m.notify.turnEnd != turnStopped {
		t.Error("a notice would say that a turn has ended")
	}
	if asked != 1 || m.compacting || !strings.Contains(stripANSI(strings.Join(m.history, "")), "Compacted while idle, before the prompt cache expired") {
		t.Fatalf("asked %d times:\n%s", asked, stripANSI(strings.Join(m.history, "")))
	}
	t.Setenv("ENABLE_PROMPT_CACHING_1H", "")
	if m := idle(nil); m.mayCompactIdle() {
		t.Error("the cache lives five minutes")
	}
}
