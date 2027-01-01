package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/sandbox"
	"github.com/jymchng/onlybash/internal/tui"
)

// lineQuestion asks on tty; agreed says afterwards whether the answer was taken
// for a yes.
type lineQuestion struct {
	name, question, yes, no string
	start                   func(t *testing.T, tty *os.File) (ask func(), agreed func() bool)
}

func writeAll(t *testing.T, files map[string]string) {
	t.Helper()
	for path, text := range files {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func lineQuestions() []lineQuestion {
	return []lineQuestion{
		{"trust", "Do you trust this folder?", "yes", "no", func(t *testing.T, tty *os.File) (func(), func() bool) {
			project := unpacked(t)
			if err := os.MkdirAll(filepath.Join(project, ".git"), 0o755); err != nil {
				t.Fatal(err)
			}
			return func() { mayStart(".", false, tty, tty) }, func() bool { return config.TrustedRepository(project) }
		}},
		{"imports", "Load files from outside this folder?", "y", "n", func(t *testing.T, tty *os.File) (func(), func() bool) {
			_, project := configHome(t)
			outside := filepath.Join(t.TempDir(), "mine.md")
			writeAll(t, map[string]string{outside: "mine", filepath.Join(project, "CLAUDE.md"): "@" + outside})
			return func() { mayStart(".", false, tty, tty) }, func() bool { return config.InstructionImports(project).Outside }
		}},
		{"hooks", "Let these hooks run?", "y", "n", func(t *testing.T, tty *os.File) (func(), func() bool) {
			_, status := hooksFolder(t)
			return func() { hooksCommand([]string{"approve"}, tty, tty, tty) }, func() bool { return status() == hooks.StatusApproved }
		}},
		{"auto mode", "Reset auto mode configuration", "y", "n", func(t *testing.T, tty *os.File) (func(), func() bool) {
			home, _ := configHome(t)
			t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(t.TempDir(), "none.json"))
			writeAll(t, map[string]string{filepath.Join(home, "settings.json"): `{"autoMode":{"allow":["Mine"]}}`})
			return func() { resetRules(tty, false, tty, tty) }, func() bool { has, _ := config.HasAutoMode(); return !has }
		}},
		{"plugin", "It runs with your rights.", "y", "n", func(t *testing.T, tty *os.File) (func(), func() bool) {
			configHome(t)
			wd := t.TempDir()
			writeAll(t, map[string]string{filepath.Join(wd, "src/.claude-plugin/plugin.json"): `{"name":"demo","version":"1.0"}`, filepath.Join(wd, "src/commands/go.md"): "Go"})
			c := pluginCLI{wd: wd, in: tty, interactive: true, out: tty, err: tty}
			return func() { c.run(context.Background(), []string{"install", "./src"}) }, func() bool {
				st, err := config.PluginStore().State()
				return err == nil && len(st.Plugins) > 0
			}
		}},
		{"import", "Which ones?", "all", "none", func(t *testing.T, tty *os.File) (func(), func() bool) {
			own, _ := configHome(t)
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("CODEX_HOME", "")
			writeAll(t, map[string]string{filepath.Join(home, ".codex/prompts/a.md"): "new a"})
			was := purgeTerminal
			t.Cleanup(func() { purgeTerminal = was })
			purgeTerminal = func() bool { return true }
			return func() { runImportFrom([]string{"codex"}, tty, tty, tty) }, func() bool {
				_, err := os.Stat(filepath.Join(own, "commands", "a.md"))
				return err == nil
			}
		}},
		{"MCP import", "Which ones?", "all", "none", func(t *testing.T, tty *os.File) (func(), func() bool) {
			_, project := configHome(t)
			file := filepath.Join(t.TempDir(), "desktop.json")
			writeAll(t, map[string]string{file: `{"mcpServers":{"db":{"command":"db-server"}}}`})
			return func() { mcpImport(project, []string{file}, tty, tty, tty) }, func() bool {
				entries, _ := config.MCPEntries(project)
				return len(entries) > 0
			}
		}},
		{"purge", "This can't be undone.", "y", "n", func(t *testing.T, tty *os.File) (func(), func() bool) {
			configHome(t)
			deleted := false
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				deleted = deleted || r.Method == http.MethodPost
				_ = json.NewEncoder(w).Encode(core.PurgePlan{Path: "/x", Items: []core.PurgeItem{{ID: "ses_1", Kind: "conversation", What: "fix it"}}})
			}))
			t.Cleanup(srv.Close)
			terminal, cl := purgeTerminal, purgeClient
			t.Cleanup(func() { purgeTerminal, purgeClient = terminal, cl })
			purgeTerminal, purgeClient = func() bool { return true }, func() *client.Client { return client.New(srv.URL) }
			return func() { purge([]string{"app"}, tty, tty, tty) }, func() bool { return deleted }
		}},
		{"schedule", "Save this schedule?", "y", "n", func(t *testing.T, tty *os.File) (func(), func() bool) {
			saved := false
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				saved = saved || r.URL.Query().Get("dry_run") != "true"
				var in core.ScheduleRequest
				_ = json.NewDecoder(r.Body).Decode(&in)
				if s, err := core.NewSchedule(in, time.Now(), time.Local); err == nil {
					_ = json.NewEncoder(w).Encode(s.View(3, time.Local))
				}
			}))
			t.Cleanup(srv.Close)
			was := scheduleTerminal
			t.Cleanup(func() { scheduleTerminal = was })
			scheduleTerminal = func() bool { return true }
			return func() { scheduleAdd([]string{"--every", "2h", "--server", srv.URL, "check"}, tty, tty, tty) }, func() bool { return saved }
		}},
		{"worktree", "Choose 1 or 2", "2", "1", func(t *testing.T, tty *os.File) (func(), func() bool) {
			t.Setenv("HOME", t.TempDir())
			repo := t.TempDir()
			for _, args := range [][]string{{"init", "-q"}, {"-c", "user.email=a@b", "-c", "user.name=t", "commit", "-q", "--allow-empty", "-m", "init"}} {
				if out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput(); err != nil {
					t.Fatalf("git %v: %s", args, out)
				}
			}
			tree, err := createWorktree(context.Background(), repo, "try", "", false)
			if err != nil {
				t.Fatal(err)
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, `{"tasks":[],"shells":[]}`) }))
			t.Cleanup(srv.Close)
			t.Chdir(tree.Path)
			q := &quitTree{path: tree.Path, main: tree.Repo, base: tree.Base, branch: tree.Branch}
			return func() {
					q.leave(context.Background(), client.New(srv.URL), tui.Quit{SessionID: "ses_me", Named: true}, nil, tty, tty)
				}, func() bool {
					_, err := os.Stat(tree.Path)
					return os.IsNotExist(err)
				}
		}},
		{"a mistyped command", "Run it?", "y", "n", func(t *testing.T, tty *os.File) (func(), func() bool) {
			var run []string
			return func() { _, run, _ = confirmTypo([]string{"statsu"}, tty, true, tty) }, func() bool { return len(run) > 0 }
		}},
	}
}

// A line question waits for an answer typed after it.
func TestALineQuestionWaitsForItsAnswer(t *testing.T) {
	for _, q := range lineQuestions() {
		for _, yes := range []bool{false, true} {
			early, late := q.yes, q.no
			if yes {
				early, late = q.no, q.yes
			}
			t.Run(q.name+", then "+late, func(t *testing.T) {
				t.Setenv("TERM", "dumb")
				t.Setenv(sandbox.InCommand, "")
				person, tty := pseudoTerminal(t)
				ask, agreed := q.start(t, tty)
				screen := watch(t, person)
				_, _ = person.WriteString(early + "\n")
				if !screen.wait(early) {
					t.Fatal("the terminal did not echo")
				}
				done := make(chan struct{})
				go func() { ask(); close(done) }()
				if !screen.wait(q.question) {
					t.Fatalf("no question: %q", screen.text())
				}
				_, _ = person.WriteString(late + "\n")
				select {
				case <-done:
				case <-time.After(20 * time.Second):
					t.Fatalf("it still waits: %q", screen.text())
				}
				if agreed() != yes {
					t.Errorf("agreed: %v, want %v: %q", agreed(), yes, screen.text())
				}
				if !screen.has("does not answer it") {
					t.Errorf("nothing says what became of the text: %q", screen.text())
				}
			})
		}
	}
}

// The Enter after the question does not send a word begun before it.
func TestALineQuestionDropsABegunLine(t *testing.T) {
	t.Setenv("TERM", "dumb")
	t.Setenv(sandbox.InCommand, "")
	q := lineQuestions()[0]
	person, tty := pseudoTerminal(t)
	ask, agreed := q.start(t, tty)
	screen := watch(t, person)
	_, _ = person.WriteString("yes")
	if !screen.wait("yes") {
		t.Fatal("the terminal did not echo")
	}
	done := make(chan struct{})
	go func() { ask(); close(done) }()
	screen.wait(q.question)
	_, _ = person.WriteString("\n")
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatalf("it still waits: %q", screen.text())
	}
	if agreed() {
		t.Errorf("an empty line was taken for a yes: %q", screen.text())
	}
}

// A yes that was not sent with Enter is none, also when the input ends.
func TestTheEndOfTheInputSendsNoAnswer(t *testing.T) {
	for _, q := range lineQuestions() {
		if q.name == "a mistyped command" { // an empty answer runs it
			continue
		}
		t.Run(q.name, func(t *testing.T) {
			t.Setenv("TERM", "dumb")
			t.Setenv(sandbox.InCommand, "")
			person, tty := pseudoTerminal(t)
			ask, agreed := q.start(t, tty)
			screen := watch(t, person)
			done := make(chan struct{})
			go func() { ask(); close(done) }()
			if !screen.wait(q.question) {
				t.Fatalf("no question: %q", screen.text())
			}
			_, _ = person.WriteString(q.yes + "\x04\x04")
			select {
			case <-done:
			case <-time.After(20 * time.Second):
				t.Fatalf("it still waits: %q", screen.text())
			}
			if agreed() {
				t.Errorf("it was taken for a yes: %q", screen.text())
			}
		})
	}
}

// The question about a folder is asked again after a line that is no answer.
func TestTheTrustQuestionIsAskedAgain(t *testing.T) {
	t.Setenv("TERM", "dumb")
	t.Setenv(sandbox.InCommand, "")
	q := lineQuestions()[0]
	person, tty := pseudoTerminal(t)
	ask, agreed := q.start(t, tty)
	screen := watch(t, person)
	done := make(chan struct{})
	go func() { ask(); close(done) }()
	screen.wait(q.question)
	_, _ = person.WriteString("fix the bug\n")
	if !screen.wait("Please answer y or n") {
		t.Fatalf("not asked again: %q", screen.text())
	}
	_, _ = person.WriteString("y\n")
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatalf("it still waits: %q", screen.text())
	}
	if !agreed() {
		t.Errorf("a yes was not taken: %q", screen.text())
	}
}

// A script that pipes its answers in writes them before the questions.
func TestAPipeAnswersInAdvance(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	_, _ = io.WriteString(w, "y\n1\n")
	w.Close()
	a := answersFrom(r)
	var out strings.Builder
	for _, want := range []string{"y\n", "1\n"} {
		if got, err := a.ask(&out, "? "); got != want || err != nil {
			t.Errorf("%q, %v, want %q", got, err, want)
		}
	}
	if out.String() != "? ? " {
		t.Errorf("it wrote %q", out.String())
	}
}
