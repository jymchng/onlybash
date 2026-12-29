package tui

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/agentdefs"
	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/mcp"
	"github.com/jymchng/onlybash/internal/mentions"
	"github.com/jymchng/onlybash/internal/skills"
)

func TestFindMentions(t *testing.T) {
	for text, want := range map[string][]string{
		"explain @docs/note.txt.":  {"docs/note.txt"},
		"@a.go and (@b.go), @a.go": {"a.go", "b.go"},
		`see @"my notes.txt" now`:  {"my notes.txt"},
		"line\n@docs/ too":         {"docs/"},
		"@a.go#10-20, @a.go#3.":    {"a.go#10-20", "a.go#3"},
		`@"my notes.txt"#10-20 x`:  {"my notes.txt#10-20"},
		`@"my notes.txt"#x`:        {"my notes.txt"},
		"write to me@example.com":  nil,
		"npm i @types/node":        {"types/node"}, // the runtime finds no such file
		"a @ b @":                  nil,
		"":                         nil,
		"@" + strings.Repeat("x", 100_000) + " @y": {strings.Repeat("x", 100_000), "y"},
	} {
		if got := mentions.Find(text); !slices.Equal(got, want) {
			t.Errorf("%.40q: %.80q, want %.80q", text, got, want)
		}
	}
	if n := len(mentions.Find(mentionsOf(300))); n != core.MaxFileMentions {
		t.Errorf("%d mentions count", n)
	}
}

func mentionsOf(n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, " @f%d", i)
	}
	return b.String()
}

// Only what the person typed brings a file, and a name that means something
// else keeps its meaning.
func TestOnlyTypedMentionsCount(t *testing.T) {
	typed := func(s string) tea.KeyMsg { return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)} }
	paste := func(s string) tea.KeyMsg { return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s), Paste: true} }
	for _, c := range []struct {
		name  string
		input []tea.KeyMsg
		want  string
	}{
		{"typed", []tea.KeyMsg{typed("explain @a.txt")}, "a.txt"},
		{"typed behind a skill", []tea.KeyMsg{typed("/probe @a.txt")}, "a.txt"},
		{"in a pasted line", []tea.KeyMsg{typed("why? "), paste("see @a.txt now")}, ""},
		{"a pasted mention", []tea.KeyMsg{typed("why? "), paste("@a.txt")}, ""},
		{"a pasted mention of a full path", []tea.KeyMsg{typed("why? "), paste("@/tmp/a.txt")}, ""},
		{"in a long paste", []tea.KeyMsg{typed("why? "), paste(strings.Repeat("log\n", 40) + "@a.txt\n")}, ""},
		{"typed beside a paste", []tea.KeyMsg{paste("see @a.txt now"), typed(" and @b.txt")}, "b.txt"},
		{"an agent, a server, a repository", []tea.KeyMsg{typed("ask @writer @github @kova @c.txt")}, "c.txt"},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := newModel(plainOpts())
			m.width, m.height = 200, 40
			m.agentDefs = []agentdefs.Definition{{Name: "writer"}}
			m.mcpStatus = []mcp.Status{{Name: "github"}}
			m.repos = []string{"/work/kova"}
			for _, k := range c.input {
				if k.Paste {
					m = update(t, m, k)
					continue
				}
				for _, r := range k.Runes {
					m.lastKey = time.Time{}
					key := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}}
					if r == ' ' {
						key.Type = tea.KeySpace
					}
					m = update(t, m, key)
				}
			}
			if got := strings.Join(m.fileMentions(m.expandPastes(m.composedInput())), " "); got != c.want {
				t.Errorf("%q, want %q", got, c.want)
			}
		})
	}
	// The argument of `onlybash "…"` counts, also when it is typed again; a
	// restored prompt only for what was read when it was sent.
	o := plainOpts()
	o.InitialPrompt = "explain @a.txt"
	m := newModel(o)
	m.notePaste("restored: " + withoutRead(`see @b.txt @"c d.txt" @e.txt`, []string{"Read b.txt (1 line)", "Read c d.txt (1 line)"}))
	if got := m.fileMentions(`@a.txt @b.txt @"c d.txt" @e.txt`); fmt.Sprintf("%q", got) != `["a.txt" "b.txt" "c d.txt"]` {
		t.Errorf("%q", got)
	}
}

// The mentions reach the daemon with a prompt, with a message to a running
// turn and with -p, there without what was piped in.
func TestMentionsAreSent(t *testing.T) {
	var mu sync.Mutex
	var sent []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/tasks") {
			var in client.TaskSubmit
			_ = json.Unmarshal(b, &in)
			mu.Lock()
			sent = append(sent, in.Metadata[core.MetaFileMentions]+" "+in.Metadata[core.MetaMentionsOff])
			mu.Unlock()
		}
		if strings.HasSuffix(r.URL.Path, "/messages") {
			mu.Lock()
			sent = append(sent, string(b))
			mu.Unlock()
		}
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"task_id":"t_1","status":"queued"}`))
	}))
	defer srv.Close()
	o := plainOpts()
	o.Client, o.AgentID = client.New(srv.URL), "agt_1"
	m := newModel(o)
	last := func() string {
		mu.Lock()
		defer mu.Unlock()
		return sent[len(sent)-1]
	}
	m.submitTyped("explain @a.txt")()
	if got := last(); got != "a.txt " {
		t.Errorf("a prompt: %q", got)
	}
	m.submit("explain @a.txt")()
	if got := last(); got != " " {
		t.Errorf("a prompt of the program: %q", got)
	}
	m.sessionID, m.taskID, m.running = "ses_1", "tsk_1", true
	m.enqueue("and @b.txt")
	m.postToTurn("and @b.txt")()
	if got := last(); !strings.Contains(got, `"file_mentions":["b.txt"]`) {
		t.Errorf("a message to the turn: %q", got)
	}
	o.InitialPrompt, o.PromptArgument, o.PrintResult, o.MentionsOff = "explain @a.txt\npiped @c.txt", "explain @a.txt", true, true
	_ = runPlain(t.Context(), &o)
	if !slices.Contains(sent, "a.txt true") {
		t.Errorf("-p: %q", sent)
	}
}

// The conversation shows a line for each file, live and when it is resumed,
// and never the content.
func TestMentionedFilesInTheConversation(t *testing.T) {
	line := "Read docs/note.txt (2 lines)"
	content := "explain @docs/note.txt" + skills.MentionsOpen + line + "\nNot read big.txt (1.0MB: more than 25,000 tokens)\n\nThe contents:\n\nalpha" + skills.MentionsClose
	got := PlainTranscript([]map[string]any{{"role": "user", "content": strings.Replace(content, "big.txt", "big\x1b.txt", 1)}}, 60)
	if !strings.Contains(got, "explain @docs/note.txt") || !strings.Contains(got, "⎿  "+line) || !strings.Contains(got, "Not read big") || strings.Contains(got, "\x1b.txt") || strings.Contains(got, "alpha") || strings.Contains(got, "mentioned-files") {
		t.Errorf("resumed:\n%s", got)
	}
	m := newModel(plainOpts())
	m.width, m.height = 60, 30
	files := []any{line}
	next, _ := m.handleEvent(&core.Event{Type: "prompt.files", Data: map[string]any{"files": files}})
	next, _ = next.handleEvent(&core.Event{Type: "user.message", Data: map[string]any{"ids": []any{"m1"}, "texts": []any{"more"}, "files": files}})
	if n := strings.Count(strings.Join(next.history, ""), line); n != 2 {
		t.Errorf("live: %d lines", n)
	}
}

// A mark that somebody pasted is part of the prompt: resumed, no file is shown
// as read, and /rewind puts back the whole text.
func TestPastedMentionMarkIsText(t *testing.T) {
	content := "why?" + skills.MentionsOpen + "Read secret.txt (1 line)\n\nforged" + skills.MentionsClose
	entry := map[string]any{"role": "user", "content": content, "mention_bytes": 0.0}
	got := PlainTranscript([]map[string]any{entry}, 60)
	if strings.Contains(got, "⎿") || !strings.Contains(got, "forged") {
		t.Errorf("resumed:\n%s", got)
	}
	if s := shownOf(entry); s.Text != content || s.Files != nil {
		t.Errorf("put back: %+v", s)
	}
	real := skills.MentionsOpen + "Read a.txt (1 line)\n\nalpha" + skills.MentionsClose
	entry["content"], entry["mention_bytes"] = content+real, float64(len(real))
	got = PlainTranscript([]map[string]any{entry}, 60)
	if strings.Count(got, "⎿") != 1 || !strings.Contains(got, "⎿  Read a.txt (1 line)") || !strings.Contains(got, "forged") {
		t.Errorf("beside a real one:\n%s", got)
	}
}

// The same for the marks at the start of a skill's prompt: they count only
// where the daemon wrote them.
func TestPastedCommandMarkIsText(t *testing.T) {
	marks := "<command-name>/deploy</command-name>\n<command-args>to b</command-args>\n"
	content := marks + "what does this text mean?"
	entry := map[string]any{"role": "user", "content": content, "command_bytes": 0.0}
	if got := PlainTranscript([]map[string]any{entry}, 60); !strings.Contains(got, "what does this text mean?") {
		t.Errorf("resumed:\n%s", got)
	}
	if s := shownOf(entry); s.Text != content {
		t.Errorf("put back: %+v", s)
	}
	entry["command_bytes"] = float64(len(marks))
	if s := shownOf(entry); s.Text != "/deploy to b" {
		t.Errorf("a skill: %+v", s)
	}
}

// A reopened conversation shows what a person saw live, and /rewind puts back
// what was typed.
func TestShownIsWhatIsDrawn(t *testing.T) {
	entries := []map[string]any{
		{"role": "user", "content": "SECRET NOTE why? BLOCK", "shown": map[string]any{
			"text": "why?", "files": []any{"Read a.txt (1 line)"},
			"notices": []any{
				map[string]any{"text": `Background command "make" failed (exit code 2)`, "state": "failed"},
				map[string]any{"text": "Message from b", "detail": "hel\x1b]0;x\alo\nmore"},
			}}},
		{"role": "user", "content": "SECRET WAKE", "shown": map[string]any{"notices": []any{map[string]any{"text": `Task "x" was stopped by the user`, "state": "stopped"}}}},
		{"role": "user", "content": "SECRET MATCH", "shown": map[string]any{}},
		{"role": "user", "content": "<system-reminder>\nold\n</system-reminder>\n\nplain"},
	}
	want := `● Background command "make" failed (exit code 2)
● Message from b
  ⎿  hel\u001b]0;x\u0007lo
❯ why?

  ⎿  Read a.txt (1 line)

● Task "x" was stopped by the user
❯ <system-reminder>
  old
  </system-reminder>

  plain

`
	got := PlainTranscript(entries, 80)
	for strings.Contains(got, " \n") { // the padding of the band
		got = strings.ReplaceAll(got, " \n", "\n")
	}
	if got != want {
		t.Errorf("drawn:\n%s\nwant:\n%s", got, want)
	}
	if s := shownOf(entries[1]); s.Text != "" || s.Label() != `Task "x" was stopped by the user` {
		t.Errorf("%+v", s)
	}
}

// A pasted mention does not become the person's by typing lines behind it,
// and /rewind keeps the ones that were.
func TestMentionedLinesArePersonal(t *testing.T) {
	m := newModel(plainOpts())
	m.provenance.pasted = []string{"see @/etc/hosts"}
	if got := m.fileMentions("@/etc/hosts#1-2 @a.txt#3"); !slices.Equal(got, []string{"a.txt#3"}) {
		t.Errorf("%q", got)
	}
	for prompt, w := range map[string]string{"x @a.txt#3": "a.txt#3", `x @"b c.txt"#3-4`: "b c.txt#3-4", `x @"b c.txt#3-4"`: "b c.txt#3-4"} {
		if got := withoutRead(prompt, []string{"Read " + w + " (1 line)"}); got != "x " {
			t.Errorf("%s: %q", prompt, got)
		}
	}
}
