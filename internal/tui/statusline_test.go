package tui

import (
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/core"
)

func statusModel(t *testing.T, command string) *model {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the test's commands are shell scripts")
	}
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	t.Chdir(t.TempDir())
	o := plainOpts()
	o.Model, o.StatusLine.Command = "m-1", command
	m := newModel(o)
	m.width, m.height = 100, 30
	return &m
}

// P16: scripts written for Claude Code find its documented names and types.
func TestStatusLineFields(t *testing.T) {
	m := statusModel(t, "cat")
	input := func() map[string]any {
		t.Helper()
		m.statusMessage(m.refreshStatusLine()())
		var got map[string]any
		if err := json.Unmarshal([]byte(m.statusText), &got); err != nil {
			t.Fatalf("%v: %s", err, m.statusText)
		}
		return got
	}
	at := func(v map[string]any, path string) any {
		var cur any = v
		for _, k := range strings.Split(path, ".") {
			in, _ := cur.(map[string]any)
			cur = in[k]
		}
		return cur
	}
	first := input()
	window := first["context_window"].(map[string]any)
	for _, k := range []string{"current_usage", "used_percentage", "remaining_percentage"} {
		if v, there := window[k]; !there || v != nil {
			t.Errorf("%s before an answer: %v %v", k, v, there)
		}
	}
	for _, k := range []string{"session_name", "prompt_id", "transcript_path", "pr", "worktree", "vim", "rate_limits", "agent", "prompt_cache"} {
		if _, there := first[k]; there {
			t.Errorf("%s is there: %v", k, first[k])
		}
	}

	m.sessionID, m.lastTaskID = "ses_1", "tsk_1"
	m.opts.SessionTitle, m.opts.DataDir, m.opts.AddDirs, m.sessCost, m.opts.MainAgent = "Fix it", "/data", []string{"/b"}, 0.5, "reviewer"
	m.opts.Worktree = &StatusWorktree{Name: "w", Path: "/w", Branch: "worktree-w", OriginalCwd: "/o", OriginalBranch: "main"}
	m.status.diff = &statusDiff{session: "ses_1", added: 3, removed: 1, known: true}
	m.readContext(&core.Event{Type: "context.usage", At: time.Now(), Data: map[string]any{"context_tokens": 1500.0, "autocompact_tokens": 10_000.0,
		"input_tokens": 100.0, "cache_read_tokens": 900.0, "cache_write_tokens": 400.0, "output_tokens": 100.0, "context_window": 200_000.0}})
	got := input()
	for path, want := range map[string]any{
		"agent.name": "reviewer", "session_name": "Fix it", "prompt_id": "tsk_1", "transcript_path": filepath.Join("/data", "sessions", "ses_1", "memory", "transcript.json"),
		"cost.total_cost_usd": 0.5, "cost.total_lines_added": 3.0, "cost.total_lines_removed": 1.0,
		"context_window.context_window_size": 200_000.0, "context_window.total_input_tokens": 1400.0, "context_window.total_output_tokens": 100.0,
		"context_window.used_percentage": 15.0, "context_window.remaining_percentage": 85.0,
		"context_window.current_usage.cache_read_input_tokens": 900.0, "context_window.current_usage.cache_creation_input_tokens": 400.0,
		"exceeds_200k_tokens": false, "output_style.name": "default", "thinking.enabled": true,
		"worktree.name": "w", "worktree.original_branch": "main", "workspace.added_dirs": []any{"/b"},
		"prompt_cache.requests": 1.0, "prompt_cache.warm": true, "prompt_cache.caching_observed": true,
	} {
		if v := at(got, path); fmt.Sprint(v) != fmt.Sprint(want) {
			t.Errorf("%s: %v, want %v", path, v, want)
		}
	}
	for _, path := range []string{"cost.total_duration_ms", "cost.total_api_duration_ms", "prompt_cache.expires_at", "prompt_cache.hit_ratio"} {
		if _, ok := at(got, path).(float64); !ok {
			t.Errorf("%s is no number: %v", path, at(got, path))
		}
	}
}

func TestStatusLineRowsAndSize(t *testing.T) {
	m := statusModel(t, "seq 100")
	if m.statusMessage(m.statusAtStart()()) == nil {
		t.Fatal("nothing runs at the start")
	}
	m.statusMessage(m.refreshStatusLine()())
	if n := len(m.statusRows()); n != 10 {
		t.Fatalf("%d of 30 rows", n)
	}
	m = statusModel(t, `printf 'one %s %s\n\033[32mtwo\033[0m\n' "$COLUMNS" "$LINES"`)
	m.opts.StatusLine.Padding = 2
	m.statusMessage(m.refreshStatusLine()())
	if view := m.View(); !strings.Contains(view, "\n    one 100 30") || !strings.Contains(view, "\n    \x1b[32mtwo") {
		t.Fatalf("%q in %q", m.statusText, view)
	}
	// Settings take any number.
	m.opts.StatusLine.Padding = math.MaxInt
	if view := m.View(); len(view) > 1<<20 || strings.Contains(view, "one 100") {
		t.Fatalf("a huge padding makes %d bytes", len(view))
	}
	for in, want := range map[float64]time.Duration{1.5: 1500 * time.Millisecond, 1e300: 24 * time.Hour, math.Inf(1): 24 * time.Hour} {
		if got := statusInterval(in); got != want {
			t.Errorf("refreshInterval %v is %s, want %s", in, got, want)
		}
	}
}

// Many changes are one run, a new run ends the old one, and what the old one
// said no longer counts.
func TestStatusLineRuns(t *testing.T) {
	m := statusModel(t, "sleep 20; echo old")
	old := m.refreshStatusLine()
	done := make(chan tea.Msg, 1)
	go func() { done <- old() }()
	time.Sleep(50 * time.Millisecond)
	m.opts.StatusLine.Command = "echo new"
	m.statusMessage(m.refreshStatusLine()())
	select {
	case msg := <-done:
		m.statusMessage(msg)
	case <-time.After(10 * time.Second):
		t.Fatal("the old run goes on")
	}
	if m.statusText != "new" {
		t.Fatalf("%q", m.statusText)
	}

	was := *m
	m.opts.Permission = core.PermPlan
	first := m.statusChanged(&was)
	was = *m
	m.ctxUsed = 7
	second := m.statusChanged(&was)
	if first == nil || second == nil || m.statusChanged(m) != nil {
		t.Fatal("a change is not seen, or one that is none")
	}
	if m.statusMessage(first()) != nil || m.statusMessage(second()) == nil {
		t.Fatal("not one run for both")
	}

	if m.statusTimer() != nil {
		t.Fatal("a timer without refreshInterval")
	}
	m.opts.StatusLine.RefreshInterval = 1
	tick := m.statusTimer()()
	if m.statusMessage(tick) == nil {
		t.Fatal("the timer runs nothing")
	}
	if m.status.timer++; m.statusMessage(tick) != nil {
		t.Fatal("an old timer goes on")
	}
}

func TestStatusLineRepository(t *testing.T) {
	for remote, want := range map[string]string{
		"https://user:secret@github.com/anthropics/claude-code.git": "map[host:github.com name:claude-code owner:anthropics]",
		"git@gitlab.com:group/subgroup/tool.git":                    "map[host:gitlab.com name:tool owner:group/subgroup]",
		"ssh://git@host.example:2222/a/b":                           "map[host:host.example name:b owner:a]",
		"/srv/git/tool.git":                                         "map[]", `C:\git\tool`: "map[]", "": "map[]",
	} {
		if got := fmt.Sprint(repoOf(remote)); got != want {
			t.Errorf("%s: %s", remote, got)
		}
	}
	for out, want := range map[string]string{
		`{"number":7,"url":"u","state":"OPEN","isDraft":false,"reviewDecision":"CHANGES_REQUESTED"}`: "map[number:7 review_state:changes_requested url:u]",
		`{"number":7,"url":"u","state":"OPEN","isDraft":true,"reviewDecision":"APPROVED"}`:           "map[number:7 review_state:draft url:u]",
		`{"number":7,"url":"u","state":"OPEN","reviewDecision":""}`:                                  "map[number:7 review_state:pending url:u]",
		`{"number":7,"url":"u","state":"MERGED"}`:                                                    "map[]", "": "map[]",
	} {
		if got := fmt.Sprint(openPR([]byte(out))); got != want {
			t.Errorf("%s: %s", out, got)
		}
	}
}

// The status line follows the conversation into a worktree and out of it.
func TestStatusLineInAWorktree(t *testing.T) {
	m := statusModel(t, "cat")
	in := &core.SessionWorktree{Path: "/p/.onlybash/worktrees/try", Dir: "/p/.onlybash/worktrees/try/sub", Branch: "worktree-try", From: "/p/sub"}
	m.applyWorktree(&core.Event{Data: map[string]any{"folder": in.Dir, "worktree": in}})
	tree, _ := m.statusInput("")["worktree"].(*StatusWorktree)
	if tree == nil || tree.Name != "try" || tree.Branch != in.Branch || tree.OriginalCwd != in.From {
		t.Fatalf("%+v", tree)
	}
	m.applyWorktree(&core.Event{Data: map[string]any{"folder": in.From, "message": "It is gone."}})
	if _, there := m.statusInput("")["worktree"]; there || !strings.Contains(strings.Join(m.history, ""), "It is gone.") {
		t.Errorf("still there: %v, %q", there, m.history)
	}
}
