package tui

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

// treesOf makes a repository with a second worktree.
func treesOf(t *testing.T) (here, tree string) {
	t.Helper()
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	root := t.TempDir()
	here, tree = filepath.Join(root, "shop"), filepath.Join(root, "tree")
	for _, args := range [][]string{{"init", "-q", "-b", "main", here}, {"-C", here, "-c", "user.name=a", "-c", "user.email=a@b", "commit", "-q", "--allow-empty", "-m", "x"},
		{"-C", here, "worktree", "add", "-q", "-b", "other", tree}} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
	}
	return here, tree
}

// /resume in a folder without a conversation of its own opens the list, and
// ctrl+a in it shows those of the others.
func TestResumeListWithoutOwnConversations(t *testing.T) {
	other := t.TempDir()
	c, _ := lookServer(t, map[string]string{"ses_far": other})
	m := newModel(plainOpts())
	m.width, m.height, m.opts.Client = 100, 40, c
	settle0 := m.openResumePicker(resumeListMsg{command: "/resume", dir: "/w"})
	p := m.resumePanel
	if p == nil {
		t.Fatal("no list")
	}
	settle(p, settle0)
	view := pickerView(p, 100)
	wantView(t, view, "No conversations in this project. ctrl+a lists those of all projects.", "esc cancel", "ctrl+a all projects")
	if strings.Contains(view, "enter resume") {
		t.Errorf("keys for no row:\n%s", view)
	}
	pressPicker(p, "ctrl+a")
	wantView(t, pickerView(p, 100), "❯ work in "+filepath.Base(other))
}

func TestResumeFindsNamesInTheWorktrees(t *testing.T) {
	here, tree := treesOf(t)
	t.Chdir(here)
	session := func(id, title string) *core.Session { return &core.Session{ID: id, Title: title} }
	names := []*core.Session{session("ses_here", "Menu"), session("ses_tree", "Phones"), session("ses_far", "Phones"),
		session("ses_1", "Twice"), session("ses_2", "Twice"), session("ses_gone", "Gone")}
	dirs := map[string]string{"ses_here": here, "ses_tree": tree, "ses_far": t.TempDir(), "ses_1": here, "ses_2": tree, "ses_gone": filepath.Join(tree, "gone")}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		reply := func(v any) { _ = json.NewEncoder(w).Encode(v) }
		switch {
		case r.URL.Path == "/v1/sessions" && q.Get("archived") == "true":
			reply(map[string]any{"sessions": []any{}})
		case r.URL.Path == "/v1/sessions" && r.Method == "GET":
			reply(map[string]any{"sessions": names})
		case r.URL.Path == "/v1/tasks":
			var tasks []*core.Task
			for id, dir := range dirs {
				if q.Get("project_dir") == "" || q.Get("exact_dir") != "" && dir == here {
					tasks = append(tasks, &core.Task{SessionID: id, Input: "x", CreatedAt: time.Now(), Metadata: map[string]string{"project_dir": dir}})
				}
			}
			reply(map[string]any{"tasks": tasks})
		case strings.HasPrefix(r.URL.Path, "/v1/sessions/ses_") && r.Method == "GET" && !strings.HasSuffix(r.URL.Path, "/transcript"):
			reply(session(filepath.Base(r.URL.Path), "T"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()
	run := func(name string) any {
		t.Helper()
		m := newModel(plainOpts())
		m.opts.Client = client.New(ts.URL)
		return m.resumeCommand(name)()
	}
	if msg, ok := run("phones").(resumeListMsg); !ok || msg.there == nil || msg.there.id != "ses_tree" || msg.there.dir != tree {
		t.Errorf("one of another worktree: %+v", msg)
	}
	for name, id := range map[string]string{"menu": "ses_here", "gone": "ses_gone"} { // a folder that is gone: it opens here
		if msg, ok := run(name).(resumedMsg); !ok || msg.id != id || msg.err != nil {
			t.Errorf("%s: %+v", name, msg)
		}
	}
	if msg, ok := run("twice").(resumeListMsg); !ok || msg.there != nil || msg.query != "twice" || !msg.trees {
		t.Errorf("two of a name: %+v", msg)
	}
	if msg, ok := run("nothing").(resumeListMsg); !ok || msg.query != "nothing" || msg.trees {
		t.Errorf("none of a name: %+v", msg)
	}

	// The list then has those of all worktrees.
	m := newModel(plainOpts())
	m.width, m.height, m.opts.Client = 100, 40, client.New(ts.URL)
	settle0 := m.openResumePicker(run("twice").(resumeListMsg))
	settle(m.resumePanel, settle0)
	wantView(t, pickerView(m.resumePanel, 100), "all worktrees of this repository", "Search: twice▏")

	// The folders of another machine are not looked for on this one.
	if got, err := NamedInTrees(context.Background(), m.opts.Client, here, "phones", map[string]string{"ses_tree": "Phones"}, true); len(got) != 0 || err != nil {
		t.Errorf("%v %v", got, err)
	}
	// A folder that is gone, behind a link (or a short name of Windows).
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(tree, link); err == nil && !inTrees([]string{here, tree}, filepath.Join(link, "gone", "too")) {
		t.Error("it is not found behind a link")
	}
}
