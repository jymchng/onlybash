package tui

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/i18n"
)

// A file with every kind of hook, and one of a plugin.
func hookPages() map[string]hooks.Source {
	return map[string]hooks.Source{
		"1 a changed file": {Scope: "project", Path: "/p/.onlybash/settings.json", Status: hooks.StatusChanged, ApprovalHash: "sha256:1", Files: map[string]string{"./check.sh": "sha256:2"},
			Changes: []string{"the hook definitions changed", "./check.sh changed", "./new.sh is new", "./old.sh is gone"},
			Notes:   []string{"./lint.sh is taken from whatever project is open, so it cannot be pinned"},
			Handlers: []hooks.Handler{
				{Event: "PreToolUse", Matcher: "Bash", Type: "command", Command: "./check.sh", If: "Bash(git *)", TimeoutSec: 5, OnFailure: "block"},
				{Event: "Stop", Type: "command", Command: "say done", Async: true, State: hooks.StateUnapproved, Problem: "this file was approved before OnlyBash ran async hooks; approve it again"},
				{Event: "Stop", Type: "command", Command: "test", AsyncRewake: true, Shell: "powershell"},
				{Event: "PostToolUse", Type: "http", URL: "https://x.example/hook", HeaderNames: []string{"Authorization"}, EnvVars: []string{"TOKEN", "USER"}},
				{Event: "PostToolUse", Type: "mcp_tool", Server: "docs", Tool: "note", Input: json.RawMessage(`{"a":1}`)},
				{Event: "Stop", Type: "prompt", Prompt: "Is it done?", ContinueOnBlock: true},
				{Event: "Stop", Type: "prompt", Prompt: "Is it good?", Model: "small"},
				{Event: "Stop", Type: "agent", Prompt: "Look at the tests"},
			}},
		"2 a skill": {Scope: "project", Kind: hooks.KindSkill, Name: "deploy", File: "deploy/SKILL.md", Path: "/p/deploy/SKILL.md", Status: hooks.StatusUnapproved, ApprovalHash: "sha256:1",
			Handlers: []hooks.Handler{{Event: "PreToolUse", Type: "command", Command: "./a", Once: true}}},
		"3 a plugin": {Scope: hooks.ScopePlugin, Plugin: "demo@shop", Path: "/x/hooks.json", Status: hooks.StatusApproved, Hash: "sha256:3",
			Handlers: []hooks.Handler{{Event: "SessionStart", Type: "command", Command: "./hello"}}},
	}
}

func hookPage(m *model, src hooks.Source, code string) []string {
	i18n.Use(code)
	m.hooksPanel = &hooksSheet{page: &src}
	return strings.Split(strings.Trim(stripANSI(m.renderHooksSheet(m.width)), "\n"), "\n")[1:]
}

func TestHookPagesInGerman(t *testing.T) {
	inGerman(t)
	m := newModel(plainOpts())
	m.width, m.height = 78, 200
	var file strings.Builder
	pages := hookPages()
	for _, name := range slices.Sorted(maps.Keys(pages)) {
		en, de := hookPage(&m, pages[name], "en"), hookPage(&m, pages[name], "de")
		beside(&file, name, en, de)
		if v := strings.Join(de, "\n"); !strings.Contains(v, "Erlauben") && !strings.Contains(v, "Zurück") {
			t.Errorf("%s is English:\n%s", name, v)
		}
	}
	goldenWords(t, "hook_pages_de.golden", file.String())
}

// A reason that is not known keeps the whole page in English.
func TestUnknownHookPageStaysEnglish(t *testing.T) {
	inGerman(t)
	m := newModel(plainOpts())
	m.width, m.height = 78, 200
	for name, src := range map[string]hooks.Source{
		"a problem of a hook": {Path: "/p/a", Status: hooks.StatusUnapproved, ApprovalHash: "x", Handlers: []hooks.Handler{{Event: "Stop", Command: "a", State: "invalid", Problem: "timeout must be a number"}}},
		"a problem of a file": {Path: "/p/a", Status: hooks.StatusUnreadable, Error: "open /p/a: permission denied", ApprovalHash: "x"},
		"another change":      {Path: "/p/a", Status: hooks.StatusChanged, Changes: []string{"the order of the hooks changed"}, ApprovalHash: "x"},
	} {
		en, de := hookPage(&m, src, "en"), hookPage(&m, src, "de")
		if strings.Join(en, "\n") != strings.Join(de, "\n") {
			t.Errorf("%s:\n%s", name, strings.Join(de, "\n"))
		}
	}
}

func TestPluginReviewInGerman(t *testing.T) {
	inGerman(t)
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(t.TempDir(), "none.json"))
	dir := t.TempDir()
	put := func(p, b string) {
		full := filepath.Join(dir, p)
		_ = os.MkdirAll(filepath.Dir(full), 0o755)
		if err := os.WriteFile(full, []byte(b), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put("p/.claude-plugin/plugin.json", `{"name":"demo","version":"1.0.0"}`)
	put("p/commands/go.md", "Go")
	put("p/run.sh", "true")
	put("p/hooks/hooks.json", `{"hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"./run.sh","timeout":5}]}]}}`)
	put("p/.mcp.json", `{"mcpServers":{"srv":{"command":"run-me","args":["x"],"env":{"A":"b"}},"web":{"type":"http","url":"https://x.example/mcp"}}}`)
	put("q/.claude-plugin/plugin.json", `{"name":"odd","lspServers":{"go":{"command":"gopls","extensionToLanguage":{".go":"go"}}}}`)
	o := plainOpts()
	o.Workspace = dir
	m := newModel(o)
	m.width, m.height = 78, 80
	draw := func(code string) []string {
		i18n.Use(code)
		return strings.Split(strings.ReplaceAll(strings.Trim(stripANSI(m.renderPluginSheet(78)), "\n"), dir, "/d"), "\n")[1:]
	}
	m = finish(t, m, m.execCommandArgs("/plugin", "install ./p"))
	en, de := draw("en"), draw("de")
	if v := strings.Join(de, "\n"); !strings.Contains(v, "Dieses Plugin installieren?") || !strings.Contains(v, "Hook bei PreToolUse(Bash): führt aus: ./run.sh (timeout 5)") {
		t.Errorf("%s", v)
	}
	var file strings.Builder
	beside(&file, "a plugin", en, de)
	t.Log(file.String())
	m = pressKeys(t, m, kEsc)
	m = finish(t, m, m.execCommandArgs("/plugin", "install ./q"))
	en, de = draw("en"), draw("de")
	if v := strings.Join(de, "\n"); v != strings.Join(en, "\n") || !strings.Contains(v, "gopls") {
		t.Errorf("a line of a language server is English, so all is:\n%s", v)
	}
}

// The lists have each sentence that the two packages say, and no other.
func TestApprovalSentences(t *testing.T) {
	text := `"((?:[^"\\]|\\.)*)"`
	for _, c := range []struct {
		list  []string
		files map[string]string
	}{
		{hookPageTexts, map[string]string{"hooks/describe.go": `\b(?:say|add)\(` + text}},
		{pluginPageTexts, map[string]string{"plugins/review.go": `\b(?:say|add|section)\(` + text, "plugins/programs.go": `\bsay\(` + text, "plugins/depend.go": `\bsay\(` + text, "plugins/store.go": `\b(?:say\(|more = )` + text}},
	} {
		said := []string{"", "invalid", "unsupported", "not approved", "the hook definitions changed"}
		for file, find := range c.files {
			src, err := os.ReadFile(filepath.Join("..", filepath.FromSlash(file)))
			if err != nil {
				t.Fatal(err)
			}
			// Words put in a variable or joined to others pass by say.
			for _, bare := range regexp.MustCompile(`(?:with|from|on|line) (?:\+|:)?= "[^"%]*[a-z]{2}[^"]*"`).FindAll(src, -1) {
				t.Errorf("%s: %s is not said", file, bare)
			}
			for _, found := range regexp.MustCompile(find).FindAllSubmatch(src, -1) {
				s, err := strconv.Unquote(`"` + string(found[1]) + `"`)
				if err != nil {
					t.Fatal(err)
				}
				if said = append(said, s); s != "" && !slices.Contains(c.list, s) {
					t.Errorf("%s says %q, which is not in approval_words.go", file, s)
				}
			}
		}
		for _, s := range c.list {
			if !slices.Contains(said, s) {
				t.Errorf("nobody says %q", s)
			}
		}
	}
}
