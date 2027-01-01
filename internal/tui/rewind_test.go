package tui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
)

// rewindServer answers the routes /rewind uses.
type rewindServer struct {
	t         *testing.T
	entries   []map[string]any
	info      map[string]any
	conflicts []map[string]any
	posts     []client.RewindRequest
	puts      int
	refuse    int // how many applies to refuse with rewind_conflict
	old       bool
	summaries []map[string]any
}

func (s *rewindServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	reply := func(code int, v any) { w.WriteHeader(code); _ = json.NewEncoder(w).Encode(v) }
	switch {
	case strings.HasSuffix(r.URL.Path, "/transcript") && r.Method == "GET":
		reply(200, map[string]any{"entries": s.entries})
	case strings.HasSuffix(r.URL.Path, "/transcript"):
		s.puts++
		var in struct {
			Entries []map[string]any `json:"entries"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		s.entries = in.Entries
		reply(200, map[string]any{})
	case strings.HasSuffix(r.URL.Path, "/compact"):
		in := map[string]any{}
		_ = json.NewDecoder(r.Body).Decode(&in)
		s.summaries = append(s.summaries, in)
		if in["instructions"] == "wait" {
			<-r.Context().Done()
			return
		}
		reply(200, map[string]any{"tokens_before": 9000, "tokens_after": 1000, "tokens": 70, "cost_usd": 0.5})
	case strings.HasSuffix(r.URL.Path, "/rewind") && !s.old && r.Method == "GET":
		reply(200, s.info)
	case strings.HasSuffix(r.URL.Path, "/rewind") && !s.old:
		var in client.RewindRequest
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			s.t.Error(err)
		}
		s.posts = append(s.posts, in)
		if !in.DryRun && (s.refuse > 0 || len(s.conflicts) > 0 && in.OnConflict == "refuse") {
			s.refuse--
			reply(409, map[string]any{"error": map[string]any{"code": "rewind_conflict", "message": "changed"}})
			return
		}
		files := map[string]any{"dry_run": in.DryRun, "restored": []string{"a.txt"}, "deleted": []string{"new\x1b[31m.txt"}, "conflicts": s.conflicts, "tree": "t1"}
		conv := "unchanged"
		if in.Scope == "both" {
			conv = "cut"
			if !in.DryRun {
				s.entries = s.entries[:2]
			}
		}
		reply(200, map[string]any{"scope": in.Scope, "files": files, "conversation": conv})
	default:
		http.NotFound(w, r)
	}
}

func rewindModel(t *testing.T) (model, *rewindServer) {
	t.Helper()
	long := "second " + strings.Repeat("word ", 80) + "end"
	s := &rewindServer{t: t,
		entries: []map[string]any{
			{"role": "user", "content": "first", "task_id": "tsk_1"}, {"role": "assistant", "content": "ok"},
			{"role": "user", "content": long, "task_id": "tsk_2"}, {"role": "assistant", "content": "done"},
		},
		info: map[string]any{"prompts": []map[string]any{
			{"n": 1, "task_id": "tsk_1", "text": "first", "can_restore_files": true},
			{"n": 2, "task_id": "tsk_2", "text": long[:200] + "…", "files": 3, "insertions": 42, "deletions": 17, "can_restore_files": true},
		}},
	}
	ts := httptest.NewServer(s)
	t.Cleanup(ts.Close)
	o := plainOpts()
	o.Client = client.New(ts.URL)
	m := newModel(o)
	m.width, m.height, m.sessionID = 120, 40, "ses_a"
	return m, s
}

// do runs a command to its message and feeds that back.
func do(t *testing.T, m model, cmd tea.Cmd) model {
	t.Helper()
	if cmd == nil {
		return m
	}
	next, _ := m.Update(answerOf(cmd))
	return next.(model)
}

func pressKey(t *testing.T, m model, k tea.KeyType) model {
	t.Helper()
	next, cmd := m.Update(tea.KeyMsg{Type: k})
	return do(t, next.(model), cmd)
}

func screen(m model) string { return stripANSI(strings.Join(m.history, "")) }

func TestRewindListShowsChanges(t *testing.T) {
	m, s := rewindModel(t)
	s.info["files_off"] = "git is not installed"
	m = do(t, m, m.rewindCommand(""))
	if out := stripANSI(m.View()); !strings.Contains(out, "· 3 files +42 -17") || !strings.Contains(out, "first · no code changes") || !strings.Contains(out, "Files cannot be restored: git is not installed") || strings.Contains(screen(m), "rewind") {
		t.Fatalf("list:\n%s", out)
	}
	s.old = true // a server that does not know
	m = do(t, m, m.rewindCommand(""))
	if out := stripANSI(m.View()); strings.Count(out, "code changes unknown") != 2 {
		t.Fatalf("old server:\n%s", out)
	}
}

// S59-12: /rewind n cuts the conversation as before, also against an older
// server; when files changed it names the way to put them back, which works.
func TestRewindConversationOnly(t *testing.T) {
	m, s := rewindModel(t)
	m = do(t, m, m.rewindCommand("2 conversation"))
	if s.puts != 1 || len(s.entries) != 2 || len(s.posts) != 0 || !strings.HasSuffix(m.input.Value(), "word end") {
		t.Fatalf("puts %d, posts %v, input %q", s.puts, s.posts, m.input.Value())
	}
	if out := screen(m); !strings.Contains(out, "/rewind 2 both") {
		t.Fatalf("no hint:\n%s", out)
	}
	s.info["prompts"] = s.info["prompts"].([]map[string]any)[:1]
	m = do(t, m, m.rewindCommand("2 both"))
	if m.rewindPanel == nil || s.posts[0].TaskID != "tsk_2" || s.posts[0].Scope != "files" {
		t.Fatalf("panel %v, posts %+v\n%s", m.rewindPanel, s.posts, screen(m))
	}

	m, s = rewindModel(t)
	s.old = true
	m = do(t, m, m.rewindCommand("2 conversation"))
	if s.puts != 1 || !strings.Contains(screen(m), "Files the agent changed are not restored.") {
		t.Fatalf("older server:\n%s", screen(m))
	}
	m, s = rewindModel(t)
	s.old = true
	m = do(t, m, m.rewindCommand("2 files"))
	if m.rewindPanel != nil || !strings.Contains(screen(m), "cannot restore files") {
		t.Fatalf("older server:\n%s", screen(m))
	}
}

func TestRewindBothPreviewsFirst(t *testing.T) {
	m, s := rewindModel(t)
	m = do(t, m, m.rewindCommand("2 both"))
	view := stripANSI(m.renderRewindSheet(m.width))
	if m.rewindPanel == nil || len(s.posts) != 1 || !s.posts[0].DryRun || !strings.Contains(view, "a.txt") || !strings.Contains(view, `"new\x1b[31m.txt"`) {
		t.Fatalf("posts %+v\n%s", s.posts, view)
	}
	left := pressKey(t, m, tea.KeyEsc)
	if left.rewindPanel != nil || len(s.posts) != 1 || len(s.entries) != 4 {
		t.Fatal("esc did something")
	}
	m = do(t, m, m.rewindCommand("2 both"))
	m = pressKey(t, m, tea.KeyEnter)
	last := s.posts[len(s.posts)-1]
	if last.DryRun || last.OnConflict != "refuse" || last.ExpectedTree != "t1" || last.Scope != "both" {
		t.Fatalf("apply %+v", last)
	}
	if m.rewindPanel != nil || !strings.HasSuffix(m.input.Value(), "word end") || !strings.Contains(screen(m), "takes that back") || s.puts != 0 {
		t.Fatalf("input %q\n%s", m.input.Value(), screen(m))
	}
	// Undo: no conflicts, so no sheet.
	m = do(t, m, m.rewindCommand("undo"))
	if last := s.posts[len(s.posts)-1]; m.rewindPanel != nil || !last.Undo || last.DryRun {
		t.Fatalf("undo %+v", last)
	}
}

func TestRewindConflictsAsk(t *testing.T) {
	m, s := rewindModel(t)
	s.conflicts = []map[string]any{{"path": "mine.txt", "reason": "edited_since", "can_force": true}, {"path": "big", "reason": "too_large"}}
	m = do(t, m, m.rewindCommand("2 files"))
	view := stripANSI(m.renderRewindSheet(m.width))
	if !strings.Contains(view, "mine.txt · changed after the agent's last turn") || !strings.Contains(view, "❯ Restore the rest") {
		t.Fatalf("sheet:\n%s", view)
	}
	skip := pressKey(t, m, tea.KeyEnter)
	if got := s.posts[len(s.posts)-1].OnConflict; got != "skip" || skip.rewindPanel != nil {
		t.Fatalf("enter sent %q", got)
	}
	m = do(t, m, m.rewindCommand("2 files"))
	s.refuse = 1 // changed since the preview: shown again, nothing forced
	m = pressKey(t, pressKey(t, m, tea.KeyDown), tea.KeyEnter)
	if got := s.posts[len(s.posts)-2]; got.OnConflict != "force" || m.rewindPanel == nil || m.rewindPanel.sel != 0 || m.rewindPanel.busy {
		t.Fatalf("post %+v, panel %+v", got, m.rewindPanel)
	}
	if !strings.Contains(stripANSI(m.View()), "Files changed since the preview") {
		t.Fatal("the sheet does not say why it is back")
	}
	m = pressKey(t, pressKey(t, m, tea.KeyDown), tea.KeyDown) // the last choice leaves
	n := len(s.posts)
	if m = pressKey(t, m, tea.KeyEnter); m.rewindPanel != nil || len(s.posts) != n {
		t.Fatal("leaving restored something")
	}
}

func TestRewindRefusals(t *testing.T) {
	m, s := rewindModel(t)
	for _, args := range []string{"2 all", "undo files", "1 files both"} {
		if m.rewindCommand(args) != nil || !strings.Contains(screen(m), "usage: /rewind") {
			t.Errorf("%q accepted", args)
		}
	}
	s.info["prompts"].([]map[string]any)[1]["can_restore_files"] = false
	s.info["prompts"].([]map[string]any)[1]["reason"] = "git is not installed"
	m = do(t, m, m.rewindCommand("2 both"))
	if out := screen(m); m.rewindPanel != nil || !strings.Contains(out, "git is not installed") || len(s.posts) != 0 || len(s.entries) != 4 {
		t.Fatalf("%s", out)
	}
	m = do(t, m, m.rewindCommand(fmt.Sprint(9, " files")))
	if !strings.Contains(screen(m), `no prompt "9"`) {
		t.Fatal(screen(m))
	}
	m.running = true
	if m.rewindCommand("undo") != nil || !strings.Contains(screen(m), "Wait for the turn") {
		t.Fatal("restores while a turn runs")
	}
}

// Card P14: /rewind n opens a menu; its two summaries take a wish.
func TestRewindMenu(t *testing.T) {
	m, s := rewindModel(t)
	s.info["summaries"] = true
	open := func(n string) model {
		t.Helper()
		m := do(t, m, m.rewindCommand(n))
		if m.rewindPanel == nil || m.rewindPanel.menu == nil {
			t.Fatalf("no menu:\n%s", screen(m))
		}
		return m
	}
	sheet := func(m model, width int) string { return stripANSI(m.renderRewindSheet(width)) }
	typed := func(m model, text string) model {
		for _, r := range text {
			next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
			m = do(t, next.(model), cmd)
		}
		return m
	}
	view := sheet(open("2"), 100)
	for _, want := range []string{"❯ 1. Restore files and conversation", "2. Restore conversation", "3. Restore files", "4. Summarize from here · add context (optional)", "5. Summarize up to here", "6. Never mind"} {
		if !strings.Contains(view, want) {
			t.Errorf("no %q:\n%s", want, view)
		}
	}
	if view := sheet(open("1"), 100); strings.Contains(view, "up to here") {
		t.Errorf("nothing is before the first prompt:\n%s", view)
	}
	if left := pressKey(t, open("2"), tea.KeyEsc); left.rewindPanel != nil || s.puts != 0 || len(s.posts)+len(s.summaries) != 0 {
		t.Error("esc did something")
	}

	// The arrows, a wish with a digit in it, and Enter.
	o := open("2")
	for range 3 {
		o = pressKey(t, o, tea.KeyDown)
	}
	o = typed(o, "keep 2 names")
	if view := sheet(o, 60); !strings.Contains(view, "keep 2 names") {
		t.Errorf("the wish does not show:\n%s", view)
	}
	o = pressKey(t, o, tea.KeyEnter)
	if len(s.summaries) != 1 || s.summaries[0]["part"] != "from" || s.summaries[0]["prompt"] != 2.0 || s.summaries[0]["task_id"] != "tsk_2" || s.summaries[0]["instructions"] != "keep 2 names" {
		t.Fatalf("%v", s.summaries)
	}
	if out := screen(o); o.rewindPanel != nil || !strings.HasSuffix(o.input.Value(), "word end") || o.sessCost != 0.5 || o.sessTokens != 70 || !strings.Contains(out, "9.0k → 1.0k tokens") {
		t.Errorf("%q %v %v\n%s", o.input.Value(), o.sessCost, o.sessTokens, out)
	}
	// Its number does it at once, without a wish and with an empty input.
	if o = typed(open("2"), "5"); len(s.summaries) != 2 || s.summaries[1]["part"] != "up_to" || s.summaries[1]["instructions"] != "" || o.input.Value() != "" {
		t.Errorf("%v %q", s.summaries, o.input.Value())
	}
	// The other rows are the commands with a word.
	all := s.entries
	if o = typed(open("2"), "2"); o.rewindPanel != nil {
		t.Error("the menu stays")
	}
	s.entries = all

	// Esc ends a summary that is being made.
	o = open("2")
	o.rewindPanel.sel, o.rewindPanel.menu.wish = 3, "wait"
	next, cmd := o.Update(tea.KeyMsg{Type: tea.KeyEnter})
	o = next.(model)
	if !strings.Contains(sheet(o, 100), "esc to cancel") {
		t.Error("does not say how to stop")
	}
	o = pressKey(t, o, tea.KeyEsc)
	if o = do(t, o, cmd); !strings.Contains(screen(o), "stopped; the conversation is as it was") || o.input.Value() != "" {
		t.Errorf("%s", screen(o))
	}

	// Undo goes to the summary while that is the last thing done.
	s.info["undo_summary"] = true
	m.input.SetValue("draft")
	u := do(t, m, m.rewindCommand("undo"))
	if last := s.posts[len(s.posts)-1]; !last.Undo || last.Scope != "summary" || u.input.Value() != "draft" || !strings.Contains(screen(u), "are back") {
		t.Errorf("%+v %q\n%s", last, u.input.Value(), screen(u))
	}
}

// Card #451: /rewind and Esc Esc open a list to choose from.
func TestRewindListIsAMenu(t *testing.T) {
	m, s := rewindModel(t)
	s.info["prompts"].([]map[string]any)[0]["can_restore_files"] = false
	m.previous = "ses_before"
	m = do(t, m, m.rewindCommand(""))
	if m.rewindPanel == nil {
		t.Fatalf("no list:\n%s", screen(m))
	}
	said := len(m.history)
	view := func() string { return stripANSI(m.renderRewindSheet(60)) }
	out := view()
	at := -1
	for _, want := range []string{"  /resume ses_before (previous session)", "  first · code changes unknown", "❯ second word", "… · 3 files +42 -17", "esc to leave"} {
		i := strings.Index(out, want)
		if i <= at {
			t.Errorf("%q is not there, or not in its place:\n%s", want, out)
		}
		at = max(i, at)
	}
	// Enter opens today's menu, Esc goes back a step at a time.
	m = pressKey(t, m, tea.KeyEnter)
	if m.rewindPanel.menu == nil || m.rewindPanel.n != 2 {
		t.Fatalf("no menu for prompt 2:\n%s", view())
	}
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("3")}) // Restore files: the preview
	if m = do(t, next.(model), cmd); m.rewindPanel == nil || m.rewindPanel.plan == nil {
		t.Fatalf("no preview:\n%s", screen(m))
	}
	if m = pressKey(t, m, tea.KeyEsc); m.rewindPanel == nil || m.rewindPanel.menu == nil {
		t.Fatal("esc in the preview does not go back to the menu")
	}
	if m = pressKey(t, m, tea.KeyEsc); m.rewindPanel == nil || !strings.Contains(view(), "❯ second word") {
		t.Fatal("esc in the menu does not go back to the list")
	}
	m = pressKey(t, m, tea.KeyUp)
	if one := pressKey(t, m, tea.KeyEnter); one.rewindPanel.menu == nil || one.rewindPanel.n != 1 {
		t.Error("the row before is not prompt 1")
	}
	// What is typed goes on in the prompt.
	next, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("n")})
	if typed := do(t, next.(model), cmd); typed.rewindPanel != nil || typed.input.Value() != "n" {
		t.Errorf("typed %q, open %v", typed.input.Value(), typed.rewindPanel != nil)
	}
	if m = pressKey(t, m, tea.KeyEsc); m.rewindPanel != nil || len(m.history) != said || s.puts+len(s.summaries) != 0 {
		t.Errorf("esc left something:\n%s", screen(m))
	}

	// Right after /clear there is that row alone.
	m.sessionID = ""
	m = do(t, m, m.rewindCommand(""))
	if out := view(); !strings.Contains(out, "❯ /resume ses_before (previous session)") || len(m.history) != said {
		t.Errorf("after /clear:\n%s", out)
	}
	next, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if next.(model).rewindPanel != nil || cmd == nil {
		t.Error("enter does not resume it")
	}
}

func TestRewindListScrolls(t *testing.T) {
	m, s := rewindModel(t)
	s.old, s.entries = true, nil
	for i := range 30 {
		s.entries = append(s.entries, map[string]any{"role": "user", "content": fmt.Sprintf("prompt %02d", i+1)})
	}
	m.width, m.height = 60, 20
	m = do(t, m, m.rewindCommand(""))
	if m.rewindPanel == nil {
		t.Fatal("no list")
	}
	view := func() string { return stripANSI(m.renderRewindSheet(60)) }
	if out := view(); !strings.Contains(out, "❯ prompt 30") || !strings.Contains(out, "↑ 24 more") || strings.Contains(out, "prompt 24") {
		t.Errorf("newest:\n%s", out)
	}
	m = pressKey(t, m, tea.KeyHome)
	if out := view(); !strings.Contains(out, "❯ prompt 01") || !strings.Contains(out, "↓ 24 more") {
		t.Errorf("home:\n%s", out)
	}
}

// A turn that was cut short, as by a kill, changed nobody knows what: its files
// are offered all the same (card #499).
func TestRewindOffersTheFilesOfATurnCutShort(t *testing.T) {
	m, s := rewindModel(t)
	s.info["prompts"].([]map[string]any)[1] = map[string]any{"n": 2, "task_id": "tsk_2", "text": "second", "can_restore_files": true, "unfinished": true}
	m = do(t, m, m.rewindCommand(""))
	if out := stripANSI(m.View()); strings.Count(out, "code changes unknown") != 1 || strings.Count(out, "no code changes") != 1 {
		t.Fatalf("list:\n%s", out)
	}
	m = pressKey(t, m, tea.KeyEnter)
	if out := stripANSI(m.View()); !strings.Contains(out, "3. Restore files") {
		t.Fatalf("menu:\n%s", out)
	}
}
