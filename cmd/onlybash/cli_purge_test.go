package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/sandbox"
)

func TestPurgeAsksBeforeItDeletes(t *testing.T) {
	var asked []string // the items of the last request to delete
	posts, about := 0, ""
	var plan core.PurgePlan
	fresh := func() {
		asked, posts = nil, 0
		plan = core.PurgePlan{Items: []core.PurgeItem{
			{ID: "ses_1", Kind: "conversation", What: "fix\x1b[2J it"},
			{ID: "history.jsonl", Kind: "prompts", What: "2 prompts typed in this project"},
		}, Stays: []string{"What was spent."}}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		out := plan
		if r.Method == "POST" {
			posts++
			var in struct {
				Path  string
				All   bool
				Items []string
			}
			_ = json.NewDecoder(r.Body).Decode(&in)
			asked, out.Path, about = in.Items, in.Path, in.Path
			if in.All {
				about = core.EveryProject
			}
			out.Items = nil
			for _, x := range plan.Items {
				if strings.Contains(strings.Join(asked, " "), x.ID) {
					out.Items = append(out.Items, x)
				}
			}
		} else {
			out.Path = r.URL.Query().Get("path")
			if r.URL.Query().Get("all") == "1" {
				out.Path = core.EveryProject
			}
		}
		_ = json.NewEncoder(w).Encode(out)
	}))
	defer srv.Close()
	term, cl := purgeTerminal, purgeClient
	defer func() { purgeTerminal, purgeClient = term, cl }()
	purgeClient = func() *client.Client { return client.New(srv.URL) }
	t.Setenv(sandbox.InCommand, "")
	dir := t.TempDir()
	t.Chdir(dir)
	run := func(terminal bool, answer string, args ...string) (int, string) {
		purgeTerminal = func() bool { return terminal }
		var out, errb bytes.Buffer
		code := purge(args, strings.NewReader(answer), &out, &errb)
		return code, out.String() + errb.String()
	}
	const both = "ses_1 history.jsonl"
	for _, c := range []struct {
		name     string
		terminal bool
		answer   string
		args     []string
		code     int
		items    string // what was deleted
		says     string
	}{
		{"yes", true, "y\n", []string{"app"}, exitOK, both, "Delete 2 items for "},
		{"no", true, "n\n", []string{"app"}, exitError, "", "Nothing was deleted"},
		{"enter", true, "\n", []string{"app"}, exitError, "", "Nothing was deleted"},
		{"the end of the input", true, "", []string{"app"}, exitError, "", "Nothing was deleted"},
		{"no terminal", false, "y\n", []string{"app"}, exitError, "", "add --yes"},
		{"no terminal, each", false, "y\ny\n", []string{"-i", "app"}, exitError, "", "add --yes"},
		{"a script", false, "", []string{"app", "--yes"}, exitOK, both, "Deleted 2 items"},
		{"a script, short", false, "", []string{"-y", "app"}, exitOK, both, "Deleted 2 items"},
		{"a dry run", true, "y\n", []string{"app", "--dry-run"}, exitOK, "", "Dry run: 2 items would be deleted"},
		{"a dry run wins", false, "", []string{"--yes", "app", "--dry-run"}, exitOK, "", "Dry run"},
		{"a dry run as JSON", false, "", []string{"app", "--dry-run", "--json"}, exitOK, "", `"history.jsonl"`},
		{"each", true, "n\ny\n", []string{"app", "-i"}, exitOK, "history.jsonl", "Deleted 1 item."},
		{"each, none", true, "n\n", []string{"app", "-i"}, exitError, "", "Nothing was deleted"},
		{"no path, a script", false, "1\ny\n", nil, exitUsage, "", "takes one folder"},
		{"no path, JSON", true, "1\n", []string{"--dry-run", "--json"}, exitUsage, "", "takes one folder"},
		{"an empty path", true, "y\n", []string{"", "--yes"}, exitUsage, "", "takes one folder"},
		{"two paths", true, "y\n", []string{"a", "b"}, exitUsage, "", "takes one folder"},
		{"each and yes", true, "y\n", []string{"a", "-i", "-y"}, exitUsage, "", "leave out"},
		{"JSON alone", true, "y\n", []string{"a", "--json"}, exitUsage, "", "--json needs"},
		{"an unknown option", true, "y\n", []string{"a", "--yes", "--everything"}, exitUsage, "", "everything"},
		{"all and a path", true, "y\n", []string{"a", "--yes", "--all"}, exitUsage, "", "leave out the folder"},
	} {
		fresh()
		code, text := run(c.terminal, c.answer, c.args...)
		if code != c.code || strings.Join(asked, " ") != c.items || !strings.Contains(text, c.says) || (posts > 0) != (c.items != "") {
			t.Errorf("%s: code %d, %d posts, items %v:\n%s", c.name, code, posts, asked, text)
		}
		if strings.Contains(text, "\x1b") {
			t.Errorf("%s: an escape sequence of a name reaches the terminal", c.name)
		}
		if strings.HasSuffix(c.name, "as JSON") {
			var got core.PurgePlan
			if err := json.Unmarshal([]byte(text), &got); err != nil || got.Path != filepath.Join(dir, "app") {
				t.Errorf("%s: %v, path %q", c.name, err, got.Path)
			}
		} else if c.code == exitOK && !strings.Contains(text, filepath.Join(dir, "app")) {
			t.Errorf("%s: no full path in\n%s", c.name, text)
		}
		if i, j := strings.Index(text, "fix"), strings.Index(text, "[y/N]"); j >= 0 && (i < 0 || i > j) {
			t.Errorf("%s: asks before it lists:\n%s", c.name, text)
		}
	}

	// Every project, and one picked from the list.
	for _, c := range []struct {
		name     string
		terminal bool
		answer   string
		args     []string
		code     int
		items    string
		about    string
		says     string
	}{
		{"all", true, "y\n", []string{"--all"}, exitOK, both, core.EveryProject, "Delete 2 items for every project from this computer?"},
		{"all, no", true, "\n", []string{"--all"}, exitError, "", "", "Nothing was deleted"},
		{"all, a script", false, "", []string{"--all", "-y"}, exitOK, both, core.EveryProject, "Deleted 2 items"},
		{"all, nobody", false, "y\n", []string{"--all"}, exitError, "", "", "add --yes"},
		{"all, a dry run", false, "", []string{"--all", "--dry-run"}, exitOK, "", "", "Purge plan for every project:"},
		{"the second", true, "2\ny\n", nil, exitOK, both, "/w/old", "Delete 2 items for /w/old "},
		{"the first, a dry run", true, "1\n", []string{"--dry-run"}, exitOK, "", "", "Purge plan for /w/new:"},
		{"none", true, "\n", nil, exitError, "", "", "Nothing was deleted"},
		{"no such number", true, "3\ny\n", nil, exitError, "", "", "not a number of the list"},
		{"a name", true, "old\ny\n", nil, exitError, "", "", "not a number of the list"},
	} {
		fresh()
		about = ""
		now := time.Now()
		plan.Items[0].Dir, plan.Items[0].LastUsed = "/w/old", now.Add(-48*time.Hour)
		if len(c.args) == 0 || c.args[0] == "--dry-run" {
			plan.Items = append(plan.Items, core.PurgeItem{ID: "ses_2", Kind: "conversation", Dir: "/w/new", LastUsed: now})
			if c.items != "" {
				c.items += " ses_2"
				c.says = strings.Replace(c.says, "2 items", "3 items", 1)
			}
		}
		code, text := run(c.terminal, c.answer, c.args...)
		if code != c.code || strings.Join(asked, " ") != c.items || about != c.about || !strings.Contains(text, c.says) {
			t.Errorf("%s: code %d, items %v about %q:\n%s", c.name, code, asked, about, text)
		}
		if i, j := strings.Index(text, "/w/new"), strings.Index(text, "/w/old"); len(c.args) == 0 && (i < 0 || i > j) {
			t.Errorf("%s: the one used last is not first:\n%s", c.name, text)
		}
	}

	// A command that OnlyBash runs may look, not delete.
	t.Setenv(sandbox.InCommand, "1")
	for args, want := range map[string]int{"app --yes": exitError, "app": exitError, "app -i": exitError, "app --dry-run": exitOK} {
		fresh()
		if code, text := run(true, "y\ny\n", strings.Fields(args)...); code != want || posts != 0 || want != exitOK && !strings.Contains(text, "yourself") {
			t.Errorf("%s in a command: %d, %d posts\n%s", args, code, posts, text)
		}
	}
	t.Setenv(sandbox.InCommand, "")

	fresh()
	plan.Running = []core.PurgeItem{{ID: "ses_1", What: "fix it", Problem: "a turn is not finished"}}
	if code, text := run(true, "y\n", "app", "--yes"); code != exitError || posts != 0 || !strings.Contains(text, "a turn is not finished") {
		t.Errorf("running: %d, %d posts\n%s", code, posts, text)
	}
	fresh()
	plan.Items[1].Problem = "/x is a link"
	if code, text := run(false, "", "app", "--yes"); code != exitError || strings.Join(asked, " ") != both ||
		!strings.Contains(text, "Deleted 1 item.") || !strings.Contains(text, "Couldn't delete:") || strings.Count(text, "/x is a link") != 2 {
		t.Errorf("a link: %d %v\n%s", code, asked, text)
	}
	fresh()
	plan.Items = nil
	if code, text := run(true, "y\n", "app"); code != exitError || posts != 0 || !strings.Contains(text, "nothing is kept") {
		t.Errorf("nothing: %d\n%s", code, text)
	}
}
