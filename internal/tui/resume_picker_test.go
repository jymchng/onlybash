package tui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

func pickerRows() []resumeRow {
	at := time.Now().Add(-3 * time.Hour)
	return []resumeRow{
		{id: "ses_a", title: "Release notes", prompt: "ship it\nafter the gateway fix", when: at},
		{id: "ses_b", title: "Parser", prompt: "go on", when: at},
		{id: "ses_c", title: "Gateway fix", prompt: "thanks", when: at},
		{id: "ses_d", title: "Colours", prompt: "blue", when: at},
	}
}

// searchServer answers a search with what answer sends.
func searchServer(t *testing.T, answer func(ids []string, send func(core.SearchLine), gone <-chan struct{})) *client.Client {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			IDs []string `json:"session_ids"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		answer(in.IDs, func(l core.SearchLine) {
			_ = json.NewEncoder(w).Encode(l)
			w.(http.Flusher).Flush()
		}, r.Context().Done())
	}))
	t.Cleanup(ts.Close)
	return client.New(ts.URL)
}

func typeQuery(p *ResumePicker, s string) (cmd tea.Cmd) {
	for _, r := range s {
		cmd, _ = p.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	return cmd
}

// settle runs a search to its end.
func settle(p *ResumePicker, cmd tea.Cmd) {
	for cmd != nil {
		msg := cmd()
		if batch, ok := msg.(tea.BatchMsg); ok {
			for _, c := range batch {
				settle(p, c)
			}
			return
		}
		cmd, _ = p.Update(msg)
	}
}

func pickerView(p *ResumePicker, width int) string { return p.View(width, 40) }

func wantView(t *testing.T, view string, want ...string) {
	t.Helper()
	at := 0
	for _, w := range want {
		i := strings.Index(view[at:], w)
		if i < 0 {
			t.Fatalf("no %q (in this order %q) in:\n%s", w, want, view)
		}
		at += i
	}
}

// S77-1, S77-2: titles first, then the newest prompt, then what the server
// finds, each with its line; the first row keeps the cursor.
func TestResumePickerSearchesMessages(t *testing.T) {
	var asked []string
	c := searchServer(t, func(ids []string, send func(core.SearchLine), _ <-chan struct{}) {
		asked = ids
		send(core.SearchLine{SessionID: "ses_d", Role: "assistant", Text: "the \x1b[31mGateway\x1b[0m is blue"})
		send(core.SearchLine{SessionID: "ses_x", Role: "user", Text: "gateway: never asked for"})
		send(core.SearchLine{Done: true, Searched: 2})
	})
	p := newResumePicker(c, "/work/app", pickerRows(), plainStyles, new(model).errText)
	wantView(t, pickerView(p, 100), "this project (/work/app)", "Search: ▏", "❯ Release notes · 3 hours ago · ses_a", "Parser", "Colours", "esc cancel")
	cmd := typeQuery(p, "gateway")
	wantView(t, pickerView(p, 100), "Search: gateway▏", "❯ Gateway fix", "Release notes", "you: after the gateway fix", "Searching messages… 0 of 2", "esc stop searching")
	p.Update(tea.KeyMsg{Type: tea.KeyDown})
	settle(p, cmd)
	view := pickerView(p, 100)
	wantView(t, view, "  Gateway fix", "❯ Release notes", "Colours", "agent: the Gateway is blue")
	if strings.Contains(view, "Searching") || strings.Contains(view, "never asked") || strings.Join(asked, " ") != "ses_b ses_d" {
		t.Fatalf("asked %q:\n%s", asked, view)
	}
	p.Update(tea.KeyMsg{Type: tea.KeyDown})
	if _, action := p.Update(tea.KeyMsg{Type: tea.KeyEnter}); action != ResumeChosen || p.Selected() != "ses_d" {
		t.Fatalf("%v %q", action, p.Selected())
	}
}

func TestResumePickerStates(t *testing.T) {
	for name, c := range map[string]struct {
		lines []core.SearchLine
		want  string
	}{
		"nothing":    {[]core.SearchLine{{Done: true}}, "No conversation has “zebra” in its title or messages."},
		"unreadable": {[]core.SearchLine{{SessionID: "ses_a", Problem: core.SearchUnreadable}, {Done: true}}, "1 conversation could not be read."},
		"missing":    {[]core.SearchLine{{SessionID: "ses_a", Problem: core.SearchMissing}, {SessionID: "ses_b", Problem: core.SearchMissing}, {Done: true}}, "2 conversations have no messages on this server."},
		"cut off":    {nil, "The search failed. The OnlyBash daemon stopped in the middle of its answer. Try again: ctrl+r"},
	} {
		t.Run(name, func(t *testing.T) {
			p := newResumePicker(searchServer(t, func(_ []string, send func(core.SearchLine), _ <-chan struct{}) {
				for _, l := range c.lines {
					send(l)
				}
			}), "/w", pickerRows(), plainStyles, new(model).errText)
			settle(p, typeQuery(p, "zebra"))
			wantView(t, pickerView(p, 100), c.want)
			if _, action := p.Update(tea.KeyMsg{Type: tea.KeyEnter}); action != ResumeStay {
				t.Error("enter chose from an empty list")
			}
			p.Update(tea.KeyMsg{Type: tea.KeyEsc}) // ends the typing
			if _, action := p.Update(tea.KeyMsg{Type: tea.KeyEsc}); action != ResumeClosed {
				t.Error("esc does not close")
			}
		})
	}
	old := httptest.NewServer(http.NotFoundHandler())
	defer old.Close()
	p := newResumePicker(client.New(old.URL), "/w", pickerRows(), plainStyles, new(model).errText)
	settle(p, typeQuery(p, "gateway"))
	wantView(t, pickerView(p, 100), "Gateway fix", "This server is too old to search messages")
}

// S77-3: esc stops the request and keeps what was found; typing starts
// another one, and nothing of the old one arrives.
func TestResumePickerStops(t *testing.T) {
	gone := make(chan string, 4)
	c := searchServer(t, func(ids []string, send func(core.SearchLine), left <-chan struct{}) {
		send(core.SearchLine{SessionID: "ses_a", Role: "user", Text: "zebra " + ids[0]})
		send(core.SearchLine{Searched: 1})
		<-left
		gone <- ids[0]
	})
	left := func() {
		t.Helper()
		select {
		case <-gone:
		case <-time.After(10 * time.Second):
			t.Fatal("the request goes on")
		}
	}
	p := newResumePicker(c, "/w", pickerRows(), plainStyles, new(model).errText)
	begin := func(cmd tea.Cmd) tea.Cmd {
		cmd, _ = p.Update(cmd()) // the delay is over
		for p.searched == 0 {
			cmd, _ = p.Update(cmd())
		}
		return cmd
	}
	begin(typeQuery(p, "zebra"))
	wantView(t, pickerView(p, 100), "you: zebra", "Searching messages… 1 of 4")
	if _, action := p.Update(tea.KeyMsg{Type: tea.KeyEsc}); action != ResumeStay {
		t.Fatal("esc closed a running search")
	}
	left()
	wantView(t, pickerView(p, 100), "you: zebra", "Search stopped at 1 of 4. Type to search again.", "esc end typing")

	pending := begin(typeQuery(p, "s"))
	typeQuery(p, "!")
	left()
	p.Update(pending())
	if len(p.shown) != 0 || p.state != resumeSearching {
		t.Fatalf("an old search still arrives: %+v", p.shown)
	}
	p.Update(tea.KeyMsg{Type: tea.KeyCtrlU})
	if len(p.shown) != 4 || p.state != resumeIdle {
		t.Fatalf("%d rows after clearing", len(p.shown))
	}
}

// S77-4, S77-6: nothing is wider than the terminal, the match stays in view,
// and nothing drawn is a control sequence.
func TestResumePickerNarrowAndSafe(t *testing.T) {
	evil := "\x1b]0;title\x07\x1b[2J\u202e\u009b31m日本語 "
	rows := []resumeRow{{id: "ses_\x1b[31m0123456789abcdef", title: evil + strings.Repeat("long title ", 9), prompt: evil + strings.Repeat("word ", 40) + "Zebra " + strings.Repeat("tail ", 40)}}
	for i := range 12 {
		rows = append(rows, resumeRow{id: fmt.Sprint("ses_", i), title: "Plain", prompt: "zebra"})
	}
	for _, width := range []int{12, 30, 60, 120} {
		p := newResumePicker(nil, "/a/very/long/path/"+evil, rows, plainStyles, new(model).errText)
		for _, query := range []string{"", "zebra", "nothing like this"} {
			p.SetQuery(query)
			view := p.View(width, 20)
			for _, l := range strings.Split(view, "\n") {
				if ansi.StringWidth(l) >= width {
					t.Errorf("%d columns: %q", width, l)
				}
			}
			if strings.ContainsAny(view, "\x1b\x07\u009b\u202e") {
				t.Errorf("a control character is drawn: %q", view)
			}
			if n := strings.Count(view, "\n"); n > 20 {
				t.Errorf("%d columns: %d lines", width, n)
			}
			if query == "zebra" && width >= 30 {
				wantView(t, view, "Zebra", "you: zebra")
			}
		}
	}
}

func TestResumeCommandOpensThePicker(t *testing.T) {
	m := newModel(plainOpts())
	m.width, m.height = 100, 40
	step := func(msg tea.Msg) tea.Cmd {
		next, cmd := m.Update(msg)
		m = next.(model)
		return cmd
	}
	step(resumeListMsg{command: "/resume", dir: "/w"})
	if m.resumePanel != nil || !strings.Contains(strings.Join(m.history, ""), "No other conversations in this project.") {
		t.Fatal("an empty project")
	}
	step(resumeListMsg{command: "/resume gate", dir: "/w", query: "gate", rows: pickerRows()})
	wantView(t, m.View(), "Resume conversation", "Search: gate▏", "Gateway fix")
	step(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("way")})
	if m.resumePanel.Query() != "gateway" || m.input.Value() != "" {
		t.Fatalf("query %q, input %q", m.resumePanel.Query(), m.input.Value())
	}
	step(tea.KeyMsg{Type: tea.KeyEsc})
	step(tea.KeyMsg{Type: tea.KeyEsc})
	if m.resumePanel != nil {
		t.Fatal("esc leaves the picker open")
	}
	step(resumeListMsg{command: "/resume", dir: "/w", rows: pickerRows()})
	step(tea.KeyMsg{Type: tea.KeyEnter})
	if m.resumePanel != nil {
		t.Fatal("enter leaves the picker open")
	}
}
