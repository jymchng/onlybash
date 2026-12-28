package tui

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

// lookServer knows the conversations of pickerRows, and one each of the
// folders in others.
func lookServer(t *testing.T, others map[string]string) (*client.Client, *[]string) {
	t.Helper()
	asked := new([]string)
	reply := func(w http.ResponseWriter, v any) { _ = json.NewEncoder(w).Encode(v) }
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/sessions/details":
			reply(w, map[string]any{"sessions": []core.SessionDetails{
				{SessionID: "ses_a", Branch: "main", Bytes: 1_234_567},
				{SessionID: "ses_b", Branch: "feature/a-very-long-name-of-a-branch", Background: true, Bytes: 4200},
				{SessionID: "ses_c", Title: "Named since", Branch: "main"},
				{SessionID: "ses_tree", Branch: "other"},
			}})
		case r.URL.Path == "/v1/tasks":
			var tasks []*core.Task
			for id, dir := range others {
				tasks = append(tasks, &core.Task{SessionID: id, Input: "work in " + filepath.Base(dir), CreatedAt: time.Now(), Metadata: map[string]string{"project_dir": dir}})
			}
			reply(w, map[string]any{"tasks": tasks})
		case r.Method == "PATCH":
			b, _ := io.ReadAll(r.Body)
			*asked = append(*asked, r.URL.Path+" "+strings.TrimSpace(string(b)))
			reply(w, map[string]any{})
		case strings.HasSuffix(r.URL.Path, "/transcript"):
			var entries []map[string]any
			for i := range 40 {
				entries = append(entries, map[string]any{"role": "user", "content": fmt.Sprint("question ", i)}, map[string]any{"role": "assistant", "content": fmt.Sprint("answer ", i, " \x1b[2J")})
			}
			reply(w, map[string]any{"entries": entries[60:], "total": 80, "offset": 60})
		default:
			reply(w, map[string]any{"sessions": []any{}})
		}
	}))
	t.Cleanup(ts.Close)
	return client.New(ts.URL), asked
}

func pressPicker(p *ResumePicker, keys ...string) (action ResumeAction) {
	for _, k := range keys {
		msg := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
		if km, ok := keyMsgFor(k); ok && len([]rune(k)) > 1 {
			msg = km
		}
		var cmd tea.Cmd
		cmd, action = p.Update(msg)
		settle(p, cmd)
	}
	return action
}

// The rows say the branch, the age and the size, and mark conversations of
// the background; a narrow window keeps the title.
func TestResumeRowsHaveDetails(t *testing.T) {
	c, _ := lookServer(t, nil)
	p := newResumePicker(c, t.TempDir(), pickerRows(), plainStyles, new(model).errText)
	settle(p, p.Start())
	wantView(t, pickerView(p, 120), "❯ Release notes · 3 hours ago · main · 1.2 MB · ses_a",
		"Parser · bg · 3 hours ago · feature/a-very-long-nam… · 4 KB · ses_b", "Named since · 3 hours ago · main")
	p.rows[1].title = strings.Repeat("a title that is long ", 4)
	p.refresh()
	view := p.View(60, 24)
	wantView(t, view, "a title that is long a title", " · bg · 3 hours ago")
	for _, l := range strings.Split(view, "\n") {
		if ansi.StringWidth(l) >= 60 {
			t.Errorf("too wide: %q", l)
		}
	}
}

// Space shows the end of a conversation, also after a search with ctrl+v;
// letters are text only in a search.
func TestResumePreview(t *testing.T) {
	c, _ := lookServer(t, nil)
	p := newResumePicker(c, t.TempDir(), pickerRows(), plainStyles, new(model).errText)
	pressPicker(p, "j", "j", "k", "space")
	view := p.View(80, 24)
	wantView(t, view, "Parser · 3 hours ago", "answer 39", "60 earlier messages", "space back")
	if strings.Contains(view, "question 31") || strings.Contains(view, "\x1b") {
		t.Fatalf("not the end, or not safe:\n%s", view)
	}
	pressPicker(p, "up", "up", "up")
	if v := p.View(80, 24); v == view || strings.Contains(v, "answer 39") {
		t.Fatalf("it does not scroll:\n%s", v)
	}
	pressPicker(p, "space")
	wantView(t, pickerView(p, 80), "❯ Parser")
	pressPicker(p, "/", "k", "space", "j")
	if p.Query() != "k j" {
		t.Fatalf("query %q", p.Query())
	}
	pressPicker(p, "ctrl+u", "p", "a", "r", "s", "ctrl+v")
	wantView(t, p.View(80, 24), "Parser", "answer 39")
	if a := pressPicker(p, "enter"); a != ResumeChosen || p.Selected() != "ses_b" {
		t.Fatalf("enter in the preview: %v %q", a, p.Selected())
	}
}

func TestResumeRenames(t *testing.T) {
	c, asked := lookServer(t, nil)
	p := newResumePicker(c, t.TempDir(), pickerRows(), plainStyles, new(model).errText)
	pressPicker(p, "down", "ctrl+r", "ctrl+u", "j", "space", "b")
	wantView(t, pickerView(p, 100), "❯ Name: j b▏", "enter save the name")
	pressPicker(p, "esc")
	wantView(t, pickerView(p, 100), "❯ Parser")
	pressPicker(p, "ctrl+r", " ", "2", "enter")
	wantView(t, pickerView(p, 100), "❯ Parser 2")
	if len(*asked) != 1 || (*asked)[0] != `/v1/sessions/ses_b {"title":"Parser 2"}` {
		t.Fatalf("%q", *asked)
	}
	pressPicker(p, "p", "a", "r", "s", "e", "r", " ", "2") // the search knows it
	if got := p.Shown(); len(got) != 1 || got[0] != "ses_b" {
		t.Fatalf("%q", got)
	}
}

// Ctrl+A lists every project, ctrl+w the worktrees of the repository, ctrl+b
// this branch; each twice goes back.
func TestResumeWidens(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	root := t.TempDir()
	here, tree, other := filepath.Join(root, "shop"), filepath.Join(root, "tree"), filepath.Join(root, "other app")
	for _, args := range [][]string{{"init", "-q", "-b", "main", here}, {"-C", here, "-c", "user.name=a", "-c", "user.email=a@b", "commit", "-q", "--allow-empty", "-m", "x"},
		{"-C", here, "worktree", "add", "-q", "-b", "other", tree}} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
	}
	if err := os.Mkdir(other, 0o755); err != nil {
		t.Fatal(err)
	}
	c, _ := lookServer(t, map[string]string{"ses_a": here, "ses_tree": tree, "ses_far": other, "ses_gone": filepath.Join(root, "gone")})
	p := newResumePicker(c, here, pickerRows(), plainStyles, new(model).errText)
	settle(p, p.Start())
	has := func(want ...string) {
		t.Helper()
		got := p.Shown()
		ok := len(got) == len(want)
		for _, id := range want {
			ok = ok && strings.Contains(strings.Join(got, " ")+" ", id+" ")
		}
		if !ok {
			t.Fatalf("lists %q, want %q\n%s", got, want, pickerView(p, 100))
		}
	}
	wantView(t, pickerView(p, 200), "ctrl+a all projects", "ctrl+w all worktrees", "ctrl+b this branch")
	pressPicker(p, "ctrl+b")
	has("ses_a", "ses_c")
	wantView(t, pickerView(p, 100), "branch main")
	pressPicker(p, "ctrl+b")
	has("ses_a", "ses_b", "ses_c", "ses_d")
	pressPicker(p, "ctrl+w")
	has("ses_a", "ses_tree")
	wantView(t, pickerView(p, 100), "all worktrees of this repository", "work in tree · just now · tree · other")
	pressPicker(p, "ctrl+a")
	has("ses_a", "ses_tree", "ses_far", "ses_gone")
	wantView(t, pickerView(p, 100), "all projects", "ctrl+a this folder")
	for id, want := range map[string]ResumePlace{"ses_a": PlaceHere, "ses_tree": PlaceTree, "ses_far": PlaceElsewhere, "ses_gone": PlaceHere} {
		for p.sel = 0; p.Selected() != id; p.sel++ {
		}
		if _, got := p.Place(); got != want {
			t.Errorf("%s opens at %d, want %d", id, got, want)
		}
	}
	pressPicker(p, "ctrl+a")
	has("ses_a", "ses_b", "ses_c", "ses_d")
	if got := CopyResume(other, "ses_far"); !strings.Contains(got, "cd '"+other+"' && onlybash --resume ses_far") && os.PathSeparator == '/' {
		t.Errorf("%q", got)
	}
}

// The chosen conversation of another worktree opens there, in this
// terminal; that of another project does not.
func TestResumeElsewhere(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	here, tree, other := t.TempDir(), t.TempDir(), t.TempDir()
	t.Chdir(here)
	m := newModel(plainOpts())
	m.width, m.height, m.sessionID = 100, 40, "ses_1"
	asked := ""
	m.opts.AskToMove = func(dir string, _ io.Reader, _ io.Writer) (bool, func(), error) { asked = dir; return true, nil, nil }
	open := func(dir string) {
		m.openResumePicker(resumeListMsg{command: "/resume", dir: here, rows: []resumeRow{{id: "ses_2", title: "T", dir: dir, when: time.Now()}}})
		m.resumePanel.look.tops = []string{here, tree}
		m.updateResumePicker(tea.KeyMsg{Type: tea.KeyEnter})
	}
	open(other)
	if last := m.history[len(m.history)-1]; m.moved != nil || !strings.Contains(stripANSI(last), "onlybash --resume ses_2") {
		t.Fatalf("%+v %s", m.moved, last)
	}
	open(tree)
	if e := m.moved; asked != tree || e == nil || e.Dir != tree || e.SessionID != "ses_2" || !e.Resumed || e.Attached {
		t.Fatalf("asked about %q, %+v", asked, e)
	}
}
