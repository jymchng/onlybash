package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/config"
)

// finish runs a command's work and applies its message.
func finish(t *testing.T, m model, cmd tea.Cmd) model {
	t.Helper()
	if cmd == nil {
		t.Fatal("no command")
	}
	next, _ := m.Update(cmd())
	return next.(model)
}

func TestPluginPanel(t *testing.T) {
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
	put("p/.claude-plugin/plugin.json", `{"name":"demo"}`)
	put("p/commands/go.md", "Go")
	put("p/.mcp.json", `{"mcpServers":{"srv":{"command":"run-me","args":["`+strings.Repeat("a", 900)+`TAIL"]}}}`)
	o := plainOpts()
	o.Workspace = dir
	m := newModel(o)
	m.width, m.height = 80, 18
	count := func() int {
		st, err := config.PluginStore().State()
		if err != nil {
			t.Fatal(err)
		}
		return len(st.Plugins)
	}

	cmd := m.execCommandArgs("/plugin", "install ./p")
	m = pressKeys(t, m, keyRunes("y")) // typed while it is fetched: no approval
	m = finish(t, m, cmd)
	if v := m.View(); !strings.Contains(v, "Install this plugin?") || !strings.Contains(v, "more lines, then you can approve") {
		t.Fatalf("review:\n%s", v)
	}
	m = pressKeys(t, m, keyRunes("y"))
	if m.pluginPanel.staged == nil || count() != 0 {
		t.Fatal("approved before all of it was on screen")
	}
	all := m.View()
	for i := 0; i < 30 && !m.pluginPanel.seenEnd; i++ {
		m = pressKeys(t, m, kSpace)
		all += m.View()
	}
	if !strings.Contains(all, "TAIL") || !strings.Contains(all, "❯ Install for you (user scope)") {
		t.Fatalf("the end of the command was not shown:\n%s", all)
	}
	next, cmd := m.Update(keyRunes("y"))
	m = finish(t, next.(model), cmd)
	if count() != 1 {
		t.Fatalf("not installed:\n%s", m.View())
	}
	if v := m.View(); !strings.Contains(v, "[Installed]") || !strings.Contains(v, "❯ demo · local · ✔ enabled") || !strings.Contains(v, "Installed demo@local. It is active") {
		t.Fatalf("list:\n%s", v)
	}
	next, cmd = m.Update(kSpace)
	m = finish(t, next.(model), cmd)
	if v := m.View(); !strings.Contains(v, "▸ Disabled (1)") {
		t.Fatalf("switch off:\n%s", v)
	}
	m = pressKeys(t, m, kEnter, kDown)
	if v := m.View(); !strings.Contains(v, "❯ demo · local · ◯ disabled") {
		t.Fatalf("the disabled ones do not unfold:\n%s", v)
	}
	m = pressKeys(t, m, kEsc)
	if m.pluginPanel != nil {
		t.Fatal("still open")
	}

	// Closing the panel while it fetches drops the result.
	put("q/commands/x.md", "X")
	cmd = m.execCommandArgs("/plugin", "install ./q")
	m = pressKeys(t, m, kEsc)
	m = finish(t, m, cmd)
	if m.pluginPanel != nil || count() != 1 {
		t.Fatal("a cancelled install came back")
	}
	if left, _ := os.ReadDir(filepath.Join(config.PluginStore().Root, "staging")); len(left) != 0 {
		t.Fatalf("staging left: %v", left)
	}
}

func TestPluginOptionsAndReload(t *testing.T) {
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
	put("p/.claude-plugin/plugin.json", `{"name":"demo","version":"1.0","userConfig":{
		"port":{"type":"number","title":"Port","description":"Where it listens","required":true},
		"token":{"type":"string","title":"Token","description":"The key","sensitive":true}}}`)
	put("p/themes/night.json", `{"base":"dark"}`)
	o := plainOpts()
	o.Workspace = dir
	m := newModel(o)
	m.width, m.height = 80, 40
	m.pluginsSeen = &seenPlugins{byID: map[string]seenPlugin{}}
	enter := tea.KeyMsg{Type: tea.KeyEnter}

	m = finish(t, m, m.execCommandArgs("/plugin", "install ./p"))
	m = pressKeys(t, m, keyRunes("y"))
	if v := m.View(); !strings.Contains(v, "Options of demo@local") || !strings.Contains(v, "Where it listens") || !strings.Contains(v, "1 of 2") {
		t.Fatalf("no question:\n%s", v)
	}
	m = pressKeys(t, m, keyRunes("many"), enter)
	if v := m.View(); !strings.Contains(v, "want a number") {
		t.Fatalf("%s", v)
	}
	m = pressKeys(t, m, tea.KeyMsg{Type: tea.KeyCtrlU}, keyRunes("8080"), enter, keyRunes("s3cret"))
	if v := m.View(); strings.Contains(v, "s3cret") || !strings.Contains(v, "••••••") {
		t.Fatalf("the secret is on screen:\n%s", v)
	}
	next, cmd := m.Update(enter)
	m = finish(t, next.(model), cmd)
	got, err := config.PluginOptions("demo@local")
	if err != nil || got[0].Text() != "8080" || got[1].Text() != "s3cret" {
		t.Fatalf("%v %+v", err, got)
	}

	// The details page changes one; what is left empty stays.
	m = pressKeys(t, m, enter)
	if v := m.View(); !strings.Contains(v, "demo @ local") || !strings.Contains(v, "Themes: night") || !strings.Contains(v, "❯ Disable plugin") {
		t.Fatalf("details:\n%s", v)
	}
	m = pressKeys(t, m, kDown, kDown, enter, keyRunes("9090"), enter)
	next, cmd = m.Update(enter)
	m = finish(t, next.(model), cmd)
	if got, _ = config.PluginOptions("demo@local"); got[0].Text() != "9090" || got[1].Text() != "s3cret" {
		t.Fatalf("%+v", got)
	}
	m = pressKeys(t, m, kEsc)

	m.pluginsSeen = &seenPlugins{byID: map[string]seenPlugin{"demo@local": {version: "0.9"}, "old@local": {on: true}}}
	m = finish(t, m, m.execCommandArgs("/reload-plugins", ""))
	for _, want := range []string{"1 plugin, 1 on", "demo@local switched on", "demo@local updated: 0.9 → 1.0", "- old@local uninstalled"} {
		if v := m.View(); !strings.Contains(v, want) {
			t.Errorf("no %q in\n%s", want, v)
		}
	}
	m = finish(t, m, m.execCommandArgs("/reload-plugins", ""))
	if v := m.View(); !strings.Contains(v, "Nothing changed.") {
		t.Fatalf("%s", v)
	}

	t.Chdir(dir)
	if s := themeFiles(); len(s) != 1 || s[0] != "demo:night" {
		t.Fatalf("themes %v", s)
	}
	if _, err := loadTheme("demo:night"); err != nil {
		t.Fatal(err)
	}
}

// The tabs, from a new marketplace to an installed plugin and away again.
func TestPluginTabs(t *testing.T) {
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
	put("shop/.claude-plugin/marketplace.json", `{"name":"acme","owner":{"name":"A"},"plugins":[
		{"name":"fmt","source":"./fmt","description":"Formats what changed"},
		{"name":"notes","source":"./notes","description":"Keeps release notes"},{"name":"bad name!","source":"./x"}]}`)
	put("shop/fmt/commands/go.md", "Go")
	put("shop/notes/commands/write.md", "Write")
	o := plainOpts()
	o.Workspace = dir
	m := newModel(o)
	m.width, m.height = 90, 40
	do := func(k tea.KeyMsg) {
		t.Helper()
		next, cmd := m.Update(k)
		m = finish(t, next.(model), cmd)
	}
	see := func(wants ...string) {
		t.Helper()
		v := m.View()
		for _, w := range wants {
			if !strings.Contains(v, w) {
				t.Fatalf("no %q in\n%s", w, v)
			}
		}
	}
	m = finish(t, m, m.execCommandArgs("/plugin", ""))
	see("Plugins", "[Discover]", "Marketplaces", "⌕ Search…", "No marketplaces yet")
	m = pressKeys(t, m, kTab, kTab, kEnter, keyRunes("./shop"))
	see("Enter marketplace source:", "owner/repo", "❯ ./shop")
	do(kEnter)
	see("[Marketplaces]", "● acme", "2 available · 0 installed", "Added the marketplace acme", "Errors (1)")
	m = pressKeys(t, m, kTab)
	see("[Errors (1)]", "acme (marketplace)", "bad name!")
	m = pressKeys(t, m, kTab, kTab)
	see("[Discover]", "❯ fmt · acme", "Formats what changed", "notes · acme")
	m = pressKeys(t, m, keyRunes("release"))
	see("⌕ release", "❯ notes · acme")
	if strings.Contains(m.View(), "Formats what changed") {
		t.Fatal("the search did not narrow the list")
	}
	do(kEnter)
	see("Install this plugin?", "❯ Install for you (user scope)", "Install for you, in this repo only (local scope)", "Back to plugin list")
	do(kEnter)
	see("[Installed]", "❯ notes · acme · ✔ enabled", "Installed notes@acme")
	m = pressKeys(t, m, kEnter, kDown, kDown)
	see("notes @ acme", "Skills: write", "❯ Uninstall")
	do(kEnter)
	see("Uninstalled notes@acme", "No plugins.")

	m = finish(t, m, m.execCommandArgs("/plugin", "install fmt")) // a bare name
	see("Install this plugin?", "fmt@acme")
	m = pressKeys(t, m, kDown)
	do(kEnter)
	see("❯ fmt · acme · ✔ enabled")
	m = pressKeys(t, m, kEnter, kDown, kDown, kEnter)
	see("enable it for everyone", "❯ Disable for me", "Uninstall for everyone")
	do(kEnter)
	see("Disabled fmt@acme for you in this project", "▸ Disabled (1)")

	m = finish(t, m, m.execCommandArgs("/plugin", "marketplace remove acme"))
	see("uninstall its plugins first")
	m = pressKeys(t, m, kDown, keyRunes("r"))
	see("Remove this marketplace?", "❯ Remove acme", "Keep it")
	m = pressKeys(t, m, kEsc, kEsc, kEsc)
	if m.pluginPanel != nil {
		t.Fatal("still open")
	}
}

// A search lists a hit in the name before one in the description, each group in
// its own order.
func TestPluginSearchOrder(t *testing.T) {
	s := &pluginSheet{query: "GIT"}
	for _, n := range []string{"notes", "git-log", "tasks", "my-git"} {
		s.shops = append(s.shops, config.PluginMarket{Offers: []config.PluginOffer{{ID: n + "@shop", Name: n, Description: "for git"}}})
	}
	var got []string
	for _, r := range s.rows(newStyles(true)) {
		got = append(got, r.title)
	}
	if want := "git-log my-git notes tasks"; strings.Join(got, " ") != want {
		t.Errorf("rows: %v, want %s", got, want)
	}
}
