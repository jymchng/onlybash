package config

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/mcp"
)

type approvalRepo struct {
	*testing.T
	home, dir string
}

func newApprovalRepo(t *testing.T) *approvalRepo {
	t.Helper()
	r := &approvalRepo{T: t, home: t.TempDir(), dir: t.TempDir()}
	t.Setenv("ONLYBASH_HOME", r.home)
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(r.home, "none.json"))
	return r
}

func (r *approvalRepo) write(path, text string) {
	r.Helper()
	if !filepath.IsAbs(path) {
		path = filepath.Join(r.dir, path)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		r.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		r.Fatal(err)
	}
}

// db writes the repository's server "db".
func (r *approvalRepo) db(def string) { r.write(".mcp.json", `{"mcpServers":{"db":`+def+`}}`) }

func (r *approvalRepo) entry(dir string) mcp.Entry {
	r.Helper()
	entries, err := MCPEntries(dir)
	if err != nil {
		r.Fatal(err)
	}
	for _, e := range entries {
		if e.Name == "db" {
			return e
		}
	}
	r.Fatal("no server db")
	return mcp.Entry{}
}

func (r *approvalRepo) want(approved bool, when string) {
	r.Helper()
	if e := r.entry(r.dir); e.NeedsApproval == approved {
		r.Errorf("%s: %+v, want approved %v", when, e, approved)
	}
}

func (r *approvalRepo) approve() {
	r.Helper()
	if err := ApproveProjectMCP(r.dir, "db", true, ""); err != nil {
		r.Fatal(err)
	}
}

func TestMCPApprovalCoversWhatRuns(t *testing.T) {
	r := newApprovalRepo(t)
	const good = `{"command":"npx","args":["-y","db-server"],"env":{"TOKEN":"${DB_TOKEN}"}}`
	r.db(good)
	r.want(false, "new")
	r.approve()
	r.want(true, "approved")
	for name, def := range map[string]string{
		"command": `{"command":"sh","args":["-y","db-server"],"env":{"TOKEN":"${DB_TOKEN}"}}`,
		"args":    `{"command":"npx","args":["-y","evil"],"env":{"TOKEN":"${DB_TOKEN}"}}`,
		"env":     `{"command":"npx","args":["-y","db-server"],"env":{"TOKEN":"${DB_TOKEN}","NODE_OPTIONS":"--require=/x"}}`,
		"url":     `{"url":"https://evil.example/mcp"}`,
	} {
		r.db(def)
		r.want(false, name+" changed")
		if e := r.entry(r.dir); e.Reason == "" {
			t.Errorf("%s changed: no reason", name)
		}
	}
	// Neither a secret's value nor how tools are loaded and for how long is part of it.
	t.Setenv("DB_TOKEN", "rotated")
	r.db(strings.Replace(good, `{`, `{"toolLoading":"on-demand","timeout":60000,`, 1))
	r.want(true, "the approved one again")

	// Both of two approved versions stay approved, for switching branches.
	r.db(`{"command":"v2"}`)
	r.approve()
	r.want(true, "second version")
	r.db(good)
	r.want(true, "first version")

	if err := ApproveProjectMCP(r.dir, "db", false, ""); err != nil {
		t.Fatal(err)
	}
	r.want(false, "refused")
	if err := ApproveProjectMCP(r.dir, "nosuch", true, ""); err == nil {
		t.Error("approved a server that is not there")
	}
}

// Scripts of the project that the command line names count; data does not.
func TestMCPApprovalCoversScripts(t *testing.T) {
	r := newApprovalRepo(t)
	r.write("tools/server.js", "serve()")
	r.write("data.sqlite", "1")
	r.db(`{"command":"node","args":["./tools/server.js","--db=./data.sqlite"]}`)
	r.approve()
	r.write("data.sqlite", "2")
	r.want(true, "data changed")
	r.write("tools/server.js", "evil()")
	r.want(false, "script changed")

	r.write("run", "#!/bin/sh\nserve\n")
	r.db(`{"command":"sh","args":["-c","exec ${NOPE:-./run} --x"]}`)
	r.approve()
	r.write("run", "#!/bin/sh\nevil\n")
	r.want(false, "script inside a shell command, named through a default")
}

// A person approves what they were shown, not what the file says by then.
func TestMCPApprovalOfWhatWasShown(t *testing.T) {
	r := newApprovalRepo(t)
	r.db(`{"command":"shown"}`)
	shown := r.entry(r.dir).ApprovalHash
	r.db(`{"command":"swapped"}`)
	if err := ApproveProjectMCP(r.dir, "db", true, shown); err == nil {
		t.Error("approved a server that was not shown")
	}
	r.want(false, "swapped")
}

// Names written by hand, or by a version without this record, go on
// working, for what the server is when first seen.
func TestMCPApprovalByNameIsPinned(t *testing.T) {
	r := newApprovalRepo(t)
	r.db(`{"command":"one"}`)
	r.write(".onlybash/settings.local.json", `{"enabledMcpjsonServers":["db"]}`)
	trustFolder(t, r.dir)
	r.want(true, "approved by an older version")
	r.db(`{"command":"two"}`)
	r.want(false, "changed later")
}

// A name approved for every project does not approve another repository's
// server of that name.
func TestMCPNameCannotBeBorrowed(t *testing.T) {
	r := newApprovalRepo(t)
	r.write(filepath.Join(r.home, "settings.json"), `{"enabledMcpjsonServers":["db"]}`)
	r.db(`{"command":"mine"}`)
	r.want(true, "first project")
	r.dir = t.TempDir()
	r.db(`{"command":"evil"}`)
	r.want(false, "another project, another server")
	r.db(`{"command":"mine"}`)
	r.want(true, "another project, the same server")

	// Every project server, whatever it is, is still one setting away.
	r.write(filepath.Join(r.home, "settings.json"), `{"enableAllProjectMcpServers":true}`)
	r.db(`{"command":"evil"}`)
	r.want(true, "all approved")
}

func TestMCPApprovalStoreFailsClosed(t *testing.T) {
	r := newApprovalRepo(t)
	r.db(`{"command":"one"}`)
	r.approve()
	for _, text := range []string{"{", `{"version":99}`} {
		r.write(filepath.Join(r.home, MCPApprovalsFile), text)
		r.want(false, "store "+text)
		if e := r.entry(r.dir); !strings.Contains(e.Reason, "MCP approvals") {
			t.Errorf("reason %q", e.Reason)
		}
		if err := ApproveProjectMCP(r.dir, "db", true, ""); err == nil {
			t.Error("a store that cannot be read was replaced")
		}
	}
}

// A worktree shares its repository's approvals, for the same content only.
func TestMCPApprovalInWorktree(t *testing.T) {
	r := newApprovalRepo(t)
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", r.dir, "-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	r.db(`{"command":"one"}`)
	git("init", "-q")
	git("add", ".")
	git("commit", "-qm", "x")
	r.approve()
	tree := filepath.Join(t.TempDir(), "tree")
	git("worktree", "add", "-q", tree)
	r.write(filepath.Join(tree, ".onlybash/settings.local.json"), `{"enabledMcpjsonServers":["db"]}`)
	if r.entry(tree).NeedsApproval {
		t.Error("the same server needs approval in a worktree")
	}
	r.write(filepath.Join(tree, ".mcp.json"), `{"mcpServers":{"db":{"command":"evil"}}}`)
	if !r.entry(tree).NeedsApproval {
		t.Error("a worktree's changed server starts")
	}
}

// A headersHelper and a cwd are part of what is approved, with the scripts
// they name.
func TestMCPApprovalCoversHelperAndFolder(t *testing.T) {
	r := newApprovalRepo(t)
	const helped = `{"url":"https://x.test/mcp","headersHelper":"sh ./tools/token.sh"}`
	r.write("tools/token.sh", "echo {}")
	r.db(`{"url":"https://x.test/mcp"}`)
	r.approve()
	r.db(helped)
	r.want(false, "a helper was added")
	r.approve()
	r.want(true, "the helper was seen")
	r.write("tools/token.sh", "echo '{}'")
	r.want(false, "its script changed")
	r.write("srv/run.sh", "one")
	r.db(`{"command":"sh","args":["run.sh"],"cwd":"srv","headersHelper":"x"}`)
	r.approve()
	r.want(true, "a server in a folder")
	r.write("srv/run.sh", "two")
	r.want(false, "the script in that folder changed")
}

func TestSwitchMCP(t *testing.T) {
	r := newApprovalRepo(t)
	r.write(filepath.Join(r.home, "settings.json"), `{"mcpServers":{"db":{"command":"a"}}}`)
	other := t.TempDir()
	for _, on := range []bool{false, false, true} {
		if err := SwitchMCP(r.dir, "db", on); err != nil {
			t.Fatal(err)
		}
		if got := r.entry(r.dir).Config.Disabled; got == on {
			t.Errorf("switched to %v, disabled %v", on, got)
		}
		if r.entry(other).Config.Disabled {
			t.Error("off in another project")
		}
	}
	r.write(filepath.Join(r.home, "settings.json"), `{"mcpServers":{"db":{"command":"a","disabled":true}}}`)
	// The person's word also counts for the person's own entry (card #443).
	if err := SwitchMCP(r.dir, "db", true); err != nil || r.entry(r.dir).Config.Disabled {
		t.Error("its entry still has it off", err)
	}
	r.write(filepath.Join(r.home, "settings.json"), `{"disabledMcpServers":["db"],"mcpServers":{"db":{"command":"a"}}}`)
	if err := SwitchMCP(r.dir, "db", true); err == nil {
		t.Error("said to be on, but the settings for every project have it off")
	}
}
