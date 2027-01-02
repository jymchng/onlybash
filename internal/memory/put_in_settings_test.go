package memory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A repository in a folder of settings imports only from itself without a
// question, and its text is not the person's word, unless the person linked it.
func TestRepositoryInTheSettings(t *testing.T) {
	const head, text = "ref: refs/heads/main", "rule @~/out.md @in.md"
	sub := map[string]string{"c/.git/HEAD": head, "c/n/.git/HEAD": head, "c/n/real.md": text, "c/n/in.md": "in"}
	for name, c := range map[string]struct {
		files map[string]string
		links map[string]string // at → target, in the home folder
		file  string
		whose string
		asked bool
	}{
		"a clone among the rules":      {map[string]string{"c/.git/HEAD": head, "c/r.md": text, "c/in.md": "in"}, nil, ".claude/rules/c/r.md", "project", true},
		"rules are a clone":            {map[string]string{".git/HEAD": head, "r.md": text, "in.md": "in"}, nil, ".claude/rules/r.md", "project", true},
		"without .git":                 {map[string]string{"c/r.md": text, "c/in.md": "in"}, nil, ".claude/rules/c/r.md", "person", false},
		"~/.claude is a repository":    {map[string]string{"../.git/HEAD": head, "c/r.md": text, "c/in.md": "in"}, nil, ".claude/rules/c/r.md", "person", false},
		"a clone in that":              {map[string]string{"../.git/HEAD": head, "c/.git/HEAD": head, "c/r.md": text, "c/in.md": "in"}, nil, ".claude/rules/c/r.md", "project", true},
		"a link of the clone's own":    {map[string]string{"c/.git/HEAD": head, "c/real.md": text, "c/in.md": "in"}, map[string]string{".claude/rules/c/r.md": "real.md"}, ".claude/rules/c/r.md", "project", true},
		"its link into a submodule":    {sub, map[string]string{".claude/rules/c/r.md": "n/real.md"}, ".claude/rules/c/r.md", "project", true},
		"its folder link into that":    {sub, map[string]string{".claude/rules/c/f": "n"}, ".claude/rules/c/f/real.md", "project", true},
		"its link over the person's":   {map[string]string{"c/.git/HEAD": head, "c/real.md": text, "c/in.md": "in"}, map[string]string{"o": ".claude/rules/c", ".claude/rules/c/r.md": "../../../o/real.md"}, ".claude/rules/c/r.md", "project", true},
		"over that into the submodule": {sub, map[string]string{"o": ".claude/rules/c/n", ".claude/rules/c/r.md": "../../../o/real.md"}, ".claude/rules/c/r.md", "project", true},
		"the person's over their own":  {map[string]string{"../../x/.git/HEAD": head, "../../x/a.md": text, "../../x/in.md": "in"}, map[string]string{"o": "x", ".claude/CLAUDE.md": "../o/a.md"}, ".claude/CLAUDE.md", "person", true},
		"linked by the person":         {map[string]string{"../x/.git/HEAD": head, "../x/a.md": text, "../x/in.md": "in"}, map[string]string{".claude/CLAUDE.md": "x/a.md"}, ".claude/CLAUDE.md", "person", true},
	} {
		t.Run(name, func(t *testing.T) {
			home := homeDir(t)
			files := map[string]string{"out.md": "OUT", "plain/x": ""}
			for at, text := range c.files {
				files[filepath.ToSlash(filepath.Join(".claude/rules", at))] = text
			}
			writeFiles(t, home, files)
			for at, target := range c.links {
				link(t, target, filepath.Join(home, at))
			}
			plain := filepath.Join(home, "plain")
			if got := whose(t, home, plain, c.file); got != c.whose {
				t.Errorf("the word of the %s", got)
			}
			got := strings.Join(ownLoaded(t, home, plain, Imports{}), "\n")
			if strings.Contains(got, "out.md: not loaded: "+ImportOutside) != c.asked || strings.Contains(got, "User OUT") == c.asked || !strings.Contains(got, "User in") {
				t.Errorf("%s", got)
			}
			if got := strings.Join(ownLoaded(t, home, plain, Imports{Outside: true}), "\n"); !strings.Contains(got, "User OUT") {
				t.Errorf("after a yes: %s", got)
			}
		})
	}

	// A folder with clones that is linked as a whole.
	home := homeDir(t)
	writeFiles(t, home, map[string]string{"out.md": "OUT", "plain/x": "", "r/c/.git/HEAD": head, "r/c/a.md": text, "r/c/in.md": "in"})
	link(t, "../r", filepath.Join(home, ".claude/rules"))
	if got := whose(t, home, filepath.Join(home, "plain"), ".claude/rules/c/a.md"); got != "project" {
		t.Errorf("in a linked folder: the word of the %s", got)
	}
	_ = os.Remove(filepath.Join(home, ".claude/rules"))
	link(t, "../r/c", filepath.Join(home, ".claude/rules"))
	if got := whose(t, home, filepath.Join(home, "plain"), ".claude/rules/a.md"); got != "person" {
		t.Errorf("the clone itself linked: the word of the %s", got)
	}
}
