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
	next, _ := m.Update(cmd())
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
	m = do(t, m, m.rewindCommand(""))
	if out := screen(m); !strings.Contains(strings.Join(strings.Fields(out), " "), "3 files +42 -17") || strings.Contains(out, "first ·") {
		t.Fatalf("list:\n%s", out)
	}
	s.info["files_off"] = "git is not installed"
	m = do(t, m, m.rewindCommand(""))
	if out := screen(m); !strings.Contains(out, "Files cannot be restored: git is not installed.") {
		t.Fatalf("reason missing:\n%s", out)
	}
}

// S59-12: /rewind n cuts the conversation as before, also against an older
// server; when files changed it names the way to put them back, which works.
func TestRewindConversationOnly(t *testing.T) {
	m, s := rewindModel(t)
	m = do(t, m, m.rewindCommand("2"))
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
	m = do(t, m, m.rewindCommand("2"))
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
