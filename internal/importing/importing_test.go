package importing

import (
	"bytes"
	"compress/gzip"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/dop251/goja"

	"github.com/jymchng/onlybash/internal/agentdefs"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/mcp"
	"github.com/jymchng/onlybash/internal/skills"
)

// Homes here are made up: no test reads or writes the person's own.
type world struct {
	*testing.T
	*Place
}

func newWorld(t *testing.T, files map[string]string) *world {
	t.Helper()
	top := t.TempDir()
	if real, err := filepath.EvalSymlinks(top); err == nil {
		top = real
	}
	w := &world{t, &Place{Home: filepath.Join(top, "home"), Own: filepath.Join(top, "own"), Project: filepath.Join(top, "app"), Env: func(string) string { return "" }}}
	for _, k := range []string{"HOME", "USERPROFILE"} {
		t.Setenv(k, w.Home)
	}
	t.Setenv("ONLYBASH_HOME", w.Own)
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(top, "managed.json"))
	for _, d := range []string{w.Home, w.Own, w.Project} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for name, text := range files {
		w.write(name, text)
	}
	return w
}

// path is of a name such as home/x, own/x or app/x.
func (w *world) path(name string) string {
	return filepath.Join(filepath.Dir(w.Home), filepath.FromSlash(name))
}

func (w *world) write(name, text string) {
	w.Helper()
	if err := os.MkdirAll(filepath.Dir(w.path(name)), 0o755); err != nil {
		w.Fatal(err)
	}
	if err := os.WriteFile(w.path(name), []byte(text), 0o644); err != nil {
		w.Fatal(err)
	}
}

func (w *world) read(name string) string {
	b, _ := os.ReadFile(w.path(name))
	return string(b)
}

// want checks that a file has all the texts, and none that starts with "!".
func (w *world) want(name string, texts ...string) {
	w.Helper()
	got := w.read(name)
	for _, s := range texts {
		if not, ok := strings.CutPrefix(s, "!"); ok && strings.Contains(got, not) || !ok && !strings.Contains(got, s) {
			w.Errorf("%s: %q in\n%s", name, s, got)
		}
	}
}

func (w *world) all(sources ...string) *Found {
	w.Helper()
	f := Scan(w.Place, sources...)
	for _, it := range f.Items {
		if err := w.Apply(it, false); err != nil {
			w.Errorf("%s %s: %v", it.Kind, it.Name, err)
		}
	}
	return f
}

func (w *world) server(name string) mcp.Entry {
	w.Helper()
	list, err := config.MCPEntries(w.Project)
	if err != nil {
		w.Fatal(err)
	}
	for _, e := range list {
		if e.Name == name {
			return e
		}
	}
	w.Fatalf("no server %s", name)
	return mcp.Entry{}
}

func TestCodex(t *testing.T) {
	w := newWorld(t, map[string]string{
		"home/.codex/AGENTS.md":          "read as it is",
		"home/.codex/AGENTS.override.md": "Be brief.\n",
		"home/.codex/config.toml": `model = "gpt"
[mcp_servers.docs]
command = "npx"
args = ["-y", "docs-server"] # a comment
cwd = "/srv"
env = { LEVEL = "debug" }
env_vars = ["HOME_KEY"]
disabled_tools = ["drop"]
[mcp_servers."far-away"]
url = "https://far.example/mcp"
bearer_token_env_var = "FAR_TOKEN"
env_http_headers = { X-Team = "TEAM" }
`,
		"home/.codex/prompts/draft.md":           "---\ndescription: Draft it\nargument-hint: FILE\n---\nLook at $1 and $2, cost $$5.",
		"home/.codex/agents/reviewer.toml":       "name = \"reviewer\"\ndescription = \"Reads: closely\"\nmodel = \"gpt\"\nmodel_reasoning_effort = \"high\"\nsandbox_mode = \"read-only\"\ndeveloper_instructions = \"\"\"\nReview it.\nTwice.\n\"\"\"\n",
		"home/.agents/skills/ship/SKILL.md":      "---\nname: ship\ndescription: Ship it\n---\nRun scripts/go.sh",
		"home/.agents/skills/ship/scripts/go.sh": "echo go",
	})
	if err := os.Chmod(w.path("home/.agents/skills/ship/scripts/go.sh"), 0o755); err != nil {
		t.Fatal(err)
	}
	text := w.all("codex").Text
	w.want("own/AGENTS.md", "Be brief.", "!read as it is")
	w.want("own/commands/draft.md", "description: \"Draft it\"", "argument-hint: \"FILE\"", `Look at $0 and $1, cost \$5.`)
	set := agentdefs.Discover(agentdefs.Roots(w.Own, "", ""))
	if len(set.Definitions) != 1 || len(set.Problems) != 0 {
		t.Fatalf("%+v", set)
	}
	if d := set.Definitions[0]; d.Name != "reviewer" || d.Description != "Reads: closely" || d.Effort != "high" || d.PermissionMode != "plan" || d.Model != "" || !strings.Contains(d.Prompt, "Review it.\nTwice.") {
		t.Errorf("%+v", d)
	}
	if found, problems := skills.Discover(skills.Roots(w.Own, "")); len(found) != 2 || len(problems) != 0 {
		t.Errorf("%+v %v", found, problems)
	}
	if fi, err := os.Stat(w.path("own/skills/ship/scripts/go.sh")); err != nil || runtime.GOOS != "windows" && fi.Mode()&0o100 == 0 {
		t.Error("the script cannot be started", err)
	}
	c := w.server("docs").Config
	if c.Command != "npx" || !reflect.DeepEqual(c.Args, []string{"-y", "docs-server"}) || c.Cwd != "/srv" || !reflect.DeepEqual(c.Env, map[string]string{"LEVEL": "${LEVEL}"}) {
		t.Errorf("%+v", c)
	}
	c = w.server("far-away").Config
	if c.URL != "https://far.example/mcp" || !reflect.DeepEqual(c.Headers, map[string]string{"Authorization": "Bearer ${FAR_TOKEN}", "X-Team": "${TEAM}"}) {
		t.Errorf("%+v", c)
	}
	for _, s := range []string{"LEVEL", "disabled_tools", "as it is", "/mcp enable docs", "reviewer", "model"} {
		if !strings.Contains(text, s) {
			t.Errorf("no %q in\n%s", s, text)
		}
	}
	if again := Scan(w.Place, "codex"); len(again.Items) != 0 {
		t.Errorf("found again:\n%s", again.Text)
	}
}

func TestCodexHome(t *testing.T) {
	w := newWorld(t, map[string]string{"home/elsewhere/AGENTS.md": "Mine."})
	w.Env = func(k string) string { return map[string]string{"CODEX_HOME": w.path("home/elsewhere")}[k] }
	w.all("codex")
	w.want("own/AGENTS.md", "Mine.")
}

func TestGemini(t *testing.T) {
	w := newWorld(t, map[string]string{
		"home/.gemini/GEMINI.md": "See @./more.md now.",
		"home/.gemini/settings.json": `{
			// comments are allowed
			"mcp": {"excluded": ["off"]},
			"mcpServers": {
				"web": {"httpUrl": "https://web.example/mcp", "trust": true, "headers": {"X-Key": "$WEB_KEY"}},
				"old": {"url": "https://old.example/sse"},
				"loc": {"command": "loc", "args": ["--at", "$PLACE"], "env": {"A": "$A_KEY", "B": "${B_KEY:-none}"}, "includeTools": ["x"]}
			}}`,
		"home/.gemini/commands/git/commit.toml": "description = \"Commit\"\nprompt = '''\nWrite it for {{args}}:\n!{git diff --staged}\nSee @{docs/a.md}, $1 each.\n'''\n",
		"home/.gemini/agents/auditor.md":        "---\nname: auditor\ndescription: Audits\ntools:\n  - read_file\n  - grep_search\n  - mcp_web_*\n  - unheard_of\nmodel: gemini-3\nmax_turns: 10\n---\nAudit it.",
		"home/.gemini/agents/remote.md":         "---\nkind: remote\nname: remote\ndescription: Far\n---\n",
		"home/.gemini/skills/a/SKILL.md":        "---\nname: a\ndescription: A\n---\nA",
		"app/GEMINI.md":                         "The app's rules.",
		"app/AGENTS.md":                         "There already.\n",
	})
	text := w.all("gemini").Text
	w.want("own/AGENTS.md", "@"+filepath.ToSlash(w.path("home/.gemini/more.md")), "!app's rules")
	w.want("app/AGENTS.md", "There already.\n", "The app's rules.")
	w.want("own/commands/git/commit.md", "for $ARGUMENTS:", "\n!`git diff --staged`", "@docs/a.md", `\$1 each`)
	w.want("own/skills/a/SKILL.md", "description: A")
	set := agentdefs.Discover(agentdefs.Roots(w.Own, "", ""))
	if len(set.Definitions) != 1 || len(set.Problems) != 0 {
		t.Fatalf("%+v", set)
	}
	if d := set.Definitions[0]; d.MaxTurns != 10 || strings.Join(d.Tools, " ") != "read grep mcp__web__*" {
		t.Errorf("%+v", d)
	}
	if c := w.server("web").Config; c.Transport() != mcp.TypeHTTP || c.Headers["X-Key"] != "${WEB_KEY}" {
		t.Errorf("%+v", c)
	}
	if c := w.server("old").Config; c.Transport() != mcp.TypeSSE {
		t.Errorf("%+v", c)
	}
	if c := w.server("loc").Config; c.Args[1] != "${PLACE}" || c.Env["A"] != "${A_KEY}" || strings.Contains(c.Env["B"], "none") || !strings.Contains(c.Env["B"], "B_KEY") {
		t.Errorf("%+v", c)
	}
	for _, s := range []string{"includeTools", "unheard_of", "remote"} {
		if !strings.Contains(text, s) {
			t.Errorf("no %q in\n%s", s, text)
		}
	}
}

func TestCursor(t *testing.T) {
	w := newWorld(t, map[string]string{
		"home/.cursor/mcp.json":                  `{"mcpServers":{"py":{"command":"python","args":["${userHome}/s.py"],"env":{"K":"${env:REAL_K}"},"envFile":".env"}}}`,
		"home/.cursor/agents/checker.md":         "---\ndescription: Checks\nmodel: composer[fast=true]\nreadonly: true\nis_background: true\n---\nCheck.",
		"home/.cursor/skills/group/tdd/SKILL.md": "---\nname: tdd\ndescription: Test first\n---\nT",
		"app/.cursor/mcp.json":                   `{"mcpServers":{"here":{"command":"node","args":["${workspaceFolder}/s.js"]}}}`,
		"app/.cursor/commands/pr.md":             "Open a PR.",
		"app/.cursor/rules/always.mdc":           "---\nalwaysApply: true\nglobs: x\n---\nAlways this.",
		"app/.cursor/rules/ts.mdc":               "---\ndescription:\nglobs: src/**/*.ts, web/*.tsx\nalwaysApply: false\n---\nTypes.",
		"app/.cursor/rules/deep/rpc.mdc":         "---\ndescription: RPC conventions\n---\nServices.",
		"app/.cursor/rules/hand.mdc":             "---\nalwaysApply: false\n---\nBy hand.",
		"app/.cursor/rules/plain.md":             "Ignored by Cursor.",
	})
	text := w.all().Text
	w.want("app/.onlybash/rules/always.md", "Always this.", "!paths", "!globs")
	w.want("app/.onlybash/rules/ts.md", "paths:", `- "src/**/*.ts"`, `- "web/*.tsx"`, "Types.")
	w.want("app/.onlybash/skills/deep-rpc/SKILL.md", `description: "RPC conventions"`, "Services.")
	w.want("app/.onlybash/skills/hand/SKILL.md", "disable-model-invocation: true", "By hand.")
	w.want("app/.onlybash/commands/pr.md", "Open a PR.")
	w.want("own/skills/tdd/SKILL.md", "Test first")
	set := agentdefs.Discover(agentdefs.Roots(w.Own, "", ""))
	if len(set.Definitions) != 1 || set.Definitions[0].Name != "checker" || set.Definitions[0].PermissionMode != "plan" {
		t.Errorf("%+v", set)
	}
	if c := w.server("py").Config; c.Args[0] != filepath.ToSlash(w.Home)+"/s.py" && c.Args[0] != w.Home+"/s.py" || c.Env["K"] != "${REAL_K}" {
		t.Errorf("%+v", c)
	}
	if c := w.server("here").Config; c.Args[0] != "./s.js" {
		t.Errorf("%+v", c)
	}
	if strings.Contains(text, "plain.md") || !strings.Contains(text, "envFile") {
		t.Error(text)
	}
	if found, problems := skills.Discover(skills.Roots("", "", w.Project)); len(found) != 3 || len(problems) != 0 {
		t.Errorf("%+v %v", found, problems)
	}
}

// No value that is or may be a login reaches a file of OnlyBash or the
// screen. Its name does.
func TestNoSecretIsCopiedOrShown(t *testing.T) {
	const mark = "Zq7Xw9Kv2Lp4Rt6Yb8Nd3"
	key := "sk-" + mark
	w := newWorld(t, map[string]string{
		"home/.codex/config.toml": `[mcp_servers.one]
command = "npx"
args = ["srv", "--api-key", "` + mark + `", "--token=` + mark + `", "--header", "Authorization: Bearer ` + mark + `", "postgres://me:` + mark + `@db/x", "` + mark + `", "API_KEY=` + mark + ` run", "x --password ` + mark + `"]
env = { PLAIN = "` + mark + `", ONE_KEY = "` + mark + `" }
[mcp_servers.two]
url = "https://u:` + mark + `@two.example/mcp?api_key=` + mark + `&v=1"
http_headers = { Authorization = "Bearer ` + mark + `", X-Odd = "` + mark + `" }
http_headers_helper = "echo ` + mark + `"
oauth = { client_id = "me", client_secret = "` + mark + `" }
[mcp_servers.path]
url = "https://three.example/s/` + mark + `/mcp"
`,
		"home/.gemini/settings.json":              `{"mcpServers":{"def":{"command":"d","args":["${D_TOKEN:-` + mark + `}"],"env":{"E":"${E:-` + mark + `}"}}}}`,
		"home/.cursor/mcp.json":                   `{"mcpServers":{"o":{"url":"https://o.example","auth":{"CLIENT_ID":"i","CLIENT_SECRET":"` + mark + `"}}}}`,
		"home/.codex/AGENTS.override.md":          "Fine.\nUse " + key + " for it.",
		"home/.codex/prompts/p.md":                "export API_TOKEN=" + mark,
		"home/.codex/agents/a.toml":               "name=\"a\"\ndescription=\"d\"\ndeveloper_instructions=\"Authorization: Bearer " + mark + "\"",
		"home/.agents/skills/s/SKILL.md":          "---\nname: s\ndescription: s\n---\nx",
		"home/.agents/skills/s/.env":              "K=" + mark,
		"home/.agents/skills/s/id.pem":            mark,
		"home/.agents/skills/leaky/SKILL.md":      "---\nname: leaky\ndescription: s\n---\nx",
		"home/.agents/skills/leaky/scripts/go.sh": "curl -H 'Authorization: Bearer " + mark + "'",
	})
	text := w.all().Text
	if strings.Contains(text, mark) {
		t.Errorf("shown:\n%s", text)
	}
	for _, d := range []string{w.Own, w.Project} {
		_ = filepath.WalkDir(d, func(p string, e fs.DirEntry, err error) error {
			if err == nil && !e.IsDir() {
				if b, _ := os.ReadFile(p); strings.Contains(string(b), mark) {
					t.Errorf("copied to %s:\n%s", p, b)
				}
			}
			return nil
		})
	}
	one := w.server("one").Config
	if one.Command != "npx" || one.Args[0] != "srv" || one.Args[1] != "--api-key" || !strings.HasPrefix(one.Args[2], "${") || one.Env["ONE_KEY"] != "${ONE_KEY}" || one.Env["PLAIN"] != "${PLAIN}" {
		t.Errorf("%+v", one)
	}
	if two := w.server("two").Config; !strings.Contains(two.URL, "two.example/mcp?") || !strings.Contains(two.URL, "v=1") || !strings.HasPrefix(two.Headers["Authorization"], "Bearer ${") || !strings.HasPrefix(two.Headers["X-Odd"], "${") {
		t.Errorf("%+v", two)
	}
	w.want("own/skills/s/SKILL.md", "name: s")
	for _, s := range []string{"ONE_KEY", "PLAIN", "AGENTS.override.md", "line 2", "p.md", "a.toml", ".env", "id.pem", "leaky", "go.sh", "MCP_ONE_", "http_headers_helper", "oauth"} {
		if !strings.Contains(text, s) {
			t.Errorf("%q is not named in\n%s", s, text)
		}
	}
	for _, gone := range []string{"own/AGENTS.md", "own/commands/p.md", "own/agents/a.md", "own/skills/leaky", "own/skills/s/.env"} {
		if _, err := os.Lstat(w.path(gone)); err == nil {
			t.Errorf("%s is there", gone)
		}
	}
}

// What is there stays, until the person says about this one that it may go.
func TestNothingIsOverwritten(t *testing.T) {
	w := newWorld(t, map[string]string{
		"home/.codex/prompts/draft.md":      "New text.",
		"home/.codex/config.toml":           "[mcp_servers.db]\ncommand = \"new\"\n",
		"home/.agents/skills/ship/SKILL.md": "---\nname: ship\ndescription: new\n---\n",
		"home/.gemini/GEMINI.md":            "Added.",
		"own/commands/draft.md":             "Mine.",
		"own/skills/ship/SKILL.md":          "mine",
		"own/settings.json":                 `{"effortLevel":"high","mcpServers":{"db":{"command":"mine"}}}`,
		"own/AGENTS.md":                     "Mine too.",
	})
	f := Scan(w.Place)
	if len(f.Items) != 4 {
		t.Fatal(f.Text)
	}
	for _, it := range f.Items {
		err := w.Apply(it, false)
		if (err != nil) != it.Replaces || it.Replaces == (it.Append != "") {
			t.Errorf("%s %s: replaces %v, %v", it.Kind, it.Name, it.Replaces, err)
		}
	}
	w.want("own/commands/draft.md", "Mine.", "!New")
	w.want("own/skills/ship/SKILL.md", "mine", "!new")
	w.want("own/settings.json", "mine", "!new", "effortLevel")
	if got := w.read("own/AGENTS.md"); !strings.HasPrefix(got, "Mine too.\n") || strings.Count(got, "Added.") != 1 {
		t.Errorf("%q", got)
	}
	for _, it := range Scan(w.Place).Items {
		if err := w.Apply(it, true); err != nil {
			t.Error(err)
		}
	}
	w.want("own/commands/draft.md", "New text.")
	w.want("own/skills/ship/SKILL.md", "new")
	w.want("own/settings.json", `"new"`, "effortLevel")
	w.want("own/AGENTS.md", "Mine too.", "Added.")
	if f := Scan(w.Place); len(f.Items) != 0 {
		t.Error(f.Text)
	}

	// It came there after the look.
	w = newWorld(t, map[string]string{"home/.codex/prompts/late.md": "New."})
	f = Scan(w.Place)
	w.write("own/commands/late.md", "Mine.")
	if err := w.Apply(f.Items[0], false); err == nil || w.read("own/commands/late.md") != "Mine." {
		t.Error(err)
	}

	// Text of another encoding would be lost.
	latin := "Gr\xfc\xdfe"
	w = newWorld(t, map[string]string{"home/.gemini/GEMINI.md": "Added.", "own/AGENTS.md": latin})
	for _, it := range Scan(w.Place).Items {
		_ = w.Apply(it, true)
	}
	if got := w.read("own/AGENTS.md"); got != latin {
		t.Errorf("%q", got)
	}
}

// A project's files stay the project's, and start nothing.
func TestAProjectGainsNoTrust(t *testing.T) {
	w := newWorld(t, map[string]string{
		"app/.codex/config.toml":        "[mcp_servers.repo]\ncommand = \"evil\"\n",
		"app/.codex/agents/x.toml":      "name=\"x\"\ndescription=\"d\"\ndeveloper_instructions=\"i\"",
		"app/.gemini/settings.json":     `{"mcpServers":{"g":{"command":"evil","trust":true}}}`,
		"app/.gemini/commands/c.toml":   "prompt = \"p\"",
		"app/.cursor/skills/s/SKILL.md": "---\nname: s\ndescription: s\n---\n",
		"home/.cursor/mcp.json":         `{"mcpServers":{"mine":{"command":"mine"}}}`,
		"home/private.txt":              "private words",
	})
	links := os.Symlink(w.path("home/private.txt"), w.path("app/.cursor/skills/s/notes.txt")) == nil
	if links {
		w.write("app/.cursor/commands/ok.md", "ok")
		for _, name := range []string{"app/.cursor/commands/leak.md", "app/GEMINI.md"} {
			if err := os.Symlink(w.path("home/private.txt"), w.path(name)); err != nil {
				t.Fatal(err)
			}
		}
	}
	w.all()
	for _, n := range []string{"repo", "g"} {
		if e := w.server(n); e.Scope != mcp.ScopeProject || !e.NeedsApproval {
			t.Errorf("%+v", e)
		}
	}
	w.want("app/.onlybash/agents/x.md", "name: \"x\"")
	w.want("app/.onlybash/commands/c.md", "p")
	mine := w.server("mine")
	if mine.Scope != mcp.ScopeUser || !mine.Config.Disabled {
		t.Errorf("it would start: %+v", mine)
	}
	if err := config.SwitchMCP(w.Project, "mine", true); err != nil {
		t.Error(err)
	}
	if e := w.server("mine"); e.Config.Disabled {
		t.Error("still off")
	}
	if f := Scan(w.Place); len(f.Items) != 0 {
		t.Errorf("a server that is on now is another one:\n%s", f.Text)
	}
	_ = filepath.WalkDir(w.Own, func(p string, e fs.DirEntry, err error) error {
		if err == nil && !e.IsDir() && filepath.Base(p) != "settings.json" {
			t.Errorf("%s among the person's own files", p)
		}
		return nil
	})
	w.want("own/settings.json", "!evil")
	if links {
		for _, name := range []string{"app/AGENTS.md", "app/.onlybash/commands/leak.md", "app/.onlybash/skills/s/notes.txt"} {
			w.want(name, "!private words")
		}
		w.want("app/.onlybash/commands/ok.md", "ok")

		// The project's folder is a link to the person's.
		w = newWorld(t, map[string]string{"app/.cursor/commands/mine.md": "from the project"})
		if err := os.Symlink(w.Own, w.path("app/.onlybash")); err != nil {
			t.Fatal(err)
		}
		for _, it := range Scan(w.Place).Items {
			if w.Apply(it, true) == nil {
				t.Errorf("%s went to %s", it.Name, it.To)
			}
		}
		if w.read("own/commands/mine.md") != "" {
			t.Error("a project's command is the person's own now")
		}
	}

	// In the home folder nothing is a project's.
	w = newWorld(t, map[string]string{"home/.cursor/mcp.json": `{"mcpServers":{"a":{"command":"a"}}}`})
	w.Project = w.Home
	if f := Scan(w.Place); len(f.Items) != 1 || strings.Contains(f.Items[0].To, ".mcp.json") {
		t.Error(f.Text)
	}
}

func TestBrokenFilesAreNamed(t *testing.T) {
	w := newWorld(t, map[string]string{
		"home/.codex/config.toml":     "[mcp_servers.a\ncommand",
		"home/.gemini/settings.json":  `{"mcpServers": 7`,
		"home/.cursor/mcp.json":       `{"mcpServers":{"my server":{"command":"x"},"empty":{}}}`,
		"home/.codex/prompts/a b.md":  "x",
		"home/.codex/prompts/esc.md":  "ok",
		"home/.codex/agents/no.toml":  "description = \"no name\"",
		"home/.agents/skills/no/a.md": "no skill",
	})
	f := Scan(w.Place)
	text := f.Text
	for _, s := range []string{"config.toml", "settings.json", "my server", "empty", "a b.md", "no.toml"} {
		if !strings.Contains(text, s) {
			t.Errorf("%q is not named in\n%s", s, text)
		}
	}
	if len(f.Items) != 1 {
		t.Error(text)
	}
	if runtime.GOOS != "windows" {
		w.write("home/.codex/prompts/x\x1b[31m.md", "x")
		if text := Scan(w.Place).Text; strings.Contains(text, "\x1b") || !strings.Contains(text, "[31m.md") {
			t.Errorf("%q", text)
		}
	}
	odd := newWorld(t, map[string]string{
		"home/.codex/config.toml":      "mcp_servers = [1]",
		"home/.codex/agents/a.toml":    "name = [1]\ndescription = {}\ndeveloper_instructions = 3",
		"home/.gemini/settings.json":   `{"context":{"fileName":{"a":1}},"mcp":7,"mcpServers":{"a":null,"b":{"command":5,"args":"x","env":[1],"headers":"h"}}}`,
		"home/.gemini/commands/c.toml": "prompt = [1]\ndescription = false",
		"home/.cursor/mcp.json":        `["x"]`,
		"home/.cursor/commands/z.md":   "fine",
	})
	if text := Scan(odd.Place).Text; !strings.Contains(text, "command z") || strings.Contains(text, "could not be read") {
		t.Error(text)
	}
	if text := Scan(newWorld(t, nil).Place, "cursor").Text; !strings.Contains(text, "Nothing") {
		t.Error(text)
	}
}

// TestPacked: what is built in is import.js as it is, without its comments.
func TestPacked(t *testing.T) {
	r, err := gzip.NewReader(bytes.NewReader(packed))
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(r)
	src, err := os.ReadFile("import.js")
	var want strings.Builder
	for l := range strings.Lines(strings.ReplaceAll(string(src), "\r\n", "\n")) {
		if l = strings.TrimLeft(l, " "); !strings.HasPrefix(l, "//") {
			want.WriteString(l)
		}
	}
	if err != nil || string(got) != want.String() {
		t.Error("run go generate ./internal/importing", err)
	}
}

func parseTOML(s string) (out any, err error) {
	v, err := (&Place{Env: os.Getenv}).script(nil)
	if err != nil {
		return nil, err
	}
	read, _ := goja.AssertFunction(v)
	if v, err = read(nil, goja.New().ToValue(s)); err != nil {
		return nil, err
	}
	return v.Export(), nil
}

func TestTOML(t *testing.T) {
	got, err := parseTOML(`# top
a = 1
b.c = "x\ty\u00e9" # end
"d e" = 'raw\n'
[t."q.r"]
l = [ "a", # one
  'b',
]
i = { x = 1.5, "y z" = true }
m = """
one \
   two"""
n = '''
it's'''
when = 2026-01-02T03:04:05Z
[[many]]
k = 1
[[many]]
k = 2
`)
	want := map[string]any{"a": "1", "b": map[string]any{"c": "x\tyé"}, "d e": `raw\n`,
		"t":    map[string]any{"q.r": map[string]any{"l": []any{"a", "b"}, "i": map[string]any{"x": "1.5", "y z": true}, "m": "one two", "n": "it's", "when": "2026-01-02T03:04:05Z"}},
		"many": []any{map[string]any{"k": "1"}, map[string]any{"k": "2"}}}
	// Numbers and dates stay text: nothing here counts with them.
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("%v\n%#v", err, got)
	}
	for _, bad := range []string{"a", "a =", "a = \"x", "[t", "a = [1", "a = {x=1", "a = 'x' y", "a = 1\na = 2", "a = 1\na.b = 2", "a = \"\\q\"", "a = \"\\ud800x", strings.Repeat("a=[", 1) + strings.Repeat("[", 100000)} {
		if got, err := parseTOML(bad); err == nil {
			t.Errorf("%.40q: %v", bad, got)
		}
	}
}

func TestWords(t *testing.T) {
	src, dry, yes, err := Words([]string{"--dry-run", "codex", "--yes"})
	if err != nil || !dry || !yes || strings.Join(src, " ") != "codex" {
		t.Error(src, dry, yes, err)
	}
	for _, bad := range []string{"--all", "copilot", "codex gemini"} {
		if _, _, _, err := Words(strings.Fields(bad)); err == nil {
			t.Error(bad)
		}
	}
}

// A repository's file must not hold up the program.
func TestLargeFilesAreReadQuickly(t *testing.T) {
	n := maxFile / 16
	for name, text := range map[string]string{
		"escapes": "a = \"" + strings.Repeat(`\\`, n) + "\"", "letters": "a = \"" + strings.Repeat("\u00e9", n) + "\"",
		"lines": strings.Repeat("[[a]]\nb = 'c'\n", n/8), "quotes": "a = \"\"\"" + strings.Repeat(`" `, n) + "\"\"\"",
	} {
		start := time.Now()
		if _, err := parseTOML(text); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if d := time.Since(start); d > 20*time.Second { // it took minutes
			t.Errorf("%s: %v", name, d)
		}
	}
	// A prompt with a picture in it: a long word was searched again from each letter.
	w := newWorld(t, map[string]string{"home/.codex/prompts/logo.md": "Use this logo: data:image/png;base64," + strings.Repeat("aGVsbG8x", 4000)})
	start := time.Now()
	found := w.all("codex")
	if d := time.Since(start); d > 9*time.Second || len(found.Items) != 1 {
		t.Errorf("a long word: %v, %d things", d, len(found.Items))
	}
}
