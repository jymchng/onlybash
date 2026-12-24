package runtime

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/memory"
)

// The rules a CLAUDE.md imports are in the prompt, its comments are not, and
// the prompt stays the same while no file changes.
func TestImportsReachThePrompt(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for name, text := range map[string]string{
		"AGENTS.md": "agents rule", "rules.md": "imported rule",
		"CLAUDE.md": "@AGENTS.md\n@rules.md\n<!-- for people -->\nlast rule",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cfg := Config{MemoryFiles: []memory.File{{Root: dir, Name: "AGENTS.md", Scope: "Project"}, {Root: dir, Name: "CLAUDE.md", Scope: "Project"}}}
	cfg.MemoryImports.Dir, _ = filepath.EvalSymlinks(dir)
	got := promptOf(t, cfg)
	at := strings.Index(got, "\n### Project instructions")
	if at < 0 {
		t.Fatal(got)
	}
	got = got[at:]
	last, imported := strings.Index(got, "last rule"), strings.Index(got, "imported rule")
	if last < 0 || imported < last || strings.Contains(got, "for people") || strings.Count(got, "agents rule") != 1 {
		t.Fatalf("instructions:\n%s", got)
	}
	if again := promptOf(t, cfg); !strings.HasSuffix(again, got) {
		t.Fatalf("changed without a change:\n%s", again)
	}
}

// Read rules cover an import by its name and by the file it leads to, also
// where the project or home folder is itself behind a link.
func TestReadRulesCoverImports(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{"home/keys", "proj/private"} {
		if err := os.MkdirAll(filepath.Join(base, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for name, text := range map[string]string{
		"home/keys/id.md": "KEY", "proj/private/p.md": "PRIVATE", "proj/ask.md": "ASK", "proj/ok.md": "fine",
		"proj/CLAUDE.md": "@link.md @inner.md @private/p.md @ask.md @ok.md",
	} {
		if err := os.WriteFile(filepath.Join(base, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for link, to := range map[string]string{
		"proj/link.md": "home/keys/id.md", "proj/inner.md": "proj/private/p.md", "h": "home", "p": "proj",
	} {
		if err := os.Symlink(filepath.Join(base, to), filepath.Join(base, link)); err != nil {
			t.Skip(err)
		}
	}
	t.Setenv("HOME", filepath.Join(base, "h"))
	t.Setenv("USERPROFILE", filepath.Join(base, "h"))
	cfg := &Config{
		Workspace:     filepath.Join(base, "p"),
		MemoryFiles:   []memory.File{{Root: filepath.Join(base, "proj"), Name: "CLAUDE.md", Scope: "Project"}},
		MemoryImports: memory.Imports{Dir: filepath.Join(base, "proj"), Outside: true},
		Rules:         &PermissionRules{Deny: []string{"Read(~/keys/**)", "Read(./private/**)"}, Ask: []string{"Read(ask.md)"}},
	}
	files := loadInstructions(t.Context(), cfg)
	text := memoryInstructions(files, 10_000)
	if strings.Contains(text, "KEY") || strings.Contains(text, "PRIVATE") || strings.Contains(text, "ASK") || !strings.Contains(text, "fine") {
		t.Fatalf("loaded:\n%s", text)
	}
	why := map[string]string{}
	for _, f := range files {
		why[f.Named] = f.Why
	}
	if !strings.Contains(why["link.md"], `denied by the rule "Read(~/keys/**)"`) || !strings.Contains(why["inner.md"], "denied") || !strings.Contains(why["ask.md"], "asks") {
		t.Errorf("reasons %q", why)
	}
}

func TestImportWithoutRoomIsReported(t *testing.T) {
	t.Parallel()
	big := strings.Repeat("x", 500)
	files := []memory.Loaded{
		{File: memory.File{Root: "/p", Name: "CLAUDE.md", Scope: "Project"}, Text: big},
		{File: memory.File{Root: "/p", Name: "a.md", Scope: "Project"}, From: "/p/CLAUDE.md", Text: big},
		{File: memory.File{Root: "/p", Name: "b.md", Scope: "Project"}, From: "/p/CLAUDE.md", Text: big},
	}
	text := memoryInstructions(files, 800)
	if len(text) > 800 || !strings.Contains(text, "a.md") || strings.Contains(text, "b.md") || files[1].Why != "" || files[2].Why != NoRoom {
		t.Errorf("%d bytes, %q\n%s", len(text), files[2].Why, text)
	}
}

// Card #279: a long file reaches the model whole, and the person is told what
// does not.
func TestLongInstructionsReachTheModel(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write := func(name string, n int, last string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(strings.Repeat("a rule of the house\n", n/20)+last), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	files := []memory.File{{Root: dir, Name: "AGENTS.md", Scope: "Project"}, {Root: dir, Name: "CLAUDE.md", Scope: "Project"}}
	run := func(compactAt int) (string, map[string]string) {
		t.Helper()
		said := map[string]string{}
		var mu sync.Mutex
		prompt := promptOf(t, Config{MemoryFiles: files, AutoCompactTokens: compactAt, Events: func(ev core.Event) {
			if ev.Type != "instructions.cut" {
				return
			}
			mu.Lock()
			defer mu.Unlock()
			for _, f := range ev.Data["files"].([]map[string]any) {
				why, _ := f["not_loaded"].(string)
				loaded, _ := f["loaded_bytes"].(int)
				said[filepath.Base(f["path"].(string))] = memory.CutText(f["bytes"].(int64), int64(loaded), why)
			}
		}})
		return prompt, said
	}
	write("AGENTS.md", 39_000, "LAST OF AGENTS")
	write("CLAUDE.md", 39_000, "LAST OF CLAUDE")
	if got, said := run(400_000); !strings.Contains(got, "LAST OF AGENTS") || !strings.Contains(got, "LAST OF CLAUDE") || strings.Contains(got, "truncated") || len(said) != 0 {
		t.Fatalf("two files of 39 kB: %d bytes of prompt, said %v", len(got), said)
	}
	// A person with a small window set it: the more specific file stays.
	got, said := run(60_000)
	if !strings.Contains(got, "LAST OF CLAUDE") || strings.Contains(got, "LAST OF AGENTS") || said["AGENTS.md"] != "only the first 21 kB of 39 kB loaded" || len(said) != 1 {
		t.Fatalf("small window: said %v", said)
	}
	write("CLAUDE.md", 300_000, "LAST OF CLAUDE")
	_, said = run(400_000)
	if said["CLAUDE.md"] != "only the first 161 kB of 300 kB loaded" || len(said) != 1 {
		t.Fatalf("a huge file leaves the others whole: said %v", said)
	}
}
