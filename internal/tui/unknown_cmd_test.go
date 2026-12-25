package tui

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/skills"
)

// unknownModel talks to a server whose skills are list; tasks counts turns.
func unknownModel(t *testing.T, list *[]skills.Skill, tasks *atomic.Int32) model {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/skills" && list != nil:
			_ = json.NewEncoder(w).Encode(map[string]any{"skills": *list})
		case r.URL.Path == "/v1/skills":
			http.Error(w, "broken", http.StatusInternalServerError)
		default:
			if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/tasks") {
				tasks.Add(1)
			}
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	t.Cleanup(srv.Close)
	o := plainOpts()
	o.Client, o.AgentID = client.New(srv.URL), "agt_main"
	m := newModel(o)
	m.width, m.height = 100, 30
	return m
}

// enterLine types text and presses Enter once.
func enterLine(t *testing.T, m model, text string) model {
	t.Helper()
	for _, r := range text {
		next, _ := m.Update(keyRunes(string(r)))
		m = next.(model)
	}
	wasRunning := m.running
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m = next.(model); m.running && !wasRunning {
		return m // a turn started: its timers never end
	}
	return runCmds(t, m, cmd)
}

func shownHistory(m model) string { return stripANSI(strings.Join(m.history, "")) }

func TestUnknownCommandIsNotSent(t *testing.T) {
	var tasks atomic.Int32
	m := unknownModel(t, &[]skills.Skill{}, &tasks)
	for line, want := range map[string]string{
		"/hepl":          "Unknown command: /hepl. Did you mean /help?",
		"/forkk now":     "Unknown command: /forkk. Did you mean /fork?",
		"/zzzzzz a b":    "Unknown command: /zzzzzz\n",
		"/loop 5m check": "Unknown command: /loop",
	} {
		n := m
		n = enterLine(t, n, line)
		if got := shownHistory(n); !strings.Contains(got, want) || !strings.Contains(got, line) {
			t.Errorf("%s: want %q in\n%s", line, want, got)
		}
		if n.running || n.composedInput() != "" {
			t.Errorf("%s: running %v, input %q", line, n.running, n.composedInput())
		}
		if n = pressKey(t, n, tea.KeyUp); n.composedInput() != line {
			t.Errorf("↑ gives %q, want %q", n.composedInput(), line)
		}
	}
	narrow := m
	narrow.width = 60
	if got := shownHistory(enterLine(t, narrow, "/permisions list")); !strings.Contains(got, "/permissions?") {
		t.Errorf("the suggestion is cut at 60 columns:\n%s", got)
	}
	busy := m
	busy.running = true
	if busy = enterLine(t, busy, "/hepl"); len(busy.queued) != 0 || !strings.Contains(shownHistory(busy), "Unknown command: /hepl") {
		t.Errorf("while a turn runs: queue %q\n%s", busy.queued, shownHistory(busy))
	}
	if tasks.Load() != 0 {
		t.Errorf("%d turns started", tasks.Load())
	}
}

func TestOrdinarySlashTextIsAPrompt(t *testing.T) {
	t.Parallel()
	for _, line := range []string{"/var/log/syslog is full", "/-- a comment", "/"} {
		m := newModel(plainOpts())
		if m.isCommand(line) {
			t.Errorf("%q taken for a command", line)
		}
	}
	o := plainOpts()
	o.DisableSlashCommands = true
	if m := newModel(o); m.isCommand("/hepl") || m.isCommand("/help") {
		t.Error("--disable-slash-commands: / is only text")
	}
}

// A skill that is not listed yet, or that was written after the list was
// read, runs; without an answer the name is not called unknown.
func TestSkillNotListedYetRuns(t *testing.T) {
	var tasks atomic.Int32
	list := []skills.Skill{{Name: "deploy", UserInvocable: true, ModelInvocable: true}}
	m := unknownModel(t, &list, &tasks)
	for _, r := range "/deploy prod" {
		next, _ := m.Update(keyRunes(string(r)))
		m = next.(model)
	}
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	next, _ = next.(model).Update(cmd())
	if n := next.(model); !n.running || !strings.Contains(shownHistory(n), "❯ /deploy prod") || strings.Contains(shownHistory(n), "Unknown") {
		t.Fatalf("running %v\n%s", n.running, shownHistory(n))
	}

	broken := enterLine(t, unknownModel(t, nil, &tasks), "/deploy")
	if got := shownHistory(broken); strings.Contains(got, "Unknown") || !strings.Contains(got, "/deploy did not run") || broken.running {
		t.Fatalf("without the skills:\n%s", got)
	}
}

func TestLaunchPromptThatIsACommand(t *testing.T) {
	o := plainOpts()
	o.InitialPrompt = "/hepl"
	m := newModel(o)
	if m.running {
		t.Fatal("a turn started")
	}
	next, _ := m.Update(launchCommand{})
	if got := shownHistory(next.(model)); !strings.Contains(got, "Did you mean /help?") {
		t.Fatal(got)
	}
	o.InitialPrompt = "hello"
	if m = newModel(o); !m.running {
		t.Fatal("an ordinary prompt no longer starts a turn")
	}
}

func TestAliasesActAsTheirCommand(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	if m = enterLine(t, m, "/cost now"); m.info == nil {
		t.Error("/cost did not open the usage sheet")
	}
	m = newModel(plainOpts())
	m.queued = []string{"/undo 1", "and then"}
	if posts := m.takeSteerable(); len(posts) != 1 || posts[0].text != "and then" {
		t.Errorf("sent into the turn: %+v", posts)
	}
	for _, c := range slashCommands {
		for _, a := range c.Aliases {
			if name, args, ok := m.slashLine(a + "\tx y"); !ok || name != c.Name || args != "x y" {
				t.Errorf("%s: %q %q %v", a, name, args, ok)
			}
			if got := filterSlash(a); !slices.ContainsFunc(got, func(g slashCommand) bool { return g.Name == c.Name }) {
				t.Errorf("the menu does not find %s for %s", c.Name, a)
			}
			if immediateCommand(a) != immediateCommand(c.Name) {
				t.Errorf("%s waits differently from %s", a, c.Name)
			}
		}
	}
}

// The list, the switch that runs commands and docs/reference.md name the
// same commands.
func TestCommandNamesAgree(t *testing.T) {
	t.Parallel()
	var names, all []string
	for _, c := range slashCommands {
		names = append(names, c.Name)
		all = append(append(all, c.Name), c.Aliases...)
	}

	file, err := parser.ParseFile(token.NewFileSet(), "commands.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var cases []string
	ast.Inspect(file, func(n ast.Node) bool {
		if fn, ok := n.(*ast.FuncDecl); ok && fn.Name.Name != "runCommand" {
			return false
		}
		if c, ok := n.(*ast.CaseClause); ok {
			for _, x := range c.List {
				if lit, ok := x.(*ast.BasicLit); ok && lit.Kind == token.STRING {
					s, _ := strconv.Unquote(lit.Value)
					cases = append(cases, s)
				}
			}
		}
		return true
	})
	compareNames(t, "slashCommands", names, "runCommand", cases)

	raw, err := os.ReadFile("../../docs/reference.md")
	if err != nil {
		t.Fatal(err)
	}
	var documented []string
	for _, line := range strings.Split(string(raw), "\n") {
		// Rows that lead to the page about skills are bundled skills.
		if !strings.HasPrefix(line, "| `/") || strings.Contains(line, "(skills-and-mcp.md") {
			continue
		}
		cell, _, _ := strings.Cut(line[1:], " | ")
		for _, m := range regexp.MustCompile("`(/[a-z-]+)").FindAllStringSubmatch(cell, -1) {
			documented = append(documented, m[1])
		}
	}
	compareNames(t, "slashCommands", all, "docs/reference.md", documented)
}

func compareNames(t *testing.T, aName string, a []string, bName string, b []string) {
	t.Helper()
	for _, n := range a {
		if !slices.Contains(b, n) {
			t.Errorf("%s is in %s, not in %s", n, aName, bName)
		}
	}
	for _, n := range b {
		if !slices.Contains(a, n) {
			t.Errorf("%s is in %s, not in %s", n, bName, aName)
		}
	}
}

// The commands of a --plugin-dir folder are asked for with the folder.
func TestPluginDirCommandIsKnown(t *testing.T) {
	var asked atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		list := []skills.Skill{}
		if dirs := r.URL.Query()["plugin_dir"]; r.URL.Path == "/v1/skills" && strings.Join(dirs, " ") == "/a/demo /b/two" {
			list = append(list, skills.Skill{Name: "demo:go", Description: "goes", Plugin: "demo", UserInvocable: true})
		} else if r.URL.Path == "/v1/agent-definitions" {
			asked.Store(strings.Join(dirs, " "))
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"skills": list})
	}))
	t.Cleanup(srv.Close)
	o := plainOpts()
	o.Client, o.PluginDirs = client.New(srv.URL), []string{"/a/demo", "/b/two"}
	m := newModel(o)
	m = runCmds(t, m, m.loadSkills(false))
	if _, _, ok := m.slashLine("/demo:go"); !ok || asked.Load() != "/a/demo /b/two" {
		t.Errorf("command known: %v; agents asked for with %q", ok, asked.Load())
	}
}
