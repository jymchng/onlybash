package sandbox

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func posixOnly(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX paths")
	}
}

// tree makes files (content after =) and folders (ending in /) below a new
// folder and returns it, free of symbolic links.
func tree(t *testing.T, entries ...string) string {
	t.Helper()
	posixOnly(t)
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		name, content, _ := strings.Cut(e, "=")
		p := filepath.Join(root, name)
		dir := filepath.Dir(p)
		if strings.HasSuffix(name, "/") {
			dir = p
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if dir != p {
			if err := os.WriteFile(p, []byte(strings.ReplaceAll(content, "ROOT", root)), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	return root
}

func symlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
}

func mustPlan(t *testing.T, c Confinement) *Plan {
	t.Helper()
	p, err := c.Plan()
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func wantAccess(t *testing.T, p *Plan, want map[string]Access) {
	t.Helper()
	for path, a := range want {
		if got := p.Access(path); got != a {
			t.Errorf("%s: access %d, want %d", path, got, a)
		}
	}
}

func write(ws string) Confinement {
	return Confinement{Mode: ModeWorkspaceWrite, Backend: BackendAuto, ProtectGit: ProtectGitHooks, Workspace: ws}
}

// S60-1: the most specific path wins, a tie goes to the stricter rule, and
// the protected parts of a project stay read-only.
func TestPlanPrecedence(t *testing.T) {
	r := tree(t, "ws/.git/HEAD=ref", "ws/.git/config=", "ws/src/gen/", "ws/secret=x", "ws/.onlybash/worktrees/", "cache/", "tmp/", "added/", "home/control.key=k")
	c := write(r + "/ws")
	c.ExtraDirs = []string{r + "/added", r + "/missing"}
	c.TempDirs = []string{r + "/tmp"}
	c.AllowWrite = []string{r + "/cache", r + "/ws/src/gen"}
	c.DenyWrite = []string{r + "/ws/src", r + "/cache"}
	c.DenyRead = []string{r + "/ws/secret"}
	c.Private = []string{r + "/home"}
	c.Secrets = []string{r + "/home/control.key", r + "/home/absent"}
	p := mustPlan(t, c)
	wantAccess(t, p, map[string]Access{
		r + "/ws/a":                       AccessWrite,
		r + "/ws/src/x":                   AccessRead,
		r + "/ws/src/gen/x":               AccessWrite,
		r + "/ws/secret":                  AccessHidden,
		r + "/ws/.git/index":              AccessWrite,
		r + "/ws/.git/config":             AccessRead,
		r + "/ws/.git/hooks/pre-commit":   AccessRead,
		r + "/ws/.onlybash/settings.json": AccessRead,
		r + "/ws/.onlybash/worktrees/a/f": AccessWrite,
		r + "/ws-other/a":                 AccessRead,
		r + "/added/x":                    AccessWrite,
		r + "/tmp/x":                      AccessWrite,
		r + "/cache/x":                    AccessRead, // allowed and denied
		r + "/home/control.key":           AccessHidden,
		"/etc/hosts":                      AccessRead,
	})
	if _, err := os.Stat(r + "/added/.onlybash"); err != nil {
		t.Errorf("a missing .onlybash was not created: %v", err)
	}
	if !contains(p.Pins, r+"/ws/.git") {
		t.Errorf(".git is not pinned: %v", p.Pins)
	}

	c.Mode = ModeReadOnly
	wantAccess(t, mustPlan(t, c), map[string]Access{
		r + "/ws/a": AccessRead, r + "/ws/src/gen/x": AccessRead, r + "/added/x": AccessRead,
		r + "/tmp/x": AccessWrite, r + "/ws/secret": AccessHidden,
	})
}

// In read-only mode a project inside the temporary folder is read-only too,
// also when it is that folder; the rest of the folder stays writable.
func TestPlanReadOnlyProjectInTemp(t *testing.T) {
	r := tree(t, "tmp/deep/ws/", "tmp/added/")
	c := write(r + "/tmp/deep/ws")
	c.Mode, c.TempDirs, c.ExtraDirs = ModeReadOnly, []string{r + "/tmp"}, []string{r + "/tmp/added"}
	p := mustPlan(t, c)
	wantAccess(t, p, map[string]Access{r + "/tmp/deep/ws/a": AccessRead, r + "/tmp/added/a": AccessRead, r + "/tmp/a": AccessWrite})
	if !contains(p.Pins, r+"/tmp/deep") {
		t.Errorf("a command could rename the folder above the project: %v", p.Pins)
	}
	c.Workspace, c.ExtraDirs = r+"/tmp", nil
	wantAccess(t, mustPlan(t, c), map[string]Access{r + "/tmp/a": AccessRead})
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// S60-1: with the home folder as the workspace, OnlyBash's own folder, which
// holds the setting that turns the sandbox on, is not writable.
func TestPlanWorkspaceIsHome(t *testing.T) {
	r := tree(t, "u/.onlybash/daemon/control.key=k", "u/.onlybash/settings.json={}")
	c := write(r + "/u")
	c.Private = []string{r + "/u/.onlybash", r + "/u/data/onlybash"}
	c.Secrets, c.Shown = []string{r + "/u/.onlybash/daemon/control.key"}, []string{"settings.json"}
	p := mustPlan(t, c)
	wantAccess(t, p, map[string]Access{
		r + "/u/x":                            AccessWrite,
		r + "/u/.onlybash/settings.json":      AccessRead,
		r + "/u/.onlybash/daemon/control.key": AccessHidden,
		r + "/u/data/onlybash/x":              AccessRead,
	})
	if !contains(p.Pins, r+"/u/data") {
		t.Errorf("the folder above a protected one could be renamed: %v", p.Pins)
	}
	c.Backend = BackendLandlock
	if _, err := c.Plan(); err == nil {
		t.Error("landlock accepted OnlyBash's folder inside the workspace")
	}
}

// S60-1: symbolic links are resolved, and one that a command could replace
// is refused, because it would decide what the next command may write.
func TestPlanSymlinks(t *testing.T) {
	r := tree(t, "ws/", "real/cache/", "victim/", "keys/id=x")
	symlink(t, r+"/real", r+"/outside-link")
	c := write(r + "/ws")
	c.AllowWrite = []string{r + "/outside-link/cache"}
	wantAccess(t, mustPlan(t, c), map[string]Access{r + "/real/cache/x": AccessWrite, r + "/real/x": AccessRead})

	symlink(t, r+"/victim", r+"/ws/link")
	c.AllowWrite = []string{r + "/ws/link"}
	if _, err := c.Plan(); err == nil || !strings.Contains(err.Error(), "symbolic link") {
		t.Errorf("allowWrite through a replaceable link: %v", err)
	}
	c = write(r + "/ws")
	symlink(t, r+"/keys", r+"/ws/keys")
	c.DenyRead = []string{r + "/ws/keys"}
	if _, err := c.Plan(); err == nil {
		t.Error("denyRead through a replaceable link was accepted")
	}
}

func TestPlanRefusals(t *testing.T) {
	r := tree(t, "ws/", "hidden/ws/", "file=x", "linked/", "gitlink/.git/HEAD=x", "gitlink/.git/config=")
	symlink(t, r+"/victim", r+"/linked/.onlybash")
	symlink(t, r+"/ws", r+"/gitlink/.git/hooks")
	for name, tc := range map[string]struct {
		change func(*Confinement)
		want   string
	}{
		"unknown mode":        {func(c *Confinement) { c.Mode = "full" }, "mode"},
		"whole disk":          {func(c *Confinement) { c.AllowWrite = []string{"/"} }, "whole file system"},
		"missing workspace":   {func(c *Confinement) { c.Workspace = r + "/none" }, "workspace"},
		"workspace is a file": {func(c *Confinement) { c.Workspace = r + "/file" }, "not a folder"},
		"missing denyWrite":   {func(c *Confinement) { c.DenyWrite = []string{r + "/ws/.env"} }, "does not exist"},
		"missing denyRead":    {func(c *Confinement) { c.DenyRead = []string{r + "/ws/.env"} }, "does not exist"},
		"hidden workspace":    {func(c *Confinement) { c.Workspace = r + "/hidden/ws"; c.DenyRead = []string{r + "/hidden"} }, "denyRead"},
		"relative path":       {func(c *Confinement) { c.AllowWrite = []string{"x"} }, "absolute"},
		".onlybash is a link": {func(c *Confinement) { c.Workspace = r + "/linked" }, "symbolic link"},
		"hooks is a link":     {func(c *Confinement) { c.Workspace = r + "/gitlink" }, "symbolic link"},
		"landlock all":        {func(c *Confinement) { c.Backend = BackendLandlock; c.ProtectGit = ProtectGitAll }, "protectGit"},
		"landlock denyWrite":  {func(c *Confinement) { c.Backend = BackendLandlock; c.DenyWrite = []string{r + "/file"} }, "denyWrite"},
		"landlock denyRead":   {func(c *Confinement) { c.Backend = BackendLandlock; c.DenyRead = []string{r + "/file"} }, "denyRead"},
		"landlock network":    {func(c *Confinement) { c.Backend = BackendLandlock; c.Network = true }, "network"},
	} {
		c := write(r + "/ws")
		tc.change(&c)
		if _, err := c.Plan(); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: error %v, want one about %q", name, err, tc.want)
		}
	}
	// Outside writable folders a missing path is no danger.
	c := write(r + "/ws")
	c.DenyRead = []string{r + "/no/.ssh"}
	mustPlan(t, c)
}

// S60-1: a worktree's repository becomes writable, with the same protection,
// only when it points back at the worktree: commands can edit the pointer.
func TestPlanWorktree(t *testing.T) {
	entries := []string{
		"repo/.git/HEAD=x", "repo/.git/objects/", "repo/.git/config=", "repo/.git/hooks/",
		"repo/.git/worktrees/a/gitdir=ROOT/wt/.git\n", "repo/.git/worktrees/a/commondir=../..\n",
		"wt/.git=gitdir: ROOT/repo/.git/worktrees/a\n",
		"other/.git=gitdir: ROOT/repo/.git/worktrees/a\n",
		"sub/.git=gitdir: ROOT/repo/.git/modules/a\n", "repo/.git/modules/a/gitdir=ROOT/sub/.git\n",
	}
	r := tree(t, entries...)
	wantAccess(t, mustPlan(t, write(r+"/wt")), map[string]Access{
		r + "/repo/.git/objects/x":             AccessWrite,
		r + "/repo/.git/config":                AccessRead,
		r + "/repo/.git/hooks/x":               AccessRead,
		r + "/repo/.git/worktrees/a/index":     AccessWrite,
		r + "/repo/.git/worktrees/a/commondir": AccessRead,
		r + "/repo/file":                       AccessRead,
		r + "/wt/.git":                         AccessRead,
	})
	for _, ws := range []string{"/other", "/sub"} {
		if a := mustPlan(t, write(r+ws)).Access(r + "/repo/.git/objects/x"); a != AccessRead {
			t.Errorf("%s: a repository that does not point back is writable", ws)
		}
	}
	c := write(r + "/wt")
	c.ProtectGit = ProtectGitAll
	if a := mustPlan(t, c).Access(r + "/repo/.git/objects/x"); a != AccessRead {
		t.Error("protectGit all left the repository writable")
	}
}

func TestUnenforced(t *testing.T) {
	got := Unenforced(Policy{CPULimit: "2", MemoryLimit: "2g", PidsLimit: 5})
	if len(got) != 4 || got[0].Name != "network" {
		t.Errorf("got %v", got)
	}
	if got := Unenforced(Policy{Network: true}); len(got) != 0 {
		t.Errorf("got %v", got)
	}
}

// allowWrite may name a repository's folder, or one inside or above it. What
// makes Git run commands stays read-only there.
func TestPlanAllowWriteGit(t *testing.T) {
	repo := func(git string) []string {
		return []string{git + "/HEAD=x", git + "/objects/", git + "/refs/", git + "/hooks/", git + "/config=[core]"}
	}
	var entries []string
	for _, git := range []string{"src/repo/.git", "src/repo/.git/modules/lib/deep", "src/bare.git", "src/far/down/.git"} {
		entries = append(entries, repo(git)...)
	}
	r := tree(t, append(entries, "ws/",
		"src/repo/.git/config.worktree=", "src/repo/.git/worktrees/a/commondir=../..", "src/repo/.git/worktrees/a/gitdir=ROOT/src/wt/.git",
		"src/wt/.git=gitdir: ROOT/src/repo/.git/worktrees/a", "src/plain/config=x", "src/plain/hooks/")...)
	git, sub, bare := r+"/src/repo/.git", r+"/src/repo/.git/modules/lib/deep", r+"/src/bare.git"
	repoKept := map[string]Access{
		git + "/index": AccessWrite, git + "/objects/x": AccessWrite, git + "/worktrees/a/index": AccessWrite,
		git + "/hooks/x": AccessRead, git + "/config": AccessRead, git + "/config.worktree": AccessRead,
		git + "/worktrees/a/commondir": AccessRead, git + "/worktrees/a/gitdir": AccessRead,
		sub + "/config": AccessRead, sub + "/hooks/x": AccessRead,
	}
	above := map[string]Access{
		bare + "/hooks/x": AccessRead, bare + "/config": AccessRead, bare + "/refs/x": AccessWrite,
		r + "/src/wt/.git": AccessRead, r + "/src/wt/f": AccessWrite,
		r + "/src/plain/config": AccessWrite, r + "/src/plain/hooks/x": AccessWrite,
		r + "/src/far/down/.git/config": AccessWrite, // the bound: direct subfolders only
	}
	for path, a := range repoKept {
		above[path] = a
	}
	for name, tc := range map[string]struct {
		allow string
		want  map[string]Access
	}{
		"the .git folder":        {git, repoKept},
		"the repository":         {r + "/src/repo", repoKept},
		"above":                  {r + "/src", above},
		"bare":                   {bare, map[string]Access{bare + "/hooks/x": AccessRead, bare + "/config": AccessRead, bare + "/HEAD": AccessWrite}},
		"hooks":                  {git + "/hooks", map[string]Access{git + "/hooks/x": AccessRead}},
		"config":                 {git + "/config", map[string]Access{git + "/config": AccessRead}},
		"objects":                {git + "/objects", map[string]Access{git + "/objects/x": AccessWrite, git + "/index": AccessRead}},
		"all modules":            {git + "/modules", map[string]Access{sub + "/config": AccessRead, sub + "/HEAD": AccessRead}},
		"above a module":         {git + "/modules/lib", map[string]Access{sub + "/config": AccessRead}},
		"a submodule":            {sub, map[string]Access{sub + "/config": AccessRead, sub + "/hooks/x": AccessRead, sub + "/index": AccessWrite, git + "/index": AccessRead}},
		"a submodule's hooks":    {sub + "/hooks", map[string]Access{sub + "/hooks/x": AccessRead}},
		"a worktree's folder":    {git + "/worktrees/a", map[string]Access{git + "/worktrees/a/commondir": AccessRead, git + "/worktrees/a/index": AccessWrite}},
		"a worktree's commondir": {git + "/worktrees/a/commondir", map[string]Access{git + "/worktrees/a/commondir": AccessRead}},
		"a pointer file":         {r + "/src/wt/.git", map[string]Access{r + "/src/wt/.git": AccessRead}},
	} {
		t.Run(name, func(t *testing.T) {
			c := write(r + "/ws")
			c.AllowWrite = []string{tc.allow}
			wantAccess(t, mustPlan(t, c), tc.want)
			if name != "above" && name != "the repository" { // an added folder is a project, not searched for others
				c.AllowWrite, c.ExtraDirs = nil, []string{tc.allow}
				wantAccess(t, mustPlan(t, c), tc.want)
			}
		})
	}

	// A pointer in an allowed folder protects itself and opens nothing.
	c := write(r + "/ws")
	c.AllowWrite = []string{r + "/src/plain"}
	if err := os.WriteFile(r+"/src/plain/.git", []byte("gitdir: "+git+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	wantAccess(t, mustPlan(t, c), map[string]Access{git + "/index": AccessRead, r + "/src/plain/.git": AccessRead})

	c = write(r + "/ws")
	c.ProtectGit, c.AllowWrite = ProtectGitAll, []string{r + "/src", git + "/objects"}
	wantAccess(t, mustPlan(t, c), map[string]Access{git + "/index": AccessRead, git + "/objects/x": AccessRead, bare + "/HEAD": AccessRead, r + "/src/repo/f": AccessWrite})
}

// Parts that lie outside the allowed path need no protection, so links there
// refuse nothing; inside it they do.
func TestPlanAllowWriteGitLinks(t *testing.T) {
	r := tree(t, "ws/", "repo/.git/HEAD=x", "repo/.git/objects/", "repo/.git/refs/", "shared/")
	symlink(t, r+"/shared", r+"/repo/.git/hooks")
	c := write(r + "/ws")
	c.AllowWrite = []string{r + "/repo/.git/objects"}
	wantAccess(t, mustPlan(t, c), map[string]Access{r + "/repo/.git/objects/x": AccessWrite})
	c.AllowWrite = []string{r + "/repo/.git"}
	if _, err := c.Plan(); err == nil || !strings.Contains(err.Error(), "symbolic link") {
		t.Errorf("hooks is a replaceable link: %v", err)
	}
}

func TestReadOnlyRepository(t *testing.T) {
	r := tree(t, "repo/.git/HEAD=x", "repo/.git/objects/", "repo/.git/refs/", "repo/.git/config=", "repo/sub/deep/",
		"repo/.git/worktrees/a/gitdir=ROOT/wt/.git", "wt/.git=gitdir: ROOT/repo/.git/worktrees/a", "wt/sub/",
		"fake/.git=gitdir: ROOT/repo/.git/worktrees/a", "fake/sub/", "none/")
	for _, tc := range []struct {
		ws, want string
		change   func(*Confinement)
	}{
		{"/repo/sub/deep", "/repo", nil},
		{"/wt/sub", "/wt", nil},
		{"/repo", "", nil},
		{"/wt", "", nil},
		{"/fake/sub", "", nil},
		{"/none", "", nil},
		{"/repo/sub", "", func(c *Confinement) { c.Mode = ModeReadOnly }},
		{"/repo/sub", "", func(c *Confinement) { c.ProtectGit = ProtectGitAll }},
		{"/repo/sub", "", func(c *Confinement) { c.AllowWrite = []string{r + "/repo/.git"} }},
	} {
		c := write(r + tc.ws)
		if tc.change != nil {
			tc.change(&c)
		}
		want := tc.want
		if want != "" {
			want = r + want
		}
		if got := c.ReadOnlyRepository(); got != want {
			t.Errorf("%s: %q, want %q", tc.ws, got, want)
		}
	}
}

// The usual places of keys are hidden, but not what of ~/.ssh is public, what
// allowRead names or the folder a command works in.
func TestPlanLogins(t *testing.T) {
	r := tree(t, "ws/", "h/.ssh/id=k", "h/.ssh/id.pub=p", "h/.ssh/known_hosts=n", "h/.ssh/config=c", "h/.ssh/more/x.pub=p",
		"h/.aws/config=c", "h/.aws/credentials=k", "h/.aws/work/", "h/.vault-token=k", "h/.npmrc=k", "h/.config/gcloud/db=k", "h/.config/other=o", "h/.config/x=o")
	h := r + "/h"
	symlink(t, h+"/.ssh/id", h+"/.ssh/link.pub")
	c := write(r + "/ws")
	c.Logins = Logins(h)
	hidden := func(what string, p *Plan, paths ...string) {
		t.Helper()
		for _, path := range paths {
			if p.Access(h+path) != AccessHidden {
				t.Errorf("%s: %s is not hidden", what, path)
			}
		}
	}
	shown := func(what string, p *Plan, paths ...string) {
		t.Helper()
		for _, path := range paths {
			if p.Access(h+path) != AccessRead {
				t.Errorf("%s: %s cannot be read", what, path)
			}
		}
	}
	p := mustPlan(t, c)
	hidden("default", p, "/.ssh", "/.ssh/id", "/.ssh/config", "/.ssh/link.pub", "/.ssh/more/x.pub", "/.aws/config", "/.vault-token", "/.config/gcloud/db")
	shown("default", p, "/.ssh/id.pub", "/.ssh/known_hosts", "/.npmrc", "/.config/other")

	c.AllowRead = []string{h, h + "/.ssh", h + "/.aws/config", h + "/.vault-token", h + "/missing"}
	p = mustPlan(t, c)
	hidden("allowRead", p, "/.aws/credentials", "/.config/gcloud/db") // a folder above does not open it
	shown("allowRead", p, "/.ssh/id", "/.aws/config", "/.vault-token")

	c.DenyRead = []string{h, h + "/.config/other", h + "/.aws/config"}
	c.AllowRead = []string{h + "/.config", h + "/.aws/config"}
	c.Secrets = []string{h + "/.config/gcloud/db"}
	p = mustPlan(t, c)
	hidden("denyRead", p, "/.ssh/id.pub", "/.ssh/known_hosts", "/.npmrc", "/.config/other", "/.config/gcloud/db", "/.aws/config")
	shown("denyRead", p, "/.config/x")
	hidden("made later next to a denied file", p, "/.config/other.new", "/.config/y")

	c = write(h + "/.aws/work")
	c.Logins = Logins(h)
	p = mustPlan(t, c)
	hidden("working in it", p, "/.aws/credentials")
	wantAccess(t, p, map[string]Access{h + "/.aws/work/x": AccessWrite})
	c = write(h + "/.aws")
	c.Logins = Logins(h)
	wantAccess(t, mustPlan(t, c), map[string]Access{h + "/.aws/credentials": AccessWrite, h + "/.ssh/id": AccessHidden})

	// The home folder as the workspace: a link there can be moved.
	c = write(h)
	c.Logins = Logins(h)
	hidden("home", mustPlan(t, c), "/.ssh/id", "/.aws/config")
	symlink(t, r+"/ws", h+"/.azure")
	if _, err := c.Plan(); err == nil || !strings.Contains(err.Error(), "symbolic link") {
		t.Errorf("a link that a command can move: %v", err)
	}
	c = write(r + "/ws")
	c.Logins, c.AllowRead = Logins(h), []string{r + "/ws/l"}
	symlink(t, h+"/.ssh/id", r+"/ws/l")
	if _, err := c.Plan(); err == nil || !strings.Contains(err.Error(), "allowRead") {
		t.Errorf("a command opens what it likes: %v", err)
	}
}
