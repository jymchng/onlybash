package server

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/ctlsock"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/sandbox"
)

// shownToCommands is what sandboxed commands see of ~/.onlybash: what the agent
// is pointed to, what the person writes there, and what `onlybash doctor`,
// `config`, `hooks` and `plugin list` read. All else is hidden, also a file
// that a later version adds: keys, other projects' snapshots, the history of
// prompts, the daemon's state. See docs/configuration.md, "Command sandbox".
var shownToCommands = []string{
	"*.md", "*.sh", config.SettingsFile, config.LocalSettingsFile, "settings.example.json", "keybindings.json",
	hooks.StoreFile, config.MCPApprovalsFile, config.FolderTrustFile, "last-version.json", "daemon.lock", "daemon.log",
	"agents", "bin", "ca", "commands", "crashes", "debug", "hooks", "output-styles", "pasted", "projects", "received", "rules", "scripts",
	"sessions", "skills", "tasks", "themes", "workflows", "worktrees",
	"plugins/installed.json", "plugins/marketplaces", "plugins/cache", "plugins/data", "plugins/staging", "plugins/urls",
}

// ConfinedExecutor is the local executor under the sandbox st describes
// (settings "sandbox", PRD-060). policy.Network is the network value in
// force; dataDir is the server's data folder. An error means that commands
// cannot be confined as asked, and then none may run.
func ConfinedExecutor(ctx context.Context, st *config.SandboxSettings, policy sandbox.Policy, extraDirs []string, dataDir string, prober *sandbox.Prober) (*sandbox.Confined, error) {
	home, err := filepath.Abs(config.Home())
	if err != nil {
		return nil, errs.Errorf("sandbox: %w", err)
	}
	if dataDir, err = filepath.Abs(dataDir); err != nil {
		return nil, errs.Errorf("sandbox: %w", err)
	}
	if st.Network.Closed() && policy.Hosts == nil {
		policy.Network = false // hosts cannot be told apart here, so none is open
	}
	if policy.Workspace, err = filepath.Abs(policy.Workspace); err != nil {
		return nil, errs.Errorf("sandbox: %w", err)
	}
	policy.HiddenEnv = st.HiddenVars()
	c := sandbox.Confinement{
		Mode: st.Mode, Backend: st.Backend, ProtectGit: st.ProtectGit,
		Network:   policy.Network,
		Hosts:     policy.Hosts,
		Workspace: policy.Workspace,
		ExtraDirs: extraDirs,
		TempDirs:  []string{"/tmp"},
		Private:   []string{home, dataDir},
		Secrets:   config.KeyFiles(home),
		Shown:     shownToCommands,
	}
	if policy.Inherit || slices.ContainsFunc(policy.AllowedEnv, func(n string) bool { return strings.TrimSpace(n) == "TMPDIR" }) {
		if d := os.Getenv("TMPDIR"); filepath.IsAbs(d) && !holdsHome(d) {
			c.TempDirs = append(c.TempDirs, d)
		}
	}
	for _, l := range []struct {
		from []string
		to   *[]string
	}{
		{st.Filesystem.AllowWrite, &c.AllowWrite},
		{st.Filesystem.DenyWrite, &c.DenyWrite},
		{st.HiddenPaths(), &c.DenyRead},
		{st.Filesystem.AllowRead, &c.AllowRead},
	} {
		for _, p := range l.from {
			abs, err := config.ExpandHome(p)
			if err != nil {
				return nil, errs.Errorf("sandbox: %s: %w", p, err)
			}
			*l.to = append(*l.to, abs)
		}
	}
	for _, p := range st.Filesystem.Closed {
		c.Ask = append(c.Ask, sandbox.AskPath{Path: p.Path, Write: p.Write, Lenient: p.Project, Reason: p.Reason, File: p.File, Session: p.Session})
	}
	if st.HidesLogins() {
		if h, err := os.UserHomeDir(); err == nil {
			c.Logins = sandbox.Logins(h)
		}
	}
	if policy.Network {
		if c.SocketDir, err = ctlsock.EnsureDir(); err != nil {
			return nil, errs.Errorf("sandbox: %w", err)
		}
	}
	return sandbox.NewConfined(ctx, policy, c, prober)
}

// holdsHome reports that the home folder is dir or in it: as a temporary
// folder it would be writable.
func holdsHome(dir string) bool {
	home, err := os.UserHomeDir()
	if err != nil {
		return false
	}
	inside := func(dir, p string) bool {
		rel, err := filepath.Rel(dir, p)
		return err == nil && filepath.IsLocal(rel)
	}
	if inside(dir, home) {
		return true
	}
	realDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return false
	}
	realHome, err := filepath.EvalSymlinks(home)
	return err == nil && inside(realDir, realHome)
}

// SandboxInfo tells a run about the sandbox ex confines its commands with;
// nil when it does not. Settings that cannot be read allow nothing extra.
func SandboxInfo(ex sandbox.Executor, dirs []string, flag ...*config.Settings) *runtime.SandboxInfo {
	c, ok := ex.(*sandbox.Confined)
	if !ok {
		return nil
	}
	want := c.Confinement()
	info := &runtime.SandboxInfo{Mode: want.Mode, Network: want.Network, Hosts: want.Hosts != nil,
		Writable:     append(append([]string{}, want.ExtraDirs...), want.AllowWrite...),
		ReadOnlyRepo: want.ReadOnlyRepository(), LoginsHidden: len(want.Logins) > 0 && want.Backend != sandbox.BackendLandlock}
	for _, p := range want.Ask {
		info.Closed = append(info.Closed, config.ClosedPath{Path: p.Path, Write: p.Write, Project: p.Lenient, Reason: p.Reason, File: p.File, Session: p.Session})
	}
	if st, err := config.SandboxSettingIn(dirs, flag...); err == nil && st.On() {
		info.HostsClosed = st.Network.ClosedBy()
		info.AllowUnsandboxed = st.UnsandboxedAllowed()
		info.Excluded = st.ExcludedCommands
		info.AutoAllow = st.AutoAllowed() && want.Backend != sandbox.BackendLandlock
	}
	return info
}

// sandboxNetwork is the network value for a confined run: the agent's flag,
// or sandboxNetwork as the user or the administrator set it. The server's
// own value may have been read when no sandbox was on and a project's
// settings still counted.
func (e *Executor) sandboxNetwork(agent *core.Agent, flag *config.Settings, on *config.SandboxSettings) bool {
	if flag != nil && flag.SandboxNetwork != nil && !*flag.SandboxNetwork {
		return false
	}
	if agent.Sandbox.Network {
		return true
	}
	asked := config.Settings{}
	if flag != nil {
		asked = *flag
	}
	asked.Sandbox = on // also when it was chosen for another folder than this process is in
	st, err := config.LoadSettings(&asked)
	return err == nil && e.srv.Config.SandboxNet && st.SandboxNetworkOn()
}

// taskExtraDirs are the folders a task may use besides its own: the
// settings' permissions.additionalDirectories (with --bare the managed ones)
// and Claude Code's --add-dir (absolute paths, one per line in the metadata
// add_dirs).
func taskExtraDirs(task *core.Task, p *config.PermissionSettings) []string {
	var dirs []string
	add := func(d string) {
		if filepath.IsAbs(d) {
			dirs = append(dirs, filepath.Clean(d))
		}
	}
	home, _ := os.UserHomeDir()
	for _, d := range p.AdditionalDirectories {
		if rest, ok := strings.CutPrefix(d, "~/"); ok && home != "" {
			d = filepath.Join(home, rest)
		}
		add(d)
	}
	for _, d := range strings.Split(task.Metadata["add_dirs"], "\n") {
		add(strings.TrimSpace(d))
	}
	return dirs
}
