package runtime

import (
	"context"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/model"
)

// ruleCase is one row of the table of rule forms (card #150). cc is what
// https://code.claude.com/docs/en/permissions.md says, read 2026-12-23; here
// is what OnlyBash does. The rows where they differ are the known limits.
type ruleCase struct {
	list, rule, tool, detail string
	cc, here                 bool
}

// "offered" as the tool asks whether the tool named in detail is taken away.
const offered = "offered"

var ruleTable = []ruleCase{
	// Tool names.
	{"deny", "*", "bash", "ls", true, true},
	{"deny", "*", "web_fetch", "https://a.test/", true, true},
	{"deny", "*", "mcp__gh__get", "{}", true, true},
	{"deny", "*", offered, "bash", true, true},
	{"deny", "*", offered, "task", true, true},
	{"ask", "*", "bash", "ls", true, true},
	{"ask", "*", unsandboxedAction, "ls", true, true},
	{"allow", "*", "bash", "make", false, false},
	{"allow", "B*", "bash", "make", false, false},
	{"deny", "Web*", "web_fetch", "https://a.test/", true, true},
	{"deny", "Web*", offered, "web_search", true, true},
	{"deny", "Web*", "bash", "ls", false, false},
	{"deny", "*Fetch", offered, "web_fetch", true, true},
	{"deny", "eb*", "web_fetch", "https://a.test/", false, false}, // the whole name
	{"deny", "mcp__*", "mcp__gh__get", "{}", true, true},
	{"deny", "mcp__*", "bash", "ls", false, false},
	{"deny", "mcp__*", offered, "mcp__gh__get", true, true},
	{"deny", "mcp__gh", offered, "mcp__gh__get", true, true},
	{"deny", "mcp__gh__*", offered, "mcp__gh__get", true, true},
	{"deny", "mcp__gh__g*", "mcp__gh__get", "{}", true, true},
	{"deny", "mcp__*__get", "mcp__gh__get", "{}", true, true},
	{"deny", "mcp__reports__v2", "mcp__reports__v2__get", "{}", true, true},
	{"ask", "mcp__*", "mcp__gh__get", "{}", true, true},
	{"allow", "mcp__*", "mcp__gh__get", "{}", false, false},
	{"allow", "mcp__g*", "mcp__gh__get", "{}", false, false},
	{"allow", "mcp__*__get", "mcp__gh__get", "{}", false, false},
	{"allow", "mcp__gh", "mcp__gh__get", "{}", true, true},
	{"allow", "mcp__gh__*", "mcp__gh__get", "{}", true, true},
	{"allow", "mcp__gh__g*", "mcp__gh__get", "{}", true, true},
	{"allow", "mcp__gh__get(repo:x)", "mcp__gh__get", `{"repo":"y"}`, false, false},
	{"deny", "mcp__gh__get(repo:x)", "mcp__gh__get", `{"repo":"x"}`, true, true},
	{"deny", "mcp__gh__get(repo:x)", "mcp__gh__get", `{"repo":"y"}`, false, true}, // the parameter is not read: every call
	{"deny", "Bash", offered, "bash", true, true},
	{"deny", "Bash(*)", offered, "bash", true, true},
	{"deny", "Bash(*)", "bash", "ls", true, true},
	{"deny", "Agent", offered, "task", true, true},
	{"deny", "BashOutput", offered, "shell_output", true, true},
	{"deny", "Bash(run_in_background:true)", "bash", "ls", true, false}, // about the whole call: TestRulesAboutACall

	// Bash.
	{"deny", "Bash(rm *)", "bash", "rm -rf x", true, true},
	{"deny", "Bash(rm *)", "bash", "rm", true, true},
	{"deny", "Bash(rm*)", "bash", "rmdir x", true, true},
	{"deny", "Bash(rm *)", "bash", "rmdir x", false, false},
	{"deny", "Bash(rm *)", "bash", "ls && rm x", true, true},
	{"deny", "Bash(rm *)", "bash", "(rm x)", true, true},
	{"deny", "Bash(rm *)", "bash", `echo "$(rm x)"`, true, true},
	{"deny", "Bash(rm *)", "bash", "echo `rm x`", true, true},
	{"deny", "Bash(rm *)", "bash", "for f in a b; do rm $f; done", true, true},
	{"deny", "Bash(rm *)", "bash", "if true; then rm x; fi", true, true},
	{"deny", "Bash(rm *)", "bash", "timeout 30 rm x", true, true},
	{"deny", "Bash(rm *)", "bash", "timeout -s KILL 30 nice -n 5 nohup rm x", true, true},
	{"deny", "Bash(rm *)", "bash", "FOO=bar rm x", true, true},
	{"deny", "Bash(rm *)", "bash", "ls | xargs rm x", true, true},
	{"deny", "Bash(rm *)", "bash", "command -v rm x", false, false},
	{"deny", "Bash(rm *)", "bash", "/bin/rm x", false, false},
	{"deny", "Bash(rm *)", "bash", "bash -c 'rm x'", false, true}, // Claude Code does not look into scripts
	{"ask", "Bash(git clean *)", "bash", `echo "$(git clean -f)"`, true, true},
	{"allow", "Bash(rm *)", "bash", "rm", true, false},
	{"allow", "Bash(rm *)", "bash", "timeout 30 rm x", true, false},
	{"allow", "Bash(rm *)", "bash", "(rm x)", true, false},

	// Read and Edit, for the tools.
	{"deny", "Read(./.env)", "view_image", ".env", true, true},
	{"deny", "Read(./.env)", "view_image", "alias", true, true},
	{"ask", "Read(./.env)", "view_image", "alias", true, true},
	{"deny", "Read(./secrets/**)", "view_image", "linkdir/key", true, true},
	{"deny", "Edit(./secrets/**)", "write", "linkdir/new", true, true},
	{"deny", "Read(./linkdir/**)", "view_image", "secrets/key", true, true}, // a rule written through a link
	{"allow", "Edit(./alias)", "edit", "alias", false, false},

	// Read and Edit, for bash.
	{"deny", "Read(./.env)", "bash", "cat .env", true, true},
	{"ask", "Read(./.env)", "bash", "cat .env", true, true},
	{"deny", "Read(./.env)", unsandboxedAction, "cat .env", true, true},
	{"allow", "Read(./.env)", "bash", "make < .env", false, false},
	{"deny", "Read", "bash", "cat .env", false, false}, // the tool only
	{"deny", "Read(./.env)", "bash", "cat ./sub/../.env", true, true},
	{"deny", "Read(./.env)", "bash", "cat '.env'", true, true},
	{"deny", "Read(./.env)", "bash", `cat .e"n"v`, true, true},
	{"deny", "Read(./.env)", "bash", `cat .e\nv`, true, true},
	{"deny", "Read(./.env)", "bash", "head -n 3 .env", true, true},
	{"deny", "Read(./.env)", "bash", "tail -5 .env", true, true},
	{"deny", "Read(./.env)", "bash", "sed -n 1,5p .env", true, true},
	{"deny", "Read(./.env)", "bash", "grep KEY .env", true, true},
	{"deny", "Read(./.env)", "bash", "grep .env README", false, false},
	{"deny", "Read(./.env)", "bash", "echo .env", false, false},
	{"deny", "Read(./.env)", "bash", "ls && cat .env | wc -l", true, true},
	{"deny", "Read(./.env)", "bash", "x=$(cat .env)", true, true},
	{"deny", "Read(./.env)", "bash", "timeout 5 cat .env", true, true},
	{"deny", "Read(./.env)", "bash", "sh < .env", true, true},
	{"deny", "Read(./.env)", "bash", "cat alias", true, true},
	{"deny", "Read(secrets/**)", "bash", "cat linkdir/key", true, true},
	{"deny", "Read(secrets/**)", "bash", "grep -r x secrets", true, true},
	{"deny", "Read(./sub/.env)", "bash", "cd sub && cat .env", true, true},
	{"deny", "Read(./.env)", "bash", "cp .env x", true, true},
	{"deny", "Read(./.env)", "bash", "grep -r KEY .", false, false},
	{"deny", "Read(./.env)", "bash", "python3 -c 'open(\".env\")'", false, false},
	{"deny", "Read(./.env)", "bash", "f=.env; cat $f", false, false},
	{"deny", "Read(./.env)", "bash", "sh -c 'cat .env'", false, true},
	{"deny", "Edit(./.env)", "bash", "echo x > .env", true, true},
	{"deny", "Edit(./.env)", "bash", "echo x >> .env", true, true},
	{"deny", "Edit(./.env)", "bash", "echo x >.env", true, true},
	{"deny", "Edit(./.env)", "bash", "make 2> .env", true, true},
	{"deny", "Edit(./.env)", "bash", "make 2>&1", false, false},
	{"deny", "Edit(./.env)", "bash", "make | tee -a .env", true, true},
	{"deny", "Edit(./.env)", "bash", "sed -i s/a/b/ .env", true, true},
	{"deny", "Edit(./.env)", "bash", "sed s/a/b/ .env", false, false},
	{"deny", "Edit(./.env)", "bash", "cat .env", false, false},
	{"deny", "Edit(./.env)", "bash", "rm .env", true, true},
	{"deny", "Edit(./.env)", "bash", "cp x .env", true, true},
	{"deny", "Edit(./.env)", "bash", "echo x > alias", true, true},
	{"deny", "Edit(secrets/**)", "bash", "echo x > linkdir/new", true, true},
	{"ask", "Edit(./.env)", "bash", "echo x > .env", true, true},
	{"allow", "Edit(./x)", "bash", "echo x > x", false, false}, // it covers the target, not the command
	{"deny", "Write(./.env)", "bash", "echo x > .env", false, true},
	{"deny", "Read(./.env)", "bash", "echo x > .env", false, false},

	// WebFetch.
	{"deny", "WebFetch(domain:a.test)", "web_fetch", "https://a.test/x", true, true},
	{"deny", "WebFetch(domain:a.test)", "web_fetch", "https://A.TEST./x", true, true},
	{"deny", "WebFetch(domain:*.a.test)", "web_fetch", "https://b.a.test/", true, true},
	{"deny", "WebFetch(domain:*.a.test)", "web_fetch", "https://a.test/", false, true},
	{"deny", "WebFetch(domain:*)", "web_fetch", "https://a.test/", true, true},
	{"deny", "WebFetch(domain:a.*)", "web_fetch", "https://a.test/", true, true},
	{"deny", "WebFetch(domain:a.*)", "web_fetch", "https://a.evil.test/", false, false},
	{"allow", "WebFetch(domain:*)", "web_fetch", "https://a.test/", true, false},
}

func TestRuleTable(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("needs symbolic links")
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{"secrets", "sub"} {
		if err := os.Mkdir(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{".env", "sub/.env", "secrets/key"} {
		if err := os.WriteFile(filepath.Join(root, f), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for link, to := range map[string]string{"alias": ".env", "linkdir": "secrets"} {
		if err := os.Symlink(to, filepath.Join(root, link)); err != nil {
			t.Fatal(err)
		}
	}
	// The project may be behind a link (on macOS /var is one), and a file may
	// be named by either spelling.
	behind := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(root, behind); err != nil {
		t.Fatal(err)
	}
	for name, at := range map[string][2]string{"plain": {root, root}, "behind a link": {behind, behind}, "files by the real path": {behind, root}, "files by the link": {root, behind}} {
		t.Run(name, func(t *testing.T) { checkRuleTable(t, at[0], at[1]) })
	}
}

// checkRuleTable runs the table in the project root, with the file tools'
// paths below files.
func checkRuleTable(t *testing.T, root, files string) {
	for _, c := range ruleTable {
		r := &PermissionRules{}
		want := ruleDeny
		switch c.list {
		case "deny":
			r.Deny = []string{c.rule}
		case "ask":
			r.Ask, want = []string{c.rule}, ruleAsk
		case "allow":
			r.Allow, want = []string{c.rule}, ruleAllow
		}
		var got bool
		if c.tool == offered {
			got = !offeredTools(t, r)[c.detail]
		} else {
			detail := c.detail
			if strings.Contains("view_image edit write", c.tool) {
				detail = filepath.Join(files, detail)
			}
			d, _ := r.decide(c.tool, detail, root)
			got = d == want
		}
		if got != c.here {
			t.Errorf("%s %s on %s %q: %v, want %v (Claude Code: %v)", c.list, c.rule, c.tool, c.detail, got, c.here, c.cc)
		}
	}
}

func offeredTools(t *testing.T, r *PermissionRules) map[string]bool {
	t.Helper()
	e := NewEngine(Options{})
	e.SetDelegator(fakeDelegator{})
	cfg := &Config{Rules: r, Shells: NewShells(), ExternalTools: []ExternalTool{{Schema: model.ToolSchema{Name: "mcp__gh__get"}}}}
	reg := e.buildTools(cfg, &Workspace{Workspace: t.TempDir()}, NewTranscript(""))
	out := map[string]bool{}
	for _, s := range reg.schemas() {
		out[s.Name] = true
	}
	return out
}

type fakeDelegator struct{}

func (fakeDelegator) Delegate(context.Context, string, string) (string, error) { return "", nil }
