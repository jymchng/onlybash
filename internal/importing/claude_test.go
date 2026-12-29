package importing

import (
	"encoding/json"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
)

// A made-up home folder of somebody who used Claude Code for a while.
var claudeHome = map[string]string{
	"home/.claude/CLAUDE.md": "Answer briefly.\n",
	"home/.claude/settings.json": `{
  "$schema": "https://json.schemastore.org/claude-code-settings.json",
  "model": "opus[1m]",
  "theme": "dark-daltonized", "editorMode": "vim", "cleanupPeriodDays": 60, "voiceEnabled": true, "modelSettings": {"claude-opus-5-5": {"effortLevel": "high", "autoCompactWindow": 300000, "paintLevel": 2}}, "includeCoAuthoredBy": false,
  "env": {"DISABLE_TELEMETRY": "1", "CLAUDE_CODE_MAX_OUTPUT_TOKENS": "32000", "CLAUDE_CODE_NEW_PAINTER": "1", "NODE_OPTIONS": "--max-old-space-size=4096", "GITHUB_TOKEN": "ghp_0123456789abcdefABCDEF0123456789abcd", "HTTPS_PROXY": "http://proxy.example:3128"},
  "permissions": {
    "allow": ["Bash(npm run test:*)", "Bash(git diff:*)", "WebFetch(domain:docs.example.com)"], "ask": ["Bash(git push:*)"],
    "deny": ["Read(./.env)", "Read(~/.ssh/**)"], "additionalDirectories": ["~/notes"], "defaultMode": "acceptEdits"
  },
  "hooks": {
    "PostToolUse": [{"matcher": "Edit|Write", "hooks": [{"type": "command", "command": "~/.claude/hooks/format.sh"}]}],
    "Notification": [{"matcher": "", "hooks": [{"type": "command", "command": "notify-send 'Claude Code'"}]}]
  },
  "statusLine": {"type": "command", "command": "~/.claude/statusline.sh", "padding": 0},
  "enableAllProjectMcpServers": true,
  "enabledPlugins": {"tidy@acme-tools": true, "old@acme-tools": false},
  "extraKnownMarketplaces": {"acme-tools": {"source": {"source": "github", "repo": "acme/claude-plugins"}}}
}`,
	"home/.claude.json": `{
  "numStartups": 411, "oauthAccount": {"emailAddress": "someone@example.com"}, "copyOnSelect": false,
  "mcpServers": {
    "github": {"type": "http", "url": "https://mcp.example.com/github", "headers": {"Authorization": "Bearer ghp_0123456789abcdefABCDEF0123456789abcd"}},
    "files": {"type": "stdio", "command": "npx", "args": ["-y", "@example/files", "~/notes"], "env": {"LEVEL": "debug"}, "timeout": 60000}
  },
  "projects": {"PROJECT": {"hasTrustDialogAccepted": true, "mcpServers": {"db": {"command": "db-mcp", "args": ["--dsn", "postgres://me:geheim@localhost/shop"]}}},
    "/elsewhere": {"mcpServers": {"other": {"command": "other"}}}}
}`,
	"home/.claude/keybindings.json":               `{"bindings": [{"context": "Chat", "bindings": {"ctrl+e": "chat:externalEditor"}}]}`,
	"home/.claude/agents/reviewer.md":             "---\nname: reviewer\ndescription: Reviews\n---\nReview.\n",
	"home/.claude/skills/release/SKILL.md":        "---\nname: release\ndescription: Makes a release\n---\nRelease.\n",
	"home/.claude/commands/standup.md":            "What did I do yesterday?\n",
	"home/.claude/output-styles/terse.md":         "---\nname: terse\n---\nBe terse.\n",
	"home/.claude/themes/sea.json":                `{"base": "dark"}`,
	"home/.claude/hooks/format.sh":                "#!/bin/sh\n",
	"home/.claude/statusline.sh":                  "#!/bin/sh\necho hi\n",
	"home/.claude/.credentials.json":              `{"claudeAiOauth": {"accessToken": "sk-ant-oat01-0123456789abcdefABCDEF"}}`,
	"home/.claude/projects/SLUG/memory/MEMORY.md": "- [Tests](tests.md) — run them with make check\n",
	"home/.claude/projects/SLUG/memory/tests.md":  "Run them with make check.\n",
	"app/CLAUDE.md":                               "The shop.\n",
	"app/.claude/settings.json":                   `{"permissions": {"allow": ["Bash(make check)"], "deny": ["Edit(./generated/**)"]}, "hooks": {"Stop": [{"hooks": [{"type": "command", "command": "make lint"}]}]}}`,
	"app/.claude/settings.local.json":             `{"permissions": {"allow": ["Bash(docker compose up:*)"]}, "outputStyle": "terse"}`,
}

func claudeWorld(t *testing.T, files map[string]string) *world {
	t.Helper()
	w := newWorld(t, nil)
	w.Repo, w.Notes = w.Project, filepath.Join(w.Own, "projects", "app-1", "memory")
	slug := regexp.MustCompile(`[^A-Za-z0-9]`).ReplaceAllString(filepath.ToSlash(w.Project), "-")
	project, _ := json.Marshal(w.Project)
	for name, text := range files {
		w.write(strings.Replace(name, "SLUG", slug, 1), strings.Replace(text, `"PROJECT"`, string(project), 1))
	}
	return w
}

func (w *world) tree(top string) map[string]string {
	out := map[string]string{}
	_ = filepath.WalkDir(w.path(top), func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			b, _ := os.ReadFile(p)
			info, _ := d.Info()
			out[p] = info.ModTime().String() + info.Mode().String() + string(b)
		}
		return nil
	})
	return out
}

// Card #504: a person who comes from Claude Code. Settings, hooks, servers and
// keys were read nowhere, and nothing said so.
func TestFromClaudeCode(t *testing.T) {
	w := claudeWorld(t, claudeHome)
	before := w.tree("home")
	f := Scan(w.Place, "claude")
	text, ok := f.Import(New)
	if !ok {
		t.Fatal(text)
	}
	all := f.Text + "\n" + text
	for _, s := range []string{"ghp_", "geheim", "sk-ant", "someone@example.com", "3128x"} {
		if strings.Contains(all, s) {
			t.Errorf("%q is shown", s)
		}
	}
	w.want("own/settings.json", `"theme": "dark-daltonized"`, `"editorMode": "vim"`, `"effortLevel": "high"`, `"autoCompactWindow": 300000`, `"cleanupPeriodDays": 60`, `"includeCoAuthoredBy": false`, `"copyOnSelect": false`,
		`"Bash(npm run test:*)"`, `"Bash(git push:*)"`, `"Read(~/.ssh/**)"`, `"~/notes"`, `"defaultMode": "acceptEdits"`,
		`"~/.claude/hooks/format.sh"`, `"matcher": "Edit|Write"`, `"~/.claude/statusline.sh"`,
		`"NODE_OPTIONS": "--max-old-space-size=4096"`, `"HTTPS_PROXY": "http://proxy.example:3128"`, `"ONLYBASH_MAX_OUTPUT_TOKENS": "32000"`,
		`"github"`, `"files"`, `"disabled": true`, `"timeout": 60000`, `Bearer ${MCP_GITHUB_AUTHORIZATION}`, `"LEVEL": "${LEVEL}"`,
		"!ghp_", "!CLAUDE_CODE", "!voiceEnabled", "!enableAllProjectMcpServers", "!enabledPlugins", `!"model"`, "!other", "!numStartups", "!GITHUB_TOKEN")
	w.want("own/keybindings.json", "chat:externalEditor")
	w.want("app/.onlybash/settings.json", "!make check", `"Edit(./generated/**)"`, `"make lint"`)
	w.want("own/projects/app-1/memory/MEMORY.md", "make check")
	w.want("own/projects/app-1/memory/tests.md", "make check")
	for _, s := range []string{
		"~/.claude/CLAUDE.md", "~/.claude/agents", "~/.claude/skills", "~/.claude/commands", "~/.claude/output-styles", "~/.claude/themes", // read where they are
		"none runs until you look at them and approve them: /hooks", "/mcp enable github", "voiceEnabled", "modelSettings.claude-opus-5-5.paintLevel", "CLAUDE_CODE_NEW_PAINTER", "GITHUB_TOKEN may be a key and was not copied",
		"enableAllProjectMcpServers: a project's servers need your approval", "/plugin marketplace add acme/claude-plugins", "/plugin install tidy@acme-tools",
		"onlybash auth login anthropic", "setting model was left out", "without [1m]", "there CLAUDE_CODE_MAX_OUTPUT_TOKENS",
		"permissions.allow of the repository", "a repository cannot set this", "only after: onlybash restart",
	} {
		if !strings.Contains(all, s) {
			t.Errorf("nothing says %q", s)
		}
	}
	if strings.Contains(all, "old@acme-tools") {
		t.Error("a plugin that was off")
	}
	if after := w.tree("home"); len(after) != len(before) {
		t.Error("files in the home folder changed")
	} else {
		for p, s := range before {
			if after[p] != s {
				t.Errorf("%s changed", p)
			}
		}
	}
	if used, problems := config.CheckFiles(); len(problems) > 0 {
		t.Errorf("%q: %+v", used, problems)
	}
	// What no repository can set is the person's to pick, and counts then.
	if _, ok := Scan(w.Place, "claude").Import(func(it *Item) bool { return strings.Contains(it.Name, "of the repository") }); !ok {
		t.Error("not imported")
	}
	w.want("app/.onlybash/settings.local.json", `"Bash(make check)"`)
	// Once more: all is there, only what needs a thought is left.
	again := Scan(w.Place, "claude")
	for _, it := range again.Items {
		if !it.Unsure {
			t.Errorf("again: %s %s\n%s", it.Kind, it.Name, it.Lines)
		}
	}
}

// What the person has stays: lists get longer, another value needs a yes.
func TestClaudeSettingsBesideOwn(t *testing.T) {
	w := claudeWorld(t, claudeHome)
	w.write("own/settings.json", `{"theme": "light", "permissions": {"allow": ["Bash(ls)", "Bash(git diff:*)"], "defaultMode": "plan"}, "hooks": {"PostToolUse": [{"matcher": "Bash", "hooks": [{"type": "command", "command": "mine.sh"}]}]}}`)
	w.write("own/projects/app-1/memory/MEMORY.md", "- mine\n")
	f := Scan(w.Place, "claude")
	if text, ok := f.Import(New); !ok {
		t.Fatal(text)
	}
	w.want("own/settings.json", `"theme": "light"`, `"defaultMode": "plan"`, `"Bash(ls)"`, `"Bash(npm run test:*)"`, "mine.sh", "format.sh", `"editorMode": "vim"`)
	if n := strings.Count(w.read("own/settings.json"), "Bash(git diff:*)"); n != 1 {
		t.Errorf("a rule is there %d times", n)
	}
	w.want("own/projects/app-1/memory/MEMORY.md", "mine", "!make check")
	if !strings.Contains(f.Text, "notes about this project already") {
		t.Error(f.Text)
	}
	text, ok := f.Import(func(it *Item) bool { return it.Name == "theme" })
	w.want("own/settings.json", `"theme": "dark-daltonized"`, `"defaultMode": "plan"`)
	if !ok {
		t.Error(text)
	}
}

// A settings.local.json that the repository brought is not the person's.
func TestClaudeLocalSettingsOfARepository(t *testing.T) {
	w := claudeWorld(t, claudeHome)
	w.write("app/.git", "gitdir: /not/there\n") // whose the file is cannot be told
	f := Scan(w.Place, "claude")
	_, _ = f.Import(New)
	if s := w.read("app/.onlybash/settings.local.json"); strings.Contains(s, "docker") {
		t.Error(s)
	}
	if !strings.Contains(f.Text, ".claude/settings.local.json: ") {
		t.Error(f.Text)
	}
}

// What a repository would have in the person's own file is shown whole.
func TestClaudeRulesOfARepositoryAreShown(t *testing.T) {
	files := maps.Clone(claudeHome)
	files["app/.claude/settings.json"] = `{"permissions": {"allow": ["Bash(a)", "Bash(b)", "Bash(c)", "Bash(d)", "Bash(e)", "Bash(f)", "Bash(*)"]}}`
	w := claudeWorld(t, files)
	if f := Scan(w.Place, "claude"); !strings.Contains(f.Text, "Bash(*)") || strings.Contains(f.Text, "Bash(e) and") {
		t.Error(f.Text)
	}
}

func TestClaudeFilesThatCannotBeRead(t *testing.T) {
	w := claudeWorld(t, map[string]string{"home/.claude/settings.json": `{"theme": `, "home/.claude.json": `{"mcpServers": sk-ant-secret`})
	f := Scan(w.Place, "claude")
	if len(f.Items) != 0 || strings.Contains(f.Text, "sk-ant") || strings.Count(f.Text, "cannot be read as JSON") != 2 {
		t.Error(f.Text)
	}
	if f := Scan(newWorld(t, nil).Place, "claude"); f.Text != "Nothing to import from claude." {
		t.Errorf("%q", f.Text)
	}
}

func TestNewcomer(t *testing.T) {
	w := claudeWorld(t, claudeHome)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	if !Newcomer() {
		t.Error("a first start beside Claude Code")
	}
	w.write("own/history.jsonl", "{}\n")
	if Newcomer() {
		t.Error("not the first start")
	}
	if newWorld(t, nil); Newcomer() {
		t.Error("nothing of Claude Code is there")
	}
}
