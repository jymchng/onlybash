package skills

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Card #403: the fields that Claude Code's skills use.
func TestSkillFields(t *testing.T) {
	t.Parallel()
	sk, _, _, err := parse("---\ndescription: Deploys.\nwhen_to_use: |\n  When asked to\n  ship\narguments: [issue, branch-name]\nmodel: haiku\neffort: High\n" +
		"paths:\n  - \"src/**/*.{ts,tsx}\"\n  - go.mod\nmetadata:\n  paths: x\n  team: a\ncontext: fork\nwhen-to-use: typo\n---\nbody")
	if err != nil {
		t.Fatal(err)
	}
	sk.Name = "deploy"
	if got, want := sk.ListingLine(), "- deploy: Deploys. When asked to ship [for files: src/**/*.{ts,tsx}, go.mod]\n"; got != want {
		t.Errorf("%q\nwant\n%q", got, want)
	}
	if sk.Model != "haiku" || sk.Effort != "high" || !slices.Equal(sk.Arguments, []string{"issue", "branch-name"}) {
		t.Errorf("%+v", sk)
	}
	if !slices.Equal(sk.Unused, []string{"metadata", "when-to-use"}) {
		t.Errorf("unused: %q", sk.Unused)
	}

	long := strings.Repeat("d", 1000)
	sk, _, _, _ = parse("---\ndescription: " + long + "\nwhen_to_use: " + long + "\nmodel: inherit\neffort: extreme\narguments: a b\n---\n")
	if n := len(sk.Description + sk.WhenToUse); n != MaxListed || sk.Model != "" || sk.Effort != "" || len(sk.Arguments) != 2 {
		t.Errorf("%d %q %q %q", n, sk.Model, sk.Effort, sk.Arguments)
	}
	if !slices.Equal(sk.Unused, []string{"effort: extreme"}) {
		t.Errorf("unused: %q", sk.Unused)
	}
}

func TestForkFields(t *testing.T) {
	t.Parallel()
	for head, want := range map[string]Skill{
		"context: fork": {Fork: true},
		"context: Fork\nagent: explorer\nbackground: false": {Fork: true, Agent: "explorer", Wait: true},
		"context: fork\nbackground: true":                   {Fork: true},
		"context: fork\nbackground: maybe":                  {Fork: true, Unused: []string{"background: maybe"}},
		"agent: explorer\nbackground: false":                {Unused: []string{"agent: explorer", "background: false"}},
		"context: inline":                                   {Unused: []string{"context: inline"}},
	} {
		sk, _, _, err := parse("---\n" + head + "\n---\nbody")
		if err != nil || sk.Fork != want.Fork || sk.Agent != want.Agent || sk.Wait != want.Wait || !slices.Equal(sk.Unused, want.Unused) {
			t.Errorf("%q: %+v %v", head, sk, err)
		}
	}
}

func TestNamedArguments(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ body, args, want string }{
		"in order":                      {"Fix $issue on $branch.", "42 main", "Fix 42 on main."},
		"with the others":               {"$0 $issue $ARGUMENTS", "42 main", "42 42 42 main"},
		"none for it":                   {"Fix $issue on [$branch]", "42", "Fix 42 on []"},
		"no argument at all":            {"Fix [$issue]", "", "Fix []"},
		"the longest name":              {"$issue-id $issue_x $issues $issue.", "42 main 7", "7 $issue_x $issues 42."},
		"escaped":                       {`\$issue \\$issue \$other`, "42", `$issue \\42 \$other`},
		"not declared":                  {"$other", "42", "$other\n\nARGUMENTS: 42"},
		"an argument is not read again": {"$issue", "$branch x", "$branch"},
	} {
		sk := Skill{Arguments: []string{"issue", "branch", "issue-id"}, source: pluginSource{inline: &c.body}}
		parts, err := sk.Parts(c.args)
		if err != nil {
			t.Fatal(err)
		}
		got := ""
		for _, p := range parts {
			got += p.Text
		}
		if got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
	body := "!`printf %s $issue`"
	parts, _ := Skill{Arguments: []string{"issue"}, source: pluginSource{inline: &body}}.Parts("1;touch")
	if parts[1].Command != "printf %s '1;touch'" || !parts[1].HasArgs {
		t.Errorf("%+v", parts[1])
	}
}

// The folder of a skill is one word in a command, and allowed-tools has it in
// the same way.
func TestSkillFolderInCommands(t *testing.T) {
	t.Parallel()
	for _, folder := range []string{"plain", "a b", "it's $(x)"} {
		dir := filepath.Join(t.TempDir(), folder)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Skip(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "x.sh"), []byte("printf '%s|' \"$@\""), 0o644); err != nil {
			t.Fatal(err)
		}
		front := "---\ndescription: d\nallowed-tools: Bash(sh ${CLAUDE_SKILL_DIR}/x.sh *) Bash(sh \"${CLAUDE_SKILL_DIR}/x.sh\" *) Read\n---\n"
		if err := os.WriteFile(filepath.Join(dir, FileName), []byte(front+"!`sh ${CLAUDE_SKILL_DIR}/x.sh ${CLAUDE_EFFORT} $0`\n!`sh \"${CLAUDE_SKILL_DIR}/x.sh\" ${CLAUDE_EFFORT} $0`\n${CLAUDE_SKILL_DIR}"), 0o644); err != nil {
			t.Fatal(err)
		}
		sk, _ := readSkill(filepath.Join(dir, FileName), "")
		sk.Dir = dir
		vars := []string{"${CLAUDE_EFFORT}", "high"}
		parts, err := sk.Parts("1", vars...)
		if err != nil {
			t.Fatal(err)
		}
		rules := sk.Rules(vars...)
		if len(rules) != 3 || rules[2] != "Read" || parts[len(parts)-1].Text != "\n"+filepath.ToSlash(dir) {
			t.Fatalf("%q %+v", rules, parts)
		}
		n := 0
		for _, p := range parts {
			if p.Command == "" {
				continue
			}
			if p.Err != nil {
				t.Fatal(p.Err)
			}
			if want := strings.TrimSuffix(strings.TrimPrefix(rules[n], "Bash("), "*)") + "high 1"; p.Command != want {
				t.Errorf("%q is not covered by %q", p.Command, rules[n])
			}
			n++
			if sh, err := exec.LookPath("sh"); err == nil {
				if out, err := exec.Command(sh, "-c", p.Command).CombinedOutput(); err != nil || string(out) != "high|1|" {
					t.Errorf("%q: %q %v", p.Command, out, err)
				}
			}
		}
	}

	// A * in a folder's name, or an argument's placeholder, widens no rule.
	sk := Skill{Dir: "/x/*", AllowedTools: []string{"Bash(${CLAUDE_SKILL_DIR}/x.sh)", "Bash(echo $ARGUMENTS $0)", "Bash(cat ${CLAUDE_PROJECT_DIR}/a *)"}}
	if got := sk.Rules("${CLAUDE_PROJECT_DIR}", "/p"); !slices.Equal(got, []string{"Bash(echo $ARGUMENTS $0)", "Bash(cat /p/a *)"}) {
		t.Errorf("%q", got)
	}
}
