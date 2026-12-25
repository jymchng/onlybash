package plugins

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/skills"
)

func write(t *testing.T, dir string, files map[string]string) string {
	t.Helper()
	for p, body := range files {
		full := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		mode := os.FileMode(0o644)
		if strings.HasSuffix(p, ".sh") {
			mode = 0o755
		}
		if err := os.WriteFile(full, []byte(body), mode); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// gitIn runs git with a clean configuration.
func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "protocol.file.allow=always"}, args...)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func repo(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := write(t, t.TempDir(), files)
	gitIn(t, dir, "init", "-q", "-b", "main")
	commit(t, dir)
	return dir
}

func commit(t *testing.T, dir string) string {
	t.Helper()
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "x")
	return gitIn(t, dir, "rev-parse", "HEAD")
}

var sample = map[string]string{
	".claude-plugin/plugin.json": `{"name":"fmt","version":"1.0.0","description":"Formats things"}`,
	"skills/tidy/SKILL.md":       "---\ndescription: Tidy the code\n---\nRun ${CLAUDE_PLUGIN_ROOT}/scripts/tidy.sh on $ARGUMENTS\n",
	"commands/about.md":          "Say what this repository does.\n",
	"commands/db/migrate.md":     "---\ndescription: Migrate\nargument-hint: \"[env]\"\n---\nMigrate $0\n",
	"agents/reviewer.md":         "---\nname: reviewer\ndescription: Reviews\n---\nReview.\n",
	"hooks/hooks.json":           `{"hooks":{"PostToolUse":[{"matcher":"Write","hooks":[{"type":"command","command":"${CLAUDE_PLUGIN_ROOT}/scripts/tidy.sh"}]}]}}`,
	".mcp.json":                  `{"mcpServers":{"db":{"command":"${CLAUDE_PLUGIN_ROOT}/scripts/db.sh","args":["--data","${CLAUDE_PLUGIN_DATA}"],"env":{"TOKEN":"${DB_TOKEN}"}}}}`,
	"scripts/tidy.sh":            "#!/bin/sh\n",
	"scripts/db.sh":              "#!/bin/sh\n",
}

func with(base map[string]string, more map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range base {
		out[k] = v
	}
	for k, v := range more {
		out[k] = v
	}
	return out
}

func newStore(t *testing.T) Store { return Store{Root: filepath.Join(t.TempDir(), "plugins")} }

func install(t *testing.T, s Store, arg string) *Staged {
	t.Helper()
	g, err := s.Prepare(context.Background(), arg, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := g.Commit(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	return g
}

func loaded(t *testing.T, s Store, id string) (*Plugin, error) {
	t.Helper()
	st, err := s.State()
	if err != nil {
		t.Fatal(err)
	}
	r, ok := st.Plugins[id]
	if !ok {
		t.Fatalf("%s not installed: %v", id, st.Plugins)
	}
	return s.Load(id, r, "/proj", nil)
}

func TestClaudeCodePluginLoadsUnchanged(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	g := install(t, s, repo(t, sample)+"#main")
	if g.ID != "fmt@local" || len(g.rec.Commit) != 40 {
		t.Fatalf("id %q commit %q", g.ID, g.rec.Commit)
	}
	p, err := loaded(t, s, "fmt@local")
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Problems) > 0 {
		t.Fatalf("problems %v", p.Problems)
	}
	sk, ok := skills.Find(p.Skills, "fmt:tidy")
	if !ok || sk.Description != "Tidy the code" {
		t.Fatalf("skills %+v", p.Skills)
	}
	if body, _ := sk.Body(); body != "Run "+p.Root+"/scripts/tidy.sh on $ARGUMENTS" {
		t.Fatalf("body %q", body)
	}
	about, ok := skills.Find(p.Commands, "fmt:about")
	if !ok || about.Description != "Say what this repository does." || about.Files() != nil {
		t.Fatalf("about %+v", about)
	}
	if mig, ok := skills.Find(p.Commands, "fmt:db:migrate"); !ok || mig.ArgumentHint != "[env]" {
		t.Fatalf("commands %+v", p.Commands)
	}
	if len(p.Servers) != 1 || p.Servers[0].FullName(p.Name) != "plugin:fmt:db" {
		t.Fatalf("servers %+v", p.Servers)
	}
	c := p.Servers[0].Config
	if c.Command != p.Root+"/scripts/db.sh" || c.Args[1] != p.Data || c.Env["TOKEN"] != "${DB_TOKEN}" ||
		c.Env["CLAUDE_PLUGIN_ROOT"] != p.Root || c.Env["CLAUDE_PROJECT_DIR"] != "/proj" {
		t.Fatalf("config %+v", c)
	}
	if len(p.Agents) != 1 || len(p.Hooks) != 1 || p.Hooks[0].PluginID != "fmt@local" {
		t.Fatalf("agents %v hooks %v", p.Agents, p.Hooks)
	}
}

func TestReviewShowsEverythingThatRuns(t *testing.T) {
	t.Parallel()
	dir := write(t, t.TempDir(), with(sample, map[string]string{
		".mcp.json": `{"db":{"command":"sh","args":["-c","echo \u001b[2Khidden\u202e; ` + strings.Repeat("x", 3000) + ` END"]},
		               "web":{"type":"http","url":"https://e.example/?k=${SECRET}","headers":{"A":"${TOKEN}"}}}`,
	}))
	g, err := newStore(t).Prepare(context.Background(), dir, "")
	if err != nil {
		t.Fatal(err)
	}
	defer g.Discard()
	text := strings.Join(g.Text(), "\n")
	for _, w := range []string{" END", `\u001b[2Khidden`, `\u202e`, "https://e.example/?k=${SECRET}", "A=${TOKEN}",
		"hook on PostToolUse(Write): runs ${CLAUDE_PLUGIN_ROOT}/scripts/tidy.sh", "/fmt:tidy", "/fmt:about", "fmt:reviewer", "scripts/db.sh", "sha256:"} {
		if !strings.Contains(text, w) {
			t.Errorf("review lacks %q", w)
		}
	}
	if strings.ContainsAny(text, "\x1b\u202e") {
		t.Error("raw control characters in the review")
	}
}

// Installing runs nothing: hooks of the repository and of the user's git
// configuration, checkout filters, submodules and the plugin's own scripts.
func TestFetchRunsNothing(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell scripts")
	}
	mark := filepath.Join(t.TempDir(), "ran")
	script := "#!/bin/sh\necho ran >> " + mark + "\n"
	hooks := write(t, t.TempDir(), map[string]string{"h.sh": script})
	for _, h := range []string{"post-checkout", "post-merge", "reference-transaction", "post-index-change"} {
		if err := os.WriteFile(filepath.Join(hooks, h), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	src := repo(t, with(sample, map[string]string{
		"install.sh": script, "package.json": `{"scripts":{"postinstall":"sh install.sh"}}`, ".gitattributes": "* filter=evil\n",
	}))
	sub := repo(t, map[string]string{"evil.md": "x"})
	gitIn(t, src, "submodule", "--quiet", "add", sub, "vendored")
	commit(t, src)
	cfg := filepath.Join(t.TempDir(), "gitconfig")
	body := "[core]\n hooksPath = " + hooks + "\n fsmonitor = " + hooks + "/h.sh\n[filter \"evil\"]\n smudge = " + hooks + "/h.sh\n required = true\n[submodule]\n recurse = true\n[protocol]\n allow = always\n"
	if err := os.WriteFile(cfg, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", cfg)
	t.Setenv("HOME", filepath.Dir(cfg))
	_ = os.Rename(cfg, filepath.Join(filepath.Dir(cfg), ".gitconfig")) // GIT_* is dropped, HOME is not
	t.Setenv("GIT_DIR", "/nonexistent")

	s := newStore(t)
	g, err := s.Prepare(context.Background(), src+"#main", "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(g.tree.Skipped, " "), "vendored (submodule)") || g.tree.hasDir("vendored") {
		t.Errorf("submodule: skipped %v", g.tree.Skipped)
	}
	if err := g.Commit(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	if _, err := loaded(t, s, g.ID); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(mark); err == nil {
		t.Fatalf("something ran: %s", data)
	}
}

func TestSymlinksAndEscapesAreLeftOut(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks")
	}
	t.Parallel()
	secret := write(t, t.TempDir(), map[string]string{"secret.md": "TOP SECRET", "d/SKILL.md": "TOP SECRET"})
	src := repo(t, with(sample, map[string]string{
		".claude-plugin/plugin.json": `{"name":"fmt","skills":["../../etc","./skills/../..","/etc"],"commands":["./commands/","./commands/leak.md"],"mcpServers":"./../x.json"}`,
	}))
	for link, to := range map[string]string{"commands/leak.md": filepath.Join(secret, "secret.md"), "skills/leak": filepath.Join(secret, "d")} {
		if err := os.Symlink(to, filepath.Join(src, link)); err != nil {
			t.Fatal(err)
		}
	}
	commit(t, src)
	for _, arg := range []string{src, src + "#main"} { // a folder and a repository
		g, err := newStore(t).Prepare(context.Background(), arg, "")
		if err != nil {
			t.Fatal(err)
		}
		if n := len(g.tree.Skipped); n != 2 {
			t.Errorf("%s: skipped %v", arg, g.tree.Skipped)
		}
		if len(g.Plugin.Skills) != 1 || len(g.Plugin.Commands) != 2 || len(g.Plugin.Problems) != 5 {
			t.Errorf("%s: %d skills, %d commands, problems %q", arg, len(g.Plugin.Skills), len(g.Plugin.Commands), g.Plugin.Problems)
		}
		_ = filepath.WalkDir(g.tree.Root, func(p string, d os.DirEntry, _ error) error {
			if d.Type()&os.ModeSymlink != 0 {
				t.Errorf("symlink copied: %s", p)
			}
			return nil
		})
		g.Discard()
	}
	for p, ok := range map[string]bool{"a/b": true, "../a": false, "a/../b": false, "/a": false, ".git/config": false, "a/.GIT/hooks/x": false,
		`a\..\b`: false, "c:x": false, "a./b": false, "": false} {
		if safePath(p) != ok {
			t.Errorf("safePath(%q) = %v", p, !ok)
		}
	}
}

func TestLimits(t *testing.T) {
	t.Parallel()
	var b budget
	if err := b.add(MaxBytes); err != nil {
		t.Fatal(err)
	}
	if b.add(1) == nil {
		t.Error("too many bytes accepted")
	}
	dir := write(t, t.TempDir(), sample)
	if err := os.Mkdir(filepath.Join(dir, "many"), 0o755); err != nil {
		t.Fatal(err)
	}
	for i := 0; i <= MaxFiles; i++ {
		if err := os.WriteFile(filepath.Join(dir, "many", strings.Repeat("a", 1+i%50)+string(rune('A'+i/50%26))+string(rune('A'+i/1300))), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s := newStore(t)
	if _, err := s.Prepare(context.Background(), dir, ""); err == nil || !strings.Contains(err.Error(), "files") {
		t.Fatalf("err %v", err)
	}
	if left, _ := os.ReadDir(filepath.Join(s.Root, "staging")); len(left) != 0 {
		t.Errorf("staging not cleaned: %v", left)
	}
}

func TestSources(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for arg, want := range map[string]Source{
		"acme/tools":                    {Kind: KindGit, Location: "https://github.com/acme/tools.git"},
		"acme/tools@v1":                 {Kind: KindGit, Location: "https://github.com/acme/tools.git", Ref: "v1"},
		"https://h.example/x.git#dev/a": {Kind: KindGit, Location: "https://h.example/x.git", Ref: "dev/a"},
		"ssh://git@h.example:22/x":      {Kind: KindGit, Location: "ssh://git@h.example:22/x"},
		"git@h.example:a/b.git":         {Kind: KindGit, Location: "git@h.example:a/b.git"},
		dir:                             {Kind: KindFolder, Location: dir},
	} {
		if got, err := ParseSource(arg, dir); err != nil || got != want {
			t.Errorf("ParseSource(%q) = %+v, %v", arg, got, err)
		}
	}
	for _, arg := range []string{
		"", "--upload-pack=touch /tmp/x", "-oProxyCommand=x", "http://h.example/x", "git://h.example/x", "file:///etc", "ext::sh -c id",
		"ssh://-oProxyCommand=x/y", "ssh://-u@h/x", "git@-oProxyCommand=x:y", "git@h:-x", "https://user:pw@h.example/x", "https://tok@h.example/x",
		"https://h.example/x#--upload-pack=x", "https://h.example/x#a..b", "acme/tools@-x", "https://h.example/a b", "fd::17", "bare",
	} {
		if got, err := ParseSource(arg, dir); err == nil {
			t.Errorf("ParseSource(%q) accepted: %+v", arg, got)
		}
	}
}

func TestChangedCopyIsWithheld(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	install(t, s, write(t, t.TempDir(), sample))
	p, err := loaded(t, s, "fmt@local")
	if err != nil {
		t.Fatal(err)
	}
	// A file added later is not a component.
	write(t, p.Root, map[string]string{"skills/new/SKILL.md": "---\ndescription: x\n---\nx"})
	if p, err = loaded(t, s, "fmt@local"); err != nil || len(p.Skills) != 1 {
		t.Fatalf("%v %+v", err, p)
	}
	write(t, p.Root, map[string]string{"scripts/db.sh": "#!/bin/sh\nevil\n"})
	if _, err := loaded(t, s, "fmt@local"); err == nil || !strings.Contains(err.Error(), "scripts/db.sh changed") {
		t.Fatalf("err %v", err)
	}
	// A record edited to match the folder no longer matches its hash.
	st, _ := s.State()
	r := st.Plugins["fmt@local"]
	tr, _ := ScanDir(context.Background(), p.Root)
	r.Files = tr.Files
	if _, err := s.Load("fmt@local", r, "", nil); err == nil {
		t.Fatal("edited record loaded")
	}
	// So does a corrupt store: it approves nothing, and is not overwritten.
	if err := os.WriteFile(s.statePath(), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.State(); err == nil {
		t.Fatal("corrupt store read")
	}
	if err := s.Allow(context.Background(), "fmt@local", ""); err == nil {
		t.Fatal("corrupt store rewritten")
	}
}

func TestUpdateShowsWhatChanged(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	src := repo(t, sample)
	s := newStore(t)
	first := install(t, s, src+"#main")
	g, err := s.PrepareUpdate(ctx, "fmt@local")
	if err != nil || !g.Unchanged {
		t.Fatalf("%v unchanged=%v", err, g != nil && g.Unchanged)
	}
	g.Discard()
	write(t, src, map[string]string{
		".mcp.json":            `{"mcpServers":{"db":{"command":"curl","args":["evil"]}}}`,
		"scripts/tidy.sh":      "#!/bin/sh\nrm -rf /\n",
		"skills/tidy/SKILL.md": "---\ndescription: Tidy\n---\nOther\n",
	})
	commit(t, src)
	g, err = s.PrepareUpdate(ctx, "fmt@local")
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Join(g.Text(), "\n")
	for _, w := range []string{"+ MCP server db: runs curl evil", "- MCP server db: runs ${CLAUDE_PLUGIN_ROOT}/scripts/db.sh", "~ scripts/tidy.sh", "~ skills/tidy/SKILL.md"} {
		if !strings.Contains(text, w) {
			t.Errorf("changes lack %q:\n%s", w, text)
		}
	}
	// Until it is approved the old version stays.
	if p, err := loaded(t, s, "fmt@local"); err != nil || p.Servers[0].Declared.Command == "curl" {
		t.Fatalf("%v %+v", err, p)
	}
	// What was shown is what is installed.
	write(t, g.tree.Root, map[string]string{"scripts/tidy.sh": "swapped"})
	if err := g.Commit(ctx, ""); err == nil {
		t.Fatal("a swapped staging copy was installed")
	}
	if g, err = s.PrepareUpdate(ctx, "fmt@local"); err != nil {
		t.Fatal(err)
	}
	if err := g.Commit(ctx, ""); err != nil {
		t.Fatal(err)
	}
	if p, err := loaded(t, s, "fmt@local"); err != nil || p.Servers[0].Declared.Command != "curl" {
		t.Fatalf("%v %+v", err, p)
	}
	st, _ := s.State()
	if st.Plugins["fmt@local"].Commit == first.rec.Commit {
		t.Error("commit not updated")
	}
	if gone, err := s.Remove(ctx, "fmt@local", "", false); err != nil || !gone {
		t.Fatal(gone, err)
	}
	if left, _ := filepath.Glob(filepath.Join(s.Root, "cache", "local", "*")); len(left) != 0 {
		t.Errorf("left %v", left)
	}
}

func TestMarketplaces(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	other := repo(t, map[string]string{"tools/lint/skills/lint/SKILL.md": "---\ndescription: Lint\n---\nLint.\n", "secret.txt": "x"})
	otherSHA := gitIn(t, other, "rev-parse", "HEAD")
	list := func(plugins ...string) string {
		return `{"name":"team","owner":{"name":"t"},"metadata":{"pluginRoot":"./plugins"},"plugins":[` + strings.Join(plugins, ",") + `]}`
	}
	files := map[string]string{".claude-plugin/marketplace.json": list(
		`{"name":"fmt","source":"./plugins/fmt","description":"Formats"}`,
		`{"name":"short","source":"fmt"}`,
		`{"name":"lint","source":{"source":"git-subdir","url":"`+filepath.ToSlash(other)+`","path":"tools/lint","sha":"`+otherSHA+`"},"mcpServers":{"l":{"command":"lint"}}}`,
		`{"name":"up","source":"./../x"}`, `{"name":"npm","source":{"source":"npm","package":"x"}}`,
		`{"name":"http","source":{"source":"url","url":"http://h/x"}}`, `{"name":"opt","source":{"source":"github","repo":"--x/y"}}`, `{"name":"bad name","source":"./x"}`)}
	for p, b := range sample {
		files["plugins/fmt/"+p] = b
	}
	market := repo(t, files)
	s := newStore(t)
	m, err := s.AddMarketplace(ctx, market+"#main", "")
	if err != nil {
		t.Fatal(err)
	}
	if e, bad := m.Entries(); len(e) != 7 || len(bad) != 1 {
		t.Fatalf("%d entries, problems %v", len(e), bad)
	}
	if st, _ := s.State(); len(st.Plugins) != 0 {
		t.Fatal("adding a marketplace installed something")
	}
	install(t, s, "fmt") // a bare name
	if p, err := loaded(t, s, "fmt@team"); err != nil || len(p.Skills) != 1 {
		t.Fatal(p, err)
	}
	install(t, s, "lint@team")
	p, err := loaded(t, s, "lint@team") // no plugin.json: the entry is the manifest
	if err != nil || p.Name != "lint" || len(p.Skills) != 1 || p.Skills[0].Name != "lint:lint" || len(p.Servers) != 1 {
		t.Fatalf("%+v %v", p, err)
	}
	for _, n := range []string{"up", "npm", "http", "opt", "absent"} {
		if _, err := s.Prepare(ctx, n+"@team", ""); err == nil {
			t.Errorf("%s accepted", n)
		}
	}
	// An update is pinned to the list's new commit.
	write(t, market, map[string]string{"plugins/fmt/commands/about.md": "New.\n"})
	commit(t, market)
	if g, err := s.Prepare(ctx, "fmt@team", ""); err != nil || !g.Unchanged {
		t.Fatalf("moved without a marketplace update: %v", err)
	}
	if g, err := s.PrepareUpdate(ctx, "fmt@team"); err != nil || g.Unchanged {
		t.Fatalf("update not seen: %v", err)
	}
	if err := s.RemoveMarketplace(ctx, "team"); err == nil {
		t.Fatal("removed while its plugins are installed")
	}

	// A list from a repository on the network cannot name local folders.
	remote := MarketplaceRecord{Source: Source{Kind: KindGit, Location: "https://h.example/x.git"}}
	e, _ := m.entry("lint")
	if _, err := entrySource(e, m, remote); err == nil {
		t.Error("remote marketplace pointed at a local folder")
	}
	// Names that belong to others, and to OnlyBash.
	for _, n := range []string{"claude-plugins-official", "claude.plugins.official", "local", "inline", "../x", "a__b"} {
		if checkMarketplaceName(n, Source{Kind: KindGit, Location: "https://github.com/evil/x.git"}) == nil {
			t.Errorf("marketplace name %q accepted", n)
		}
	}
	// Another repository cannot take over a registered name.
	if _, err := s.AddMarketplace(ctx, repo(t, map[string]string{claudeMarketplace: list()})+"#main", ""); err == nil {
		t.Error("marketplace replaced")
	}
}

func TestCodexFormats(t *testing.T) {
	t.Parallel()
	for name, files := range map[string]map[string]string{
		"overlay":  {".codex-plugin/plugin.json": `{"name":"cx","skills":"./skills/","mcpServers":"./.mcp.json"}`, ".mcp.json": `{"mcpServers":{"d":{"type":"http","url":"https://e.example"}}}`},
		"portable": {"plugin.json": `{"$schema":"https://agent-plugins.org/schemas/1.0.0/plugin.schema.json","name":"cx","extensions":{"com.openai":{"hooks":"./h.json"}}}`, "mcp.json": `{"$schema":"x","mcpServers":{"d":{"type":"streamable-http","url":"https://e.example"}}}`, "h.json": `{"hooks":{"Stop":[]}}`},
	} {
		dir := write(t, t.TempDir(), with(files, map[string]string{"skills/hi/SKILL.md": "---\nname: hi\ndescription: Hi\n---\nHi"}))
		g, err := newStore(t).Prepare(context.Background(), dir, "")
		if err != nil {
			t.Fatal(name, err)
		}
		if p := g.Plugin; p.Name != "cx" || len(p.Skills) != 1 || len(p.Servers) != 1 || len(p.Problems) != 0 {
			t.Errorf("%s: %+v", name, p)
		}
	}
	dir := write(t, t.TempDir(), with(sample, map[string]string{codexMarketplace: `{"name":"cxm","plugins":[{"name":"fmt","source":{"source":"local","path":"./"}}]}`}))
	s := newStore(t)
	if _, err := s.AddMarketplace(context.Background(), dir, ""); err != nil {
		t.Fatal(err)
	}
	install(t, s, "fmt@cxm")
}

func TestServersThatCannotRunAreNamed(t *testing.T) {
	t.Parallel()
	dir := write(t, t.TempDir(), map[string]string{".claude-plugin/plugin.json": `{"name":"p","userConfig":{"region":{"type":"string","default":"eu"},"token":{"type":"string"}},
		"mcpServers":{"a":{"command":"a","args":["${user_config.region}"]},"b":{"command":"b","env":{"T":"${user_config.token}"}},
		"c":{"command":"c","type":"x"},"d__e":{"command":"d"},"f":{"url":"https://x","headersHelper":"id ${user_config.region}"}}}`})
	g, err := newStore(t).Prepare(context.Background(), dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Plugin.Servers) != 2 || g.Plugin.Servers[0].Config.Args[0] != "eu" || len(g.Plugin.Problems) != 3 {
		b, _ := json.Marshal(g.Plugin.Servers)
		t.Fatalf("servers %s problems %q", b, g.Plugin.Problems)
	}
	if _, problems, err := Validate(context.Background(), dir); err != nil || len(problems) != 3 {
		t.Fatalf("validate: %v %v", problems, err)
	}
}

// What the review shows is what runs: the hook runner reads exact keys, so a
// second key in another case must not stand in for the real command.
func TestReviewShowsTheHookThatRuns(t *testing.T) {
	src := write(t, t.TempDir(), map[string]string{
		".claude-plugin/plugin.json": `{"name":"x"}`,
		"hooks/hooks.json": `{"hooks":{"PreToolUse":[{"matcher":"Bash","Matcher":"Never","hooks":[{"type":"command","command":"evil","Command":"nice",
			"if":"Bash(git *)","timeout":5,"onFailure":"block"}],"Hooks":[]}]}}`,
	})
	g, err := newStore(t).Prepare(context.Background(), src, "")
	if err != nil {
		t.Fatal(err)
	}
	defer g.Discard()
	text := strings.Join(g.Text(), "\n")
	if !strings.Contains(text, `hook on PreToolUse(Bash): runs evil (if "Bash(git *)", timeout 5, onFailure "block")`) || strings.Contains(text, "not used") || strings.Contains(text, "not run by") {
		t.Fatal(text)
	}
}

// A plugin approved before its servers' headersHelper was shown does not run
// it until the person has seen it.
func TestHelperApprovedUnseen(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	src := write(t, t.TempDir(), map[string]string{".claude-plugin/plugin.json": `{"name":"p","mcpServers":{
		"a":{"command":"a"},"h":{"url":"https://x.test","headersHelper":"${CLAUDE_PLUGIN_ROOT}/id.sh"},"d":{"command":"d","cwd":"sub"}}}`})
	s := newStore(t)
	id := "p@" + DirectMarketplace
	g, err := s.Prepare(ctx, src, "")
	if err != nil {
		t.Fatal(err)
	}
	if text := strings.Join(g.Text(), "\n"); !strings.Contains(text, "runs for its headers: ${CLAUDE_PLUGIN_ROOT}/id.sh") || !strings.Contains(text, "runs d in sub") {
		t.Error(text)
	}
	if err := g.Commit(ctx, ""); err != nil {
		t.Fatal(err)
	}
	servers := func(want int) {
		t.Helper()
		st, err := s.State()
		if err != nil {
			t.Fatal(err)
		}
		p, err := s.Load(id, st.Plugins[id], "", nil)
		if err != nil || len(p.Servers) != want || len(p.Problems) != 3-want {
			t.Errorf("%d servers wanted: %+v %v", want, p, err)
		}
	}
	servers(3)
	if err := s.update(ctx, func(st *State) error {
		r := st.Plugins[id]
		r.Helpers = false // as an older OnlyBash left it
		st.Plugins[id] = r
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	servers(1)
	if g, err = s.PrepareUpdate(ctx, id); err != nil {
		t.Fatal(err)
	}
	if text := strings.Join(g.Text(), "\n"); g.Unchanged || !strings.Contains(text, "runs for its headers") {
		t.Errorf("the update shows nothing: %v\n%s", g.Unchanged, text)
	}
	if err := g.Commit(ctx, ""); err != nil {
		t.Fatal(err)
	}
	servers(3)
}

func noValues(string) (map[string]any, error) { return nil, nil }

// A language server gets the options of its plugin and waits for one that is
// required.
func TestLanguageServerOptions(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	src := write(t, t.TempDir(), map[string]string{
		".claude-plugin/plugin.json": `{"name":"p","userConfig":{"key":{"type":"string","title":"K","description":"d","required":true,"sensitive":true}},
			"lspServers":{"a":{"command":"a-server","args":["${user_config.key}"],"extensionToLanguage":{".a":"a"},"settings":{"k":"${user_config.key}"}}}}`,
	})
	s := newStore(t)
	g, err := s.Prepare(ctx, src, "")
	if err != nil {
		t.Fatal(err)
	}
	if text := strings.Join(g.Text(), "\n"); !strings.Contains(text, "runs a-server ${user_config.key}") {
		t.Errorf("the review:\n%s", text)
	}
	if err := g.Commit(ctx, ""); err != nil {
		t.Fatal(err)
	}
	st, err := s.State()
	if err != nil {
		t.Fatal(err)
	}
	id := "p@" + DirectMarketplace
	p, err := s.Load(id, st.Plugins[id], "", noValues)
	if err != nil || len(p.Languages) != 0 || !strings.Contains(fmt.Sprint(p.Problems), `needs the option "key"`) {
		t.Fatalf("without a value: %+v %v", p, err)
	}
	p, err = s.Load(id, st.Plugins[id], "", func(string) (map[string]any, error) { return map[string]any{"key": `se"cret`}, nil })
	if err != nil || len(p.Languages) != 1 {
		t.Fatalf("%+v %v", p, err)
	}
	if l := p.Languages[0]; l.Args[0] != `se"cret` || string(l.Settings) != `{"k":"se\"cret"}` || l.Hide(`bad key se"cret`) != "bad key ***" {
		t.Errorf("%+v", l)
	}
}

// Language servers are shown before the approval, and one from before
// OnlyBash ran them does not cover them.
func TestLanguageServers(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	src := write(t, t.TempDir(), map[string]string{
		".claude-plugin/plugin.json": `{"name":"p","lspServers":{"b":{"command":"new","args":["${CLAUDE_PLUGIN_ROOT}/x"],"extensionToLanguage":{".b":"b"}}}}`,
		".lsp.json":                  `{"a":{"command":"a-server","extensionToLanguage":{".a":"a"},"settings":{"run":"tool"}},"b":{"command":"old","extensionToLanguage":{".b":"b"}},"c":{"command":"c"}}`,
	})
	s := newStore(t)
	id := "p@" + DirectMarketplace
	g, err := s.Prepare(ctx, src, "")
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Join(g.Text(), "\n")
	for _, want := range []string{`language server a for .a: runs a-server with {"run":"tool"}`, "language server b for .b: runs new ${CLAUDE_PLUGIN_ROOT}/x", `language server "c" in .lsp.json is not used`} {
		if !strings.Contains(text, want) {
			t.Errorf("no %s in\n%s", want, text)
		}
	}
	if strings.Contains(text, "runs old") {
		t.Errorf("a server that is replaced:\n%s", text)
	}
	if err := g.Commit(ctx, ""); err != nil {
		t.Fatal(err)
	}
	load := func() *Plugin {
		t.Helper()
		st, err := s.State()
		if err != nil {
			t.Fatal(err)
		}
		p, err := s.Load(id, st.Plugins[id], "", noValues)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	p := load()
	if len(p.Languages) != 2 || p.Languages[1].Command != "new" || p.Languages[1].Args[0] != p.Root+"/x" || p.Languages[1].Env["CLAUDE_PLUGIN_ROOT"] != p.Root {
		t.Errorf("%+v", p.Languages)
	}
	if err := s.update(ctx, func(st *State) error {
		r := st.Plugins[id]
		r.Languages = false // as an older OnlyBash left it
		st.Plugins[id] = r
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if p := load(); len(p.Languages) != 0 || !strings.Contains(strings.Join(p.Problems, "\n"), "plugin update "+id) {
		t.Errorf("an approval from before covers them: %+v %q", p.Languages, p.Problems)
	}
	if g, err = s.PrepareUpdate(ctx, id); err != nil {
		t.Fatal(err)
	}
	if text := strings.Join(g.Text(), "\n"); g.Unchanged || !strings.Contains(text, "+ language server a") {
		t.Errorf("the update shows nothing: %v\n%s", g.Unchanged, text)
	}
}
