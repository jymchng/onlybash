package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/agentdefs"
	"github.com/jymchng/onlybash/internal/skills"
)

// Card #466: what is beside the managed settings goes first, and only while
// the file and the folders it is in are the administrator's.
func TestManagedFiles(t *testing.T) {
	top := t.TempDir()
	home, admin := filepath.Join(top, "home"), filepath.Join(top, "etc")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("ONLYBASH_HOME", filepath.Join(home, ".onlybash"))
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(admin, "managed-settings.json"))
	write := func(name, text string) string {
		p := filepath.Join(top, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	doc := func(what string) string { return "---\ndescription: " + what + "\n---\nx" }
	write("home/.claude/skills/deploy/SKILL.md", doc("mine"))
	write("home/.claude/commands/tag.md", doc("mine"))
	write("home/.claude/agents/rev.md", strings.Replace(doc("mine"), "---\n", "---\nname: rev\n", 1))
	write("etc/.claude/skills/deploy/SKILL.md", doc("theirs"))
	write("etc/.claude/commands/tag.md", doc("theirs"))
	agent := write("etc/.onlybash/agents/rev.md", strings.Replace(doc("theirs"), "---\n", "---\nname: rev\n", 1))
	look := func() (got []string, problems string) {
		found, bad := skills.Discover(SkillRoots(""))
		for _, s := range found {
			got = append(got, s.Name+" "+s.Description+" "+string(s.Scope))
		}
		for _, err := range bad {
			problems += err.Error() + "\n"
		}
		set := agentdefs.Discover(AgentRoots(""))
		for _, d := range set.Definitions {
			got = append(got, d.Name+" "+d.Description+" "+string(d.Scope))
		}
		for _, p := range set.Problems {
			problems += p.String() + "\n"
		}
		return got, problems
	}
	const mine = "deploy mine user, tag mine user, rev mine user"

	// The files are the person's who runs the test: not the administrator's.
	if os.Getuid() != 0 {
		if got, problems := look(); strings.Join(got, ", ") != mine || strings.Count(problems, "does not belong to the administrator") != 3 {
			t.Errorf("%q\n%s", got, problems)
		}
	}
	not := ""
	was := ownedByAdmin
	defer func() { ownedByAdmin = was }()
	ownedByAdmin = func(p string) bool { return not == "" || filepath.Base(p) != not }
	if got, problems := look(); strings.Join(got, ", ") != "deploy theirs managed, tag theirs managed, rev theirs managed" || problems != "" {
		t.Errorf("%q\n%s", got, problems)
	}
	for _, not = range []string{"etc", ".claude", "skills", "deploy", "SKILL.md"} {
		if got, problems := look(); len(got) == 0 || got[0] != "deploy mine user" || !strings.Contains(problems, "administrator") {
			t.Errorf("%s is somebody else's: %q\n%s", not, got, problems)
		}
	}
	not = ""

	// A link out of the folder leads to a file that others may change.
	if err := os.Remove(agent); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(home, ".claude", "agents", "rev.md"), agent); err != nil {
		t.Skip(err)
	}
	if got, problems := look(); got[len(got)-1] != "rev mine user" || !strings.Contains(problems, "a link out of the administrator's folder") {
		t.Errorf("a link: %q\n%s", got, problems)
	}
}

func TestAdminOwns(t *testing.T) {
	if runtime.GOOS == "windows" {
		if !adminOwns(os.Getenv("SystemRoot")) {
			t.Error("the folder of Windows is not the system's")
		}
		return // the CI's user is an administrator, whose files may be the group's
	}
	mine := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(mine, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if adminOwns(mine) != (os.Getuid() == 0) || adminOwns(mine+"x") || !adminOwns("/etc") || adminOwns(os.TempDir()) && os.TempDir() == "/tmp" {
		t.Error(adminOwns(mine), adminOwns("/etc"))
	}
}
