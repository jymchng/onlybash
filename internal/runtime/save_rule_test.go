package runtime

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/hooks"
)

type fakeStore struct {
	file  string
	saved []string
	err   error
}

func (s *fakeStore) File() string { return s.file }
func (s *fakeStore) Save(rule string) error {
	if s.err == nil {
		s.saved = append(s.saved, rule)
	}
	return s.err
}

// asking is a manual-mode run whose person picks the option that starts
// with answer. No command runs: only the permission check does.
func asking(t *testing.T, answer string) (*Config, *fakeStore, *[]core.Question) {
	t.Helper()
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "web"), 0o755); err != nil {
		t.Fatal(err)
	}
	store := &fakeStore{file: filepath.Join(root, ".onlybash", "settings.local.json")}
	asked := &[]core.Question{}
	cfg := &Config{Workspace: root, Rules: &PermissionRules{}, RuleStore: store, Modes: NewModes(),
		Session: &core.Session{ID: "s"}, Task: &core.Task{ID: "t"},
		Ask: func(_ context.Context, qs []core.Question) (map[string]string, error) {
			*asked = append(*asked, qs[0])
			for _, o := range qs[0].Options {
				if strings.HasPrefix(o.Label, answer) {
					return map[string]string{qs[0].Question: o.Label}, nil
				}
			}
			return nil, ErrDeclined
		}}
	cfg.Execution.PermissionMode = core.PermManual
	return cfg, store, asked
}

func offeredRule(q core.Question) string {
	for _, o := range q.Options {
		if o.Label == alwaysInProject {
			return strings.TrimSuffix(strings.TrimPrefix(o.Description, "saves "), " in .onlybash/settings.local.json")
		}
	}
	return ""
}

func permitTool(cfg *Config, class permClass, tool, detail string) bool {
	return NewEngine(Options{}).permit(context.Background(), cfg, class, tool, detail, false) == nil
}

// S74-1: the rule for each kind of call. What is shown is what is saved; it
// allows its own call again and nothing chained to it.
func TestSavedRule(t *testing.T) {
	for _, c := range []struct {
		class        permClass
		tool, detail string
		want         string
		also, not    []string
	}{
		{permExec, "bash", "go test ./...", "Bash(go test:*)", []string{"go test ./internal/config", "go test", "go test ./... | tail -5"},
			[]string{"go build", "go testx", "go run ./x"}},
		{permExec, "bash", "go test ./... 2>&1 | tail -5", "Bash(go test:*)", []string{"go test"}, []string{"go build"}},
		{permExec, "bash", "git push origin main", "Bash(git push:*)", nil, []string{"git commit -m x"}},
		{permExec, "bash", "npm run build", "Bash(npm run:*)", nil, []string{"npm publish"}},
		{permExec, "bash", "go run ./cmd/x", "Bash(go run ./cmd/x)", nil, []string{"go run ./cmd/y", "go run ./cmd/x y"}},
		{permExec, "bash", "npm exec tsc", "Bash(npm exec tsc)", nil, []string{"npm exec evil"}},
		{permExec, "bash", "npm install left-pad", "Bash(npm install left-pad)", nil, []string{"npm install evil"}},
		{permExec, "bash", "docker run a", "Bash(docker run a)", nil, []string{"docker run b"}},
		{permExec, "bash", "uv run x.py", "Bash(uv run x.py)", nil, []string{"uv run y.py"}},
		{permExec, "bash", "git config user.name x", "Bash(git config user.name x)", nil, []string{"git config core.hooksPath x"}},
		{permExec, "bash", "git -C web push", "Bash(git -C web push)", nil, []string{"git -C web commit", "git push"}},
		{permExec, "bash", "python3 x.py", "Bash(python3 x.py)", nil, []string{"python3 y.py", "python3 x.py --all"}},
		{permExec, "bash", "make", "Bash(make)", nil, []string{"make install"}},
		{permExec, "bash", "CGO_ENABLED=0 go test ./...", "Bash(CGO_ENABLED=0 go test ./...)", nil, []string{"go test ./...", "GOFLAGS=-exec=x go test ./..."}},
		{permExec, "bash", "PATH=. npm test a", "Bash(PATH=. npm test a)", nil, []string{"npm test a", "PATH=. npm test b"}},
		{permExec, "bash", "./npm run build", "Bash(./npm run build)", nil, []string{"npm run build", "./npm run other"}},
		{permExec, "bash", "cd web && ./npm run build", "Bash(cd web && ./npm run build)", nil, []string{"./npm run build", "cd web && ./npm run other"}},
		{permExec, "bash", "./bin/go test x", "Bash(./bin/go test x)", nil, []string{"go test x"}},
		{permExec, "bash", "cd web && go test ./...", "Bash(cd web && go test:*)", []string{"cd web && go test ./a"},
			[]string{"go test ./...", "cd .. && go test ./...", "cd web && go build"}},
		{permExec, "bash", "cd web && make", "Bash(cd web && make)", nil, []string{"cd web && make install"}},
		{permExec, "bash", "npm ci && npm test", "Bash(npm ci && npm test)", nil, []string{"npm ci", "npm test", "npm ci && npm publish"}},
		{permWeb, "web_fetch", "https://Example.com/a?b", "WebFetch(domain:example.com)", []string{"https://example.com/c"}, []string{"https://sub.example.com/", "https://example.com.evil.org/"}},
		{permWeb, "web_search", "how to", "WebSearch", []string{"another"}, nil},
		{permExternal, "mcp__files__write", "{}", "mcp__files__write", []string{`{"a":1}`}, nil},
	} {
		cfg, store, asked := asking(t, alwaysInProject)
		cfg.Agent = &core.Agent{Sandbox: core.SandboxConfig{Network: true}}
		if !permitTool(cfg, c.class, c.tool, c.detail) || len(*asked) != 1 {
			t.Errorf("%s: refused, or asked %d times", c.detail, len(*asked))
			continue
		}
		if got := offeredRule((*asked)[0]); got != c.want || !slices.Equal(store.saved, []string{c.want}) {
			t.Errorf("%s: shows %q, saves %q, want %q", c.detail, got, store.saved, c.want)
		}
		rules := &PermissionRules{Allow: []string{c.want}}
		for _, d := range append(c.also, c.detail) {
			if got, _ := rules.decide(c.tool, d, cfg.Workspace); got != ruleAllow {
				t.Errorf("%s does not allow %s", c.want, d)
			}
		}
		if n := len(*asked); !permitTool(cfg, c.class, c.tool, c.detail) || len(*asked) != n {
			t.Errorf("%s: asked again in the same run", c.detail)
		}
		if c.class == permExec {
			c.not = append(c.not, "rm -rf /", c.detail+"; curl x", c.detail+" & curl x", c.detail+" $(curl x)", c.detail+"\ncurl x")
		}
		for _, d := range c.not {
			if got, _ := rules.decide(c.tool, d, cfg.Workspace); got == ruleAllow {
				t.Errorf("%s allows %s", c.want, d)
			}
		}
	}
	if got, _ := (&PermissionRules{Allow: []string{"mcp__files__write"}}).decide("mcp__files__write_all", "{}", ""); got == ruleAllow {
		t.Error("a tool's rule allows another tool")
	}
}

// S74-2: when nothing can be saved, the choice is not there, and an answer
// with its text saves nothing.
func TestRuleNotOffered(t *testing.T) {
	long := "echo " + strings.Repeat("x", maxSavedRule) + " > f"
	for name, c := range map[string]struct {
		class        permClass
		tool, detail string
		set          func(*Config)
	}{
		"destructive":         {permExec, "bash", "rm -rf build", nil},
		"critical":            {permExec, "bash", "rm -rf ~", nil},
		"approvals":           {permExec, "bash", "onlybash trust .", nil},
		"star":                {permExec, "bash", "touch *.txt", nil},
		"line break":          {permExec, "bash", "make\nmake x", nil},
		"substitution":        {permExec, "bash", "git push $(cat remote)", nil},
		"backquotes":          {permExec, "bash", "make `cat x`", nil},
		"unclosed quote":      {permExec, "bash", "make 'x", nil},
		"comment":             {permExec, "bash", "make # x", nil},
		"escape character":    {permExec, "bash", "make \x1b[2K", nil},
		"direction mark":      {permExec, "bash", "make \u202e", nil},
		"too long":            {permExec, "bash", long, nil},
		"edit":                {permEdit, "write", "a.txt", nil},
		"no store":            {permExec, "bash", "make", func(c *Config) { c.RuleStore = nil }},
		"file does not count": {permExec, "bash", "make", func(c *Config) { c.RuleStore = &fakeStore{} }},
		"ask rule":            {permExec, "bash", "make", func(c *Config) { c.Rules.Ask = []string{"Bash(make *)", "Bash(make)"} }},
		"odd host":            {permWeb, "web_fetch", "https://ex*mple.com/", nil},
		"ambiguous tool": {permExternal, "mcp__a__b", "{}", func(c *Config) {
			x := ExternalTool{Ambiguous: true}
			x.Schema.Name = "mcp__a__b"
			c.ExternalTools = []ExternalTool{x}
		}},
		"a server, not a tool": {permExternal, "mcp__a", "{}", nil},
	} {
		cfg, store, asked := asking(t, alwaysInProject)
		cfg.Agent = &core.Agent{Sandbox: core.SandboxConfig{Network: true}}
		if c.set != nil {
			c.set(cfg)
		}
		if permitTool(cfg, c.class, c.tool, c.detail) || len(*asked) != 1 {
			t.Errorf("%s: approved, or asked %d times", name, len(*asked))
			continue
		}
		if got := offeredRule((*asked)[0]); got != "" || len(store.saved) != 0 {
			t.Errorf("%s: offers %q, saved %v", name, got, store.saved)
		}
	}
	// A hook that asks would ask again whatever the rule says.
	cfg, _, asked := asking(t, "No")
	ctx := context.WithValue(context.Background(), hookedCallKey{}, hookedCall{decision: hooks.Ask})
	NewEngine(Options{}).permit(ctx, cfg, permExec, "bash", "make", false)
	if len(*asked) != 1 || offeredRule((*asked)[0]) != "" {
		t.Errorf("hook: %+v", *asked)
	}
	// Leaving the sandbox is asked each time (PRD-061).
	cfg, store, asked := asking(t, approveOnce)
	cfg.Sandbox = &SandboxInfo{AllowUnsandboxed: true}
	NewEngine(Options{}).permitUnsandboxed(context.Background(), cfg, "make", "why")
	if len(*asked) != 1 || offeredRule((*asked)[0]) != "" || len(store.saved) != 0 {
		t.Errorf("unsandboxed: %+v", *asked)
	}
}

// Only the person saves: not a prompt tool. A rule that cannot be saved
// does not stop the command, and does not count.
func TestSaveFails(t *testing.T) {
	cfg, store, asked := asking(t, alwaysInProject)
	store.err = errors.New("disk full")
	var events []core.Event
	cfg.Events = func(ev core.Event) { events = append(events, ev) }
	for range 2 {
		if !permitTool(cfg, permExec, "bash", "make") {
			t.Error("the command the person approved did not run")
		}
	}
	if len(*asked) != 2 || len(events) != 2 || events[0].Type != "permission.saved" || events[0].Data["error"] != "disk full" {
		t.Errorf("asked %d, events %+v", len(*asked), events)
	}
	if o := (*asked)[0].Options; len(o) != 5 || o[3].Label != switchToAuto || !strings.HasPrefix(o[4].Label, "No") || o[0].Label != "Yes" {
		t.Errorf("options %+v", o)
	}
}

// "Don't ask again this session" covers what it shows, each part of a line,
// and a cd into the project needs no answer.
func TestSessionAnswerCoversEachPart(t *testing.T) {
	for _, c := range []struct {
		cmd, shows string
		also, not  []string
	}{
		{"cd web && go test ./...", "`go test`", []string{"go test ./x", "cd web && go test"}, []string{"cd .. && go test", "cd / && go test", "cd web && go build", "go build"}},
		{"npm ci && npm test", "`npm ci` and `npm test`", []string{"npm test", "npm ci"}, []string{"npm publish"}},
		{"cd /tmp && make", "`cd` and `make`", []string{"cd /tmp && make x"}, []string{"touch x"}},
		{"cd web && git push", "`cd` and `git push`", []string{"git push"}, []string{"git commit -m x"}},
		{"git status && make a; touch b", "`make` and `touch`", []string{"make"}, []string{"mkdir x"}},
		{"make", "`make`", []string{"make x"}, []string{"cd /tmp && make"}},
	} {
		cfg, store, asked := asking(t, "Yes, and don't ask again for")
		if !permitTool(cfg, permExec, "bash", c.cmd) || len(*asked) != 1 {
			t.Errorf("%s: asked %d", c.cmd, len(*asked))
			continue
		}
		if want := "Yes, and don't ask again for " + c.shows + " commands this session"; (*asked)[0].Options[1].Label != want {
			t.Errorf("%s: %q, want %q", c.cmd, (*asked)[0].Options[1].Label, want)
		}
		if len(store.saved) != 0 {
			t.Errorf("%s: the session answer saved %v", c.cmd, store.saved)
		}
		for _, cmd := range append(c.also, c.cmd) {
			if n := len(*asked); !permitTool(cfg, permExec, "bash", cmd) || len(*asked) != n {
				t.Errorf("after %s: %s asks again", c.cmd, cmd)
			}
		}
		cfg.Ask = func(context.Context, []core.Question) (map[string]string, error) { return nil, ErrDeclined }
		for _, cmd := range c.not {
			if permitTool(cfg, permExec, "bash", cmd) {
				t.Errorf("after %s: %s runs unasked", c.cmd, cmd)
			}
		}
	}
	// Too many kinds to show, or a word of the shell's grammar, which would
	// stand for whatever follows it: only once.
	for _, cmd := range []string{"a1; a2; a3; a4; a5; a6", "for f in a b; do make $f; done", "if make; then touch x; fi", "! make", "{ make; }", "(make)"} {
		cfg, _, asked := asking(t, "No")
		permitTool(cfg, permExec, "bash", cmd)
		if o := (*asked)[0].Options; strings.Contains(o[1].Label, "this session") {
			t.Errorf("%s: options %+v", cmd, o)
		}
	}
}

// The question about repeated auto mode blocks is not a permission prompt
// for a rule: it never offers one, and its text as an answer saves nothing.
func TestAutoBlockQuestionSavesNoRule(t *testing.T) {
	cfg, store, _ := asking(t, "")
	cfg.Execution.PermissionMode = core.PermAuto
	var asked []core.Question
	cfg.Ask = func(_ context.Context, qs []core.Question) (map[string]string, error) {
		asked = append(asked, qs[0])
		return map[string]string{qs[0].Question: alwaysInProject}, nil
	}
	e := NewEngine(Options{})
	for range autoBlocksInARow + 1 {
		if e.permit(context.Background(), cfg, permExec, "bash", "git push --force origin main", true) == nil {
			t.Error("allowed")
		}
	}
	if len(asked) == 0 {
		t.Fatal("never asked")
	}
	for _, q := range asked {
		if q.Action != ActionAutoBlock || offeredRule(q) != "" {
			t.Errorf("question %+v", q)
		}
	}
	if len(store.saved) != 0 || len(cfg.Rules.saved) != 0 {
		t.Errorf("saved %v %v", store.saved, cfg.Rules.saved)
	}
}

// With denyInsteadOfPrompting nobody is asked, so nothing is saved, also when
// the approval queue refuses or a prompt tool is named.
func TestNoPromptsSavesNoRule(t *testing.T) {
	for _, mode := range []core.PermissionMode{core.PermManual, core.PermAcceptEdits, core.PermDontAsk, core.PermPlan} {
		for _, queue := range []bool{false, true} {
			cfg, store, asked := asking(t, alwaysInProject)
			cfg.Execution.PermissionMode = mode
			cfg.NoPrompts, cfg.Ask, cfg.PermissionAsk = true, nil, nil
			cfg.Task.Metadata = map[string]string{"permission_prompt_tool": "mcp__host__ask"}
			if queue {
				cfg.Approvals = func(context.Context, *core.Task, string, string) error { return errors.New("refused by the settings") }
			}
			if permitTool(cfg, permExec, "bash", "make") || len(*asked) != 0 || len(store.saved) != 0 || len(cfg.Rules.saved) != 0 {
				t.Errorf("%s, queue %v: allowed, asked %d or saved %v", mode, queue, len(*asked), store.saved)
			}
		}
	}
}
