package memory

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func link(t *testing.T, target, at string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.FromSlash(target), at); err != nil {
		if runtime.GOOS == "windows" {
			t.Skip("symlinks need a privilege")
		}
		t.Fatal(err)
	}
}

// ownLoaded is what a start in dir gets, as "scope text" or "name: problem".
func ownLoaded(t *testing.T, home, dir string, im Imports) (got []string) {
	t.Helper()
	_, dirs := Project(dir)
	im.Dir = dirs[len(dirs)-1]
	for _, l := range Load(t.Context(), Files(filepath.Join(home, ".onlybash"), home, nil, dirs), im) {
		if l.Why != "" {
			got = append(got, filepath.ToSlash(l.File.Name)+": "+l.Problem())
			continue
		}
		got = append(got, l.File.Scope+" "+strings.TrimSpace(l.Text))
	}
	return got
}

// Card #542: the person's own files are read through links that lead
// anywhere, each file once.
func TestOwnInstructionsThroughLinks(t *testing.T) {
	home, other, root := homeDir(t), realDir(t), realDir(t)
	writeFiles(t, home, map[string]string{"AGENTS.md": "at home", "more/linked.md": "in a linked folder", ".claude/rules/plain.md": "plain"})
	writeFiles(t, root, map[string]string{"main.go": ""})
	link(t, filepath.Join(home, "AGENTS.md"), filepath.Join(home, ".claude/CLAUDE.md")) // as on the machine of the report
	link(t, filepath.Join(home, "AGENTS.md"), filepath.Join(home, ".codex/AGENTS.md"))  // the same file
	link(t, filepath.Join(home, "more"), filepath.Join(home, ".claude/rules/folder"))
	link(t, ".", filepath.Join(home, ".claude/rules/self"))
	writeFiles(t, home, map[string]string{"up/a.md": "by way of the folder above", "up/down/x": ""})
	link(t, "../../up/down/..", filepath.Join(home, ".claude/rules/up"))
	check(t, ownLoaded(t, home, root, Imports{}), "User at home", "User in a linked folder", "User plain", "User by way of the folder above")

	if runtime.GOOS == "windows" {
		return // outside the home folder everybody may write there
	}
	writeFiles(t, other, map[string]string{
		"dot/AGENTS.md": "elsewhere @x.md", "dot/x.md": "imported", "rule.md": "a rule elsewhere",
		"go.md": "---\npaths: \"**/*.go\"\n---\n# For Go",
	})
	link(t, filepath.Join(other, "dot/AGENTS.md"), filepath.Join(other, "second"))
	link(t, filepath.Join(other, "second"), filepath.Join(home, ".onlybash/AGENTS.md")) // a link to a link
	link(t, filepath.Join(other, "rule.md"), filepath.Join(home, ".claude/rules/rule.md"))
	link(t, filepath.Join(other, "go.md"), filepath.Join(home, ".claude/rules/go.md"))
	check(t, ownLoaded(t, home, root, Imports{}),
		"User at home", "User in a linked folder", "User plain", "User a rule elsewhere", "User by way of the folder above", "User elsewhere @x.md", "User imported")
	expect(t, indexOf(t, root), filepath.ToSlash(home)+"/.claude/rules/go.md | **/*.go | For Go")
	index := indexOf(t, root)
	scoped := index.For(t.Context(), filepath.Join(root, "main.go"), "")
	if len(scoped) != 1 {
		t.Fatalf("rules for main.go: %+v", scoped)
	}
	if l := Load(t.Context(), []File{scoped[0].File}, Imports{Dir: root}); len(l) != 1 || !strings.Contains(l[0].Text, "For Go") {
		t.Errorf("the rule for main.go: %+v", l)
	}

	// The whole folder of settings is a link.
	if err := os.Rename(filepath.Join(home, ".claude"), filepath.Join(other, "claude")); err != nil {
		t.Fatal(err)
	}
	link(t, filepath.Join(other, "claude"), filepath.Join(home, ".claude"))
	if got := ownLoaded(t, home, root, Imports{}); !slices.Contains(got, "User at home") || !slices.Contains(got, "User plain") {
		t.Errorf("through a linked .claude: %q", got)
	}
}

// A link that a project brings along, or can change, does not lead out of it.
func TestProjectLinksDoNotLeadOut(t *testing.T) {
	const leaves = ": not loaded: a link in a project that leads out of it"
	const today = ": not loaded: a link with a full path, or one that leads out of the folder"
	type links map[string]string
	for name, tc := range map[string]struct {
		links links
		start string
		want  []string
	}{
		"a file of the project": {links{"repo/CLAUDE.md": "/secret.md"}, "repo", []string{"CLAUDE.md" + today}},
		"a rule of the project": {links{"repo/.claude/rules/r.md": "/secret.md"}, "repo", []string{".claude/rules/r.md" + today}},
		// The person's link leads into the project, and a link there out again.
		"on the way, in the project":                 {links{".claude/CLAUDE.md": "/repo/a.md", "repo/a.md": "/secret.md"}, "repo", []string{".claude/CLAUDE.md" + leaves}},
		"on the way, a relative one":                 {links{".claude/CLAUDE.md": "../repo/a.md", "repo/a.md": "../secret.md"}, "repo", []string{".claude/CLAUDE.md" + leaves}},
		"on the way, started below":                  {links{".claude/CLAUDE.md": "/repo/a.md", "repo/a.md": "/secret.md"}, "repo/sub", []string{".claude/CLAUDE.md" + leaves}},
		"on the way, a folder":                       {links{".claude/CLAUDE.md": "/repo/d/secret.md", "repo/d": "/"}, "repo", []string{".claude/CLAUDE.md" + leaves}},
		"on the way, in a folder that is no git one": {links{".claude/CLAUDE.md": "/plain/a.md", "plain/a.md": "/secret.md"}, "plain", []string{".claude/CLAUDE.md" + leaves}},
		"on the way, in another repository":          {links{".claude/CLAUDE.md": "/repo/a.md", "repo/a.md": "/secret.md"}, "plain", []string{".claude/CLAUDE.md" + leaves}},
		"a linked rules folder in a repository":      {links{".claude/rules": "/repo/rules", "repo/rules/a.md": "/secret.md"}, "plain", []string{".claude/rules/a.md" + leaves}},
		"a clone in the folder of settings":          {links{".claude/CLAUDE.md": "plugins/x/a.md", ".claude/plugins/x/a.md": "/secret.md"}, "plain", []string{".claude/CLAUDE.md" + leaves}},
		"and back into the project":                  {links{".claude/CLAUDE.md": "/repo/a.md", "repo/a.md": "/way", "way": "/repo/real.md"}, "plain", []string{"User real"}},
	} {
		t.Run(name, func(t *testing.T) {
			home := homeDir(t)
			writeFiles(t, home, map[string]string{
				"secret.md": "SECRET", "repo/.git/HEAD": "ref: refs/heads/main", "repo/real.md": "real", "repo/sub/x": "", "plain/x": "",
				".claude/plugins/x/.git/HEAD": "ref: refs/heads/main",
			})
			for at, to := range tc.links {
				if strings.HasPrefix(to, "/") {
					to = home + to
				}
				link(t, to, filepath.Join(home, at))
			}
			got := ownLoaded(t, home, filepath.Join(home, tc.start), Imports{Outside: true})
			check(t, got, tc.want...)
			for _, e := range indexOf(t, filepath.Join(home, tc.start)).Entries {
				t.Errorf("in the index: %+v", e)
			}
		})
	}
}

// Where the home folder is the project, or in it, a link in it does not lead
// out of it. Where it is only a repository, its links are the person's.
func TestHomeFolderThatIsTheProject(t *testing.T) {
	top := realDir(t)
	home := filepath.Join(top, "repo", "home")
	writeFiles(t, top, map[string]string{
		"out.md": "OUT", "repo/.git/HEAD": "ref: refs/heads/main", "repo/home/in.md": "in", "repo/home/work/x": "", "work/x": "",
		"rules/r.md": "---\npaths: \"**\"\n---\nOUT",
	})
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	link(t, filepath.Join(top, "out.md"), filepath.Join(home, ".claude/CLAUDE.md"))
	link(t, filepath.Join(top, "rules"), filepath.Join(home, ".claude/rules"))
	link(t, filepath.Join(home, "in.md"), filepath.Join(home, ".codex/AGENTS.md"))
	for _, start := range []string{home, filepath.Join(home, "work")} {
		got := strings.Join(ownLoaded(t, home, start, Imports{Outside: true}), "\n")
		if strings.Contains(got, "OUT") || !strings.Contains(got, ".claude/CLAUDE.md: not loaded") || !strings.Contains(got, ".claude/rules: not loaded") || !strings.Contains(got, "User in") {
			t.Errorf("started in %s:\n%s", start, got)
		}
		if e := indexOf(t, start).Entries; len(e) != 0 {
			t.Errorf("started in %s, in the index: %+v", start, e)
		}
	}
	if runtime.GOOS != "windows" {
		check(t, ownLoaded(t, home, filepath.Join(top, "work"), Imports{}), "User OUT", "User in")
	}
}

func TestOwnLinksThatAreNotLoaded(t *testing.T) {
	home, root := homeDir(t), realDir(t)
	writeFiles(t, home, map[string]string{
		"big.md": strings.Repeat("x", maxFileBytes+1), "folder/x": "", "keys/k.md": "KEY",
	})
	for name, tc := range map[string]struct{ target, want string }{
		"nothing": {"/nowhere.md", "not loaded: a link that leads nowhere"},
		"circle":  {"/.claude/CLAUDE.md", "not loaded: a link that leads in a circle"},
		"folder":  {"/folder", "not loaded: not a regular file"},
		"large":   {"/big.md", "not loaded (200 kB): a link to a file larger than 200 kB"},
		"denied":  {"/keys/k.md", "not loaded: a rule"},
	} {
		at := filepath.Join(home, ".claude/CLAUDE.md")
		_ = os.Remove(at)
		link(t, home+tc.target, at)
		im := Imports{Refuse: func(path string) string {
			if Within(filepath.Join(home, "keys"), path) {
				return "a rule"
			}
			return ""
		}}
		if got := ownLoaded(t, home, root, im); !slices.Equal(got, []string{".claude/CLAUDE.md: " + tc.want}) {
			t.Errorf("%s: %q", name, got)
		}
		if text, _, err := (Imports{Dir: root, Refuse: im.Refuse}).ReadFile(File{Root: home, Name: ".claude/CLAUDE.md", Scope: "User"}); err == nil {
			t.Errorf("%s: read %.20q", name, text)
		}
	}
}

// What a link leads to in the project is the project's word: it imports as
// the project may, and nobody takes it for the person's.
func TestOwnLinkIntoTheProject(t *testing.T) {
	home, root := homeDir(t), realDir(t)
	if runtime.GOOS == "windows" {
		root = filepath.Join(home, "work")
	}
	writeFiles(t, root, map[string]string{"x.md": "x @~/private.md"})
	writeFiles(t, home, map[string]string{"private.md": "PRIVATE", ".codex/AGENTS.md": "mine"})
	link(t, filepath.Join(root, "x.md"), filepath.Join(home, ".claude/CLAUDE.md"))
	check(t, ownLoaded(t, home, root, Imports{}), "User x @~/private.md", "private.md: not loaded: "+ImportOutside, "User mine")
	for name, want := range map[string]bool{".claude/CLAUDE.md": false, ".codex/AGENTS.md": true} {
		if text, own, err := (Imports{Dir: root}).ReadFile(File{Root: home, Name: name, Scope: "User"}); err != nil || text == "" || own != want {
			t.Errorf("%s: %q, own %t, %v", name, text, own, err)
		}
	}
}
