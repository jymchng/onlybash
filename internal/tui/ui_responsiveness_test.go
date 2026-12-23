package tui

// Tests for PRD-006: off-main workspace scans, the style cache, the header's
// working directory, the model's copy size, key-burst batching and the agent
// view's single separator pass.

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unsafe"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/jymchng/onlybash/internal/core"
)

// mentionTree makes a workspace holding n files and one child repository.
func mentionTree(t *testing.T, n int) string {
	t.Helper()
	dir := t.TempDir()
	for i := range n {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("f%03d.go", i)), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(dir, "child", ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	return dir
}

// TestAgentsLoadedDoesNotWalk: Update only assigns the @mention sources; the
// workspace walk runs in loadMentionSources' command goroutine.
func TestAgentsLoadedDoesNotWalk(t *testing.T) {
	t.Parallel()
	o := plainOpts()
	o.Workspace = mentionTree(t, 30)
	m := newModel(o)

	// A message without files: Update must not fill them in by walking.
	next, cmd := m.Update(agentsLoadedMsg{agents: []agentSummary{{ID: "agt_1", Name: "a"}}})
	got := next.(model)
	if cmd != nil {
		t.Fatal("agentsLoadedMsg should not start work")
	}
	if len(got.files) != 0 || len(got.repos) != 0 {
		t.Fatalf("Update scanned the workspace: %d files, repos %v", len(got.files), got.repos)
	}
	if len(got.knownAgents) != 1 {
		t.Fatalf("agents %v", got.knownAgents)
	}

	// The command does the scan and Update assigns its result.
	msg, ok := m.loadMentionSources()().(agentsLoadedMsg)
	if !ok {
		t.Fatal("loadMentionSources did not return agentsLoadedMsg")
	}
	if len(msg.files) != 30 || len(msg.repos) != 1 || filepath.Base(msg.repos[0]) != "child" {
		t.Fatalf("command scan: %d files, repos %v", len(msg.files), msg.repos)
	}
	// Without the files, an Update that scans again finds nothing.
	if err := os.RemoveAll(o.Workspace); err != nil {
		t.Fatal(err)
	}
	next, _ = m.Update(msg)
	got = next.(model)
	if len(got.files) != 30 || len(got.repos) != 1 {
		t.Fatalf("assigned %d files, repos %v", len(got.files), got.repos)
	}
}

// TestAgentsLoadedKeepsNewerRepos: a scan that started before /add-dir does
// not replace the repositories /add-dir refreshed.
func TestAgentsLoadedKeepsNewerRepos(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	m.opts.AddDirs = []string{"/a"}
	m.repos = []string{"/a"}
	next, _ := m.Update(agentsLoadedMsg{repos: []string{"/stale"}, files: []string{"x.go"}, addDirs: 0})
	got := next.(model)
	if len(got.repos) != 1 || got.repos[0] != "/a" || len(got.files) != 1 {
		t.Fatalf("repos %v files %v", got.repos, got.files)
	}
}

// TestStylesAreCached: renderers get a shared style set; building one per
// call allocated lipgloss styles on every block.
func TestStylesAreCached(t *testing.T) {
	prev := themeName()
	t.Cleanup(func() { SetTheme(prev) })
	for _, plain := range []bool{true, false} {
		o := plainOpts()
		o.Plain = plain
		if stylesFor(o) != stylesFor(o) {
			t.Fatalf("plain=%v: style set rebuilt per call", plain)
		}
		if n := testing.AllocsPerRun(50, func() { _ = stylesFor(o) }); n != 0 {
			t.Fatalf("plain=%v: stylesFor allocates %v", plain, n)
		}
	}
	SetTheme("dark")
	dark := newStyles(false)
	SetTheme("light")
	light := newStyles(false)
	if dark == light || light.red.lipgloss().GetForeground() != lipgloss.Color("160") || dark.red.lipgloss().GetForeground() != lipgloss.Color("203") {
		t.Fatal("the cache is not keyed by theme")
	}
	if newStyles(true).plain != true || newStyles(false).plain {
		t.Fatal("plain flag")
	}
}

// TestRenderHeaderEmptyWorkspace: with no workspace the header shows the
// directory the TUI started in, captured once, not os.Getwd per frame.
func TestRenderHeaderEmptyWorkspace(t *testing.T) {
	start, _ := filepath.EvalSymlinks(t.TempDir())
	t.Chdir(start)
	o := plainOpts()
	o.Workspace = ""
	m := newModel(o)
	t.Chdir(t.TempDir())
	if got := RenderHeader(m.opts, 120); !strings.Contains(got, start) {
		t.Fatalf("header lacks the start directory %q:\n%s", start, got)
	}
}

// TestModelCopySize: the model is copied by value on every Update and View.
func TestModelCopySize(t *testing.T) {
	t.Parallel()
	if n := unsafe.Sizeof(model{}); n > 9<<10 {
		t.Fatalf("model is %d bytes, budget 9 KiB", n)
	}
}

// TestRuneBurstOneUpdate: a 20-rune burst is inserted in one Update.
func TestRuneBurstOneUpdate(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	m.width, m.height = 100, 40
	const text = "go to the end, up!?x"
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(text)})
	got := next.(model)
	if got.input.Value() != text {
		t.Fatalf("input %q", got.input.Value())
	}
	if got.metrics.updates != 1 {
		t.Fatalf("a 20-rune burst took %d Updates", got.metrics.updates)
	}
}

// TestRuneBurstKeepsKeyRunes: a burst whose runes act as keys still goes
// through the bindings rune by rune ("!" on an empty prompt is shell mode).
func TestRuneBurstKeepsKeyRunes(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	m.width, m.height = 100, 40
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("!ls")})
	got := next.(model)
	if !got.shellMode || got.input.Value() != "ls" {
		t.Fatalf("shell mode %v, input %q", got.shellMode, got.input.Value())
	}
	m = newModel(plainOpts())
	m.keymap = map[string]string{"q": "none"}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("aqb")})
	if v := next.(model).input.Value(); v != "ab" {
		t.Fatalf("an unbound rune was typed: %q", v)
	}
}

// TestSpaceJoin: joining spaced pieces equals spacing the whole.
func TestSpaceJoin(t *testing.T) {
	t.Parallel()
	pieces := []string{
		"", "\n", "text\n", "● a\n", "❯ p\n\n", "  ⎿  r\n", "partial", "● tail", "x\n● y\n", "\n● z\n", "✻ done\n",
	}
	for _, a := range pieces {
		for _, b := range pieces {
			want := spaceBlocks(a + b)
			if got := spaceJoin(spaceBlocks(a), spaceBlocks(b)); got != want {
				t.Fatalf("spaceJoin(%q, %q) = %q, want %q", a, b, got, want)
			}
		}
	}
}

// TestAgentViewSpacedOnce: the agent view as drawn equals spacing the raw
// view (what bodyView used to do on every frame), finished and running.
func TestAgentViewSpacedOnce(t *testing.T) {
	t.Parallel()
	started := time.Now().Add(-17 * time.Second)
	turns := []replayTask{
		{ID: "t1", Input: "Run ls, then cat nope, then read main.go.", State: core.TaskCompleted, Started: started, Events: parityEvents("t1", true), Output: "All done."},
		{ID: "t2", Input: "Now sleep.", State: core.TaskRunning, Started: started, Events: parityEvents("t2", false)},
	}
	viewer := agentModel(subagentEntry{TaskID: "t1", AgentID: "agt_x", SessionID: "ses_x", State: core.TaskRunning, Name: "x"})
	viewer.viewKey = "t1"
	viewer.view = &agentView{loading: true}
	viewer.viewNotes = []string{"● a note\n"}
	viewer = update(t, viewer, agentViewMsg{key: "t1", tasks: turns, width: viewer.width})
	if viewer.view.replay == nil {
		t.Fatal("no replay")
	}
	w := viewer.contentWidth()
	if got, want := viewer.agentViewSpaced(w), spaceBlocks(viewer.agentViewBody(w)); got != want {
		t.Fatalf("replay view:\n--- got\n%q\n--- want\n%q", got, want)
	}
	viewer.view.replay = nil
	viewer.view.entries = []map[string]any{{"role": "user", "content": "hi"}, {"role": "assistant", "content": "hello"}}
	if got, want := viewer.agentViewSpaced(w), spaceBlocks(viewer.agentViewBody(w)); got != want {
		t.Fatalf("transcript view:\n--- got\n%q\n--- want\n%q", got, want)
	}
}
