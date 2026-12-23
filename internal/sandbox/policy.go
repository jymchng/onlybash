package sandbox

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"syscall"
)

// Sandbox modes, backends and .git protection levels (settings "sandbox").
const (
	ModeOff            = "off"
	ModeReadOnly       = "read-only"
	ModeWorkspaceWrite = "workspace-write"

	BackendAuto     = "auto"
	BackendLandlock = "landlock"

	ProtectGitHooks = "hooks"
	ProtectGitAll   = "all"
)

// Access is what a sandboxed command may do with a path.
type Access int

// From least to most restrictive: two rules for one path keep the stricter.
const (
	AccessWrite Access = iota
	AccessRead
	AccessHidden
)

// Rule gives a path, and everything below it, an access. The most specific
// rule wins; a path without one can be read.
type Rule struct {
	Path   string `json:"path"`
	Access Access `json:"access"`
}

// Confinement is what a run asks of the sandbox, as unresolved paths.
type Confinement struct {
	Mode       string
	Backend    string
	ProtectGit string
	Network    bool

	Workspace  string
	ExtraDirs  []string // --add-dir, permissions.additionalDirectories
	TempDirs   []string // writable in every mode: /tmp, a forwarded $TMPDIR
	AllowWrite []string
	DenyWrite  []string
	DenyRead   []string
	// Private are OnlyBash's own folders: never writable, created when
	// missing. The first also holds the probe's scratch folder.
	Private []string
	// Secrets are files no command may read (keys and tokens).
	Secrets []string
	// SocketDir holds OnlyBash's control sockets, hidden with network on.
	SocketDir string
}

// Plan is a resolved policy: what the helper enforces and the file tools
// check. Every path is absolute and free of symbolic links.
type Plan struct {
	Backend   string `json:"backend"`
	Network   bool   `json:"network"`
	Workspace string `json:"workspace"`
	// Rules are sorted, so a folder comes before what it contains.
	Rules []Rule `json:"rules"`
	// Pins are writable folders between a writable root and a protected
	// path. They are mounted onto themselves so that they cannot be renamed
	// and replaced, which would replace the protected path with them.
	Pins []string `json:"pins"`
	// Siblings are the Git folders of other linked worktrees. One may be
	// removed between planning and mounting; then nothing is left to protect.
	Siblings []string `json:"siblings,omitempty"`

	probeDir string
}

// deviceNodes are the parts of /dev a command may write. The rest of /dev
// stays read-only: a disk must not be a way around the file rules.
var deviceNodes = []string{"/dev/null", "/dev/zero", "/dev/full", "/dev/random", "/dev/urandom", "/dev/tty", "/dev/ptmx", "/dev/pts", "/dev/shm"}

// within reports whether p is dir or below it.
func within(dir, p string) bool {
	return p == dir || dir == "/" || strings.HasPrefix(p, dir+"/")
}

// Access is what the plan allows for a resolved absolute path.
func (p *Plan) Access(path string) Access {
	best, access := -1, AccessRead
	for _, r := range p.Rules {
		if within(r.Path, path) && len(r.Path) > best {
			best, access = len(r.Path), r.Access
		}
	}
	return access
}

// removed reports whether err says that path, part of another worktree's Git
// folder, went away with it.
func (p *Plan) removed(path string, err error) bool {
	return errors.Is(err, fs.ErrNotExist) && slices.ContainsFunc(p.Siblings, func(d string) bool { return within(d, path) })
}

// key identifies the plan for the probe's cache.
func (p *Plan) key() string {
	b, _ := json.Marshal(p)
	return string(b)
}

// planner builds a Plan.
type planner struct {
	c     Confinement
	rules map[string]Access
	roots []string // writable, resolved
	// allowed are the roots the user added to the workspace.
	allowed  []allowedRoot
	siblings []string
}

type allowedRoot struct {
	path  string
	below bool // look for repositories in its direct subfolders too
}

// Plan resolves the paths and works out the rules. It creates the folders
// that must exist to be protected. What cannot be protected is an error.
func (c Confinement) Plan() (*Plan, error) {
	b := &planner{c: c, rules: map[string]Access{}}
	projects, err := b.addRoots()
	if err != nil {
		return nil, err
	}
	for _, r := range projects {
		if err := b.protect(r.path, r.create); err != nil {
			return nil, err
		}
	}
	for _, r := range b.allowed {
		if err := b.protectRepositories(r.path, r.below); err != nil {
			return nil, err
		}
	}
	if err := b.addDenied(); err != nil {
		return nil, err
	}
	p := &Plan{Backend: c.Backend, Network: c.Network, Siblings: b.siblings}
	if p.Workspace, _, _, err = realPath(c.Workspace); err != nil {
		return nil, err
	}
	if len(c.Private) > 0 {
		if p.probeDir, _, _, err = realPath(c.Private[0]); err != nil {
			return nil, err
		}
	}
	if err := b.finish(p); err != nil {
		return nil, err
	}
	return p, b.checkBackend(p)
}

type projectRoot struct {
	path   string
	create bool // create a missing .onlybash, so that it can be protected
}

// addRoots adds the writable roots and returns those holding a project.
func (b *planner) addRoots() ([]projectRoot, error) {
	c := b.c
	switch c.Mode {
	case ModeReadOnly, ModeWorkspaceWrite:
	default:
		return nil, fmt.Errorf("sandbox: mode %q: want %s or %s", c.Mode, ModeReadOnly, ModeWorkspaceWrite)
	}
	if ws, err := os.Stat(c.Workspace); err != nil {
		return nil, fmt.Errorf("sandbox: workspace: %w", err)
	} else if !ws.IsDir() {
		return nil, fmt.Errorf("sandbox: workspace %s is not a folder", c.Workspace)
	}
	var projects []projectRoot
	var links []string
	add := func(path string) (string, bool, error) {
		real, via, exists, err := realPath(path)
		if err != nil {
			return "", false, fmt.Errorf("sandbox: %w", err)
		}
		if !exists { // nothing to make writable
			return "", false, nil
		}
		if real == "/" {
			return "", false, fmt.Errorf("sandbox: %s is the whole file system; making it writable would turn the sandbox off", path)
		}
		b.set(real, AccessWrite)
		b.roots = append(b.roots, real)
		links = append(links, via...)
		return real, true, nil
	}
	for _, d := range append(append([]string{}, c.TempDirs...), deviceNodes...) {
		if d == "" {
			continue
		}
		if _, _, err := add(d); err != nil {
			return nil, err
		}
	}
	if c.Mode == ModeWorkspaceWrite {
		own := append([]string{c.Workspace}, c.ExtraDirs...)
		for i, d := range append(own, c.AllowWrite...) {
			real, ok, err := add(d)
			if err != nil {
				return nil, err
			}
			if ok && i > 0 {
				b.allowed = append(b.allowed, allowedRoot{path: real, below: i >= len(own)})
			}
			if fi, serr := os.Stat(real); ok && serr == nil && fi.IsDir() {
				projects = append(projects, projectRoot{path: real, create: i < len(own)})
			}
		}
	}
	if c.Mode == ModeReadOnly {
		// A project in the temporary folder is still read-only.
		for _, d := range append([]string{c.Workspace}, c.ExtraDirs...) {
			real, _, exists, err := realPath(d)
			if err != nil {
				return nil, fmt.Errorf("sandbox: %w", err)
			}
			if exists && b.inherited(real) == AccessWrite || b.rules[real] == AccessWrite && b.isRoot(real) {
				if err := b.protectPath(real); err != nil {
					return nil, err
				}
			}
		}
	}
	return projects, b.trustLinks(links)
}

func (b *planner) isRoot(path string) bool {
	for _, r := range b.roots {
		if r == path {
			return true
		}
	}
	return false
}

// trustLinks refuses symbolic links that a sandboxed command could replace:
// the next command's rule would then apply wherever the new link points.
func (b *planner) trustLinks(links []string) error {
	for _, l := range links {
		for _, r := range b.roots {
			if l != r && within(r, l) {
				return fmt.Errorf("sandbox: %s is a symbolic link inside a writable folder, so a command could point it elsewhere; use the real path", l)
			}
		}
	}
	return nil
}

func (b *planner) set(path string, a Access) {
	if cur, ok := b.rules[path]; !ok || a > cur {
		b.rules[path] = a
	}
}

// inherited is the access path gets from the rules above it.
func (b *planner) inherited(path string) Access {
	for d := filepath.Dir(path); ; d = filepath.Dir(d) {
		if a, ok := b.rules[d]; ok {
			return a
		}
		if d == "/" || d == "." {
			return AccessRead
		}
	}
}

// protect adds the read-only parts of a writable project folder.
func (b *planner) protect(root string, create bool) error {
	git := filepath.Join(root, ".git")
	fi, err := os.Lstat(git)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return fmt.Errorf("sandbox: %w", err)
	case fi.IsDir():
		if err := b.protectGit(git); err != nil {
			return err
		}
		if err := b.protectModules(git, git); err != nil {
			return err
		}
		if err := b.protectSiblings(git, ""); err != nil {
			return err
		}
	default:
		// A worktree's or submodule's pointer file. Commands may not
		// redirect it.
		if err := b.protectPath(git); err != nil {
			return err
		}
		common, admin, ok := trustedWorktree(root)
		if !ok {
			break
		}
		if b.c.ProtectGit != ProtectGitAll {
			b.set(common, AccessWrite)
			b.roots = append(b.roots, common)
			if err := b.protectGit(common); err != nil {
				return err
			}
			if err := createEmpty(filepath.Join(admin, "config.worktree")); err != nil {
				return err
			}
			if err := b.protectParts(admin, worktreeParts...); err != nil {
				return err
			}
			// The main checkout's submodules; this one has its own.
			if err := b.protectParts(common, "modules"); err != nil {
				return err
			}
			if err := b.protectSiblings(common, admin); err != nil {
				return err
			}
		}
		if err := b.protectModules(admin, common); err != nil {
			return err
		}
	}
	own := filepath.Join(root, ".onlybash")
	if create {
		if err := os.Mkdir(own, 0o755); err != nil && !errors.Is(err, fs.ErrExist) {
			return fmt.Errorf("sandbox: %s must exist to be protected: %w", own, err)
		}
	}
	if err := b.protectIfPresent(own); err != nil {
		return err
	}
	wt := filepath.Join(own, "worktrees")
	if fi, err := os.Lstat(wt); err == nil && fi.IsDir() {
		b.set(wt, AccessWrite)
	}
	return nil
}

// protectGit protects a repository folder: all of it, or the files that make
// Git run commands.
func (b *planner) protectGit(git string) error {
	if b.c.ProtectGit == ProtectGitAll {
		return b.protectPath(git)
	}
	if _, err := os.Stat(filepath.Join(git, "HEAD")); err == nil {
		// Missing paths cannot be protected; Git takes empty ones as unset.
		if err := os.Mkdir(filepath.Join(git, "hooks"), 0o755); err != nil && !errors.Is(err, fs.ErrExist) {
			return fmt.Errorf("sandbox: %w", err)
		}
		for _, f := range []string{"config", "config.worktree"} {
			if err := createEmpty(filepath.Join(git, f)); err != nil {
				return err
			}
		}
	}
	return b.protectParts(git, "hooks", "config", "config.worktree")
}

// createEmpty makes a missing file, so that it can be protected. Where the
// user may not, no command can either.
func createEmpty(path string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err == nil {
		err = f.Close()
	}
	if err != nil && !errors.Is(err, fs.ErrExist) && !errors.Is(err, fs.ErrPermission) && !errors.Is(err, syscall.EROFS) {
		return fmt.Errorf("sandbox: %w", err)
	}
	return nil
}

// protectSiblings protects what chooses the config of the repository's other
// linked worktrees, and their submodules. The rest of their folders stays
// writable: git gc locks each worktree's HEAD. A worktree whose checkout
// commands can write is left alone, so that they can remove it, and so is one
// whose checkout is gone, so that git worktree prune works.
func (b *planner) protectSiblings(common, own string) error {
	if b.c.ProtectGit == ProtectGitAll {
		return nil
	}
	worktrees := filepath.Join(common, "worktrees")
	fi, err := os.Lstat(worktrees)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("sandbox: %w", err)
	}
	if fi.Mode()&fs.ModeSymlink != 0 {
		return b.protectPath(worktrees) // refuses it
	}
	entries, err := os.ReadDir(worktrees)
	if err != nil {
		return fmt.Errorf("sandbox: %w", err)
	}
	for _, e := range entries {
		dir := filepath.Join(worktrees, e.Name())
		if !e.IsDir() || dir == own {
			continue
		}
		if back, ok := readPointer(filepath.Join(dir, "gitdir"), "", dir); ok {
			checkout := filepath.Dir(back)
			real, _, exists, err := realPath(checkout)
			if err == nil && exists && b.writable(real) {
				continue
			}
			if _, locked := os.Lstat(filepath.Join(dir, "locked")); err == nil && !exists && locked != nil {
				continue
			}
		}
		b.siblings = append(b.siblings, dir)
		if err := createEmpty(filepath.Join(dir, "config.worktree")); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if err := b.protectParts(dir, append([]string{"modules"}, worktreeParts...)...); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

func (b *planner) writable(path string) bool {
	a, ok := b.rules[path]
	if !ok {
		a = b.inherited(path)
	}
	return a == AccessWrite
}

// protectModules protects the submodules checked out from the repository
// folder git: their hooks and config, and the file that leads from the
// checkout to them. config is the folder whose config lists them, so nothing
// has to be searched for. One without a checkout is left alone: git
// submodule update has to write its config.
func (b *planner) protectModules(git, config string) error {
	modules := filepath.Join(git, "modules")
	if _, err := os.Lstat(modules); err != nil {
		return nil
	}
	names, _ := readModuleConfig(filepath.Join(config, "config"))
	for _, name := range names {
		if !filepath.IsLocal(name) {
			continue
		}
		dir := filepath.Join(modules, name)
		_, worktree := readModuleConfig(filepath.Join(dir, "config"))
		if worktree == "" {
			continue
		}
		if !filepath.IsAbs(worktree) {
			worktree = filepath.Join(dir, worktree)
		}
		for _, path := range []string{dir, worktree} {
			_, links, _, err := realPath(path)
			if err != nil {
				return fmt.Errorf("sandbox: submodule %s: %w", name, err)
			}
			if err := b.trustLinks(links); err != nil {
				return err
			}
		}
		pointer, _, exists, err := realPath(filepath.Join(worktree, ".git"))
		if err != nil {
			return fmt.Errorf("sandbox: submodule %s: %w", name, err)
		}
		if !exists {
			continue
		}
		if err := b.protectPath(pointer); err != nil {
			return err
		}
		if err := b.protectGit(dir); err != nil {
			return err
		}
		if err := b.protectModules(dir, dir); err != nil {
			return err
		}
	}
	return nil
}

// readModuleConfig returns the submodules a Git config lists and its
// core.worktree.
func readModuleConfig(file string) (names []string, worktree string) {
	fi, err := os.Lstat(file)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > 1<<20 {
		return nil, ""
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, ""
	}
	unquote := func(s string) string {
		s = strings.TrimSuffix(strings.TrimPrefix(s, `"`), `"`)
		return strings.NewReplacer(`\\`, `\`, `\"`, `"`).Replace(s)
	}
	core := false
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") {
			section, rest, _ := strings.Cut(strings.TrimSuffix(line[1:], "]"), " ")
			core = strings.EqualFold(section, "core")
			if name := unquote(strings.TrimSpace(rest)); strings.EqualFold(section, "submodule") && name != "" && !slices.Contains(names, name) {
				names = append(names, name)
			}
			continue
		}
		if key, value, ok := strings.Cut(line, "="); core && ok && strings.EqualFold(strings.TrimSpace(key), "worktree") {
			worktree = unquote(strings.TrimSpace(value))
		}
	}
	return names, worktree
}

// worktreeParts choose the config a linked worktree uses.
var worktreeParts = []string{"commondir", "gitdir", "config.worktree"}

func (b *planner) protectParts(dir string, names ...string) error {
	for _, f := range names {
		if err := b.protectIfPresent(filepath.Join(dir, f)); err != nil {
			return err
		}
	}
	return nil
}

// protectRepositories keeps the repositories that an allowed path belongs to,
// is, or (with below) holds in its direct subfolders from running planted
// commands. It only takes write access away and follows no pointer. Deeper
// repositories are not looked for: this runs before every command.
func (b *planner) protectRepositories(root string, below bool) error {
	if fi, err := os.Lstat(root); err == nil && !fi.IsDir() && filepath.Base(root) == ".git" {
		return b.protectPath(root)
	}
	found := false
	for dir := root; ; dir = filepath.Dir(dir) {
		if isGitFolder(dir) {
			if err := b.protectAllowedGit(dir, root, !found); err != nil {
				return err
			}
			found = true
		}
		if dir == filepath.Dir(dir) {
			break
		}
	}
	if fi, err := os.Stat(root); found || !below || err != nil || !fi.IsDir() {
		return nil
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return fmt.Errorf("sandbox: look for repositories: %w", err)
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		dir := filepath.Join(root, e.Name())
		if isGitFolder(dir) { // also root's own .git
			if err := b.protectAllowedGit(dir, dir, true); err != nil {
				return err
			}
			continue
		}
		git := filepath.Join(dir, ".git")
		fi, err := os.Lstat(git)
		switch {
		case errors.Is(err, fs.ErrNotExist), errors.Is(err, fs.ErrPermission):
		case err != nil:
			return fmt.Errorf("sandbox: %w", err)
		case fi.IsDir():
			if err := b.protectAllowedGit(git, git, true); err != nil {
				return err
			}
		default:
			if err := b.protectPath(git); err != nil {
				return err
			}
		}
	}
	return nil
}

// protectAllowedGit protects the repository folder git, of which root, git
// itself or a path in it, is writable. innermost says that no repository
// folder lies between the two. Submodules' folders are read-only unless one
// is allowed by name: finding each would mean walking the tree.
func (b *planner) protectAllowedGit(git, root string, innermost bool) error {
	if root == git {
		if err := b.protectGit(git); err != nil {
			return err
		}
	}
	if b.c.ProtectGit == ProtectGitAll {
		b.set(root, AccessRead)
		return nil
	}
	parts := []string{filepath.Join(git, "hooks"), filepath.Join(git, "config"), filepath.Join(git, "config.worktree")}
	if innermost {
		parts = append(parts, filepath.Join(git, "modules"))
	}
	worktrees := filepath.Join(git, "worktrees")
	if fi, err := os.Lstat(worktrees); err == nil && fi.Mode()&fs.ModeSymlink != 0 {
		parts = append(parts, worktrees) // refused below
	} else if err == nil {
		entries, err := os.ReadDir(worktrees)
		if err != nil {
			return fmt.Errorf("sandbox: %w", err)
		}
		for _, w := range entries {
			if own := filepath.Join(worktrees, w.Name()); w.IsDir() && within(root, own) {
				if err := createEmpty(filepath.Join(own, "config.worktree")); err != nil {
					return err
				}
			}
			for _, f := range worktreeParts {
				if w.IsDir() {
					parts = append(parts, filepath.Join(worktrees, w.Name(), f))
				}
			}
		}
	}
	for _, p := range parts {
		if within(p, root) { // root's own rule would win over one for p
			b.set(root, AccessRead)
		} else if within(root, p) {
			if err := b.protectIfPresent(p); err != nil {
				return err
			}
		}
	}
	return nil
}

// isGitFolder reports whether dir is a repository's folder: a .git, a bare
// repository or a submodule's. Commands may be able to move HEAD, objects and
// refs away, but not a protected hooks and config, so those two are enough.
func isGitFolder(dir string) bool {
	if fi, err := os.Lstat(dir); err != nil || !fi.IsDir() {
		return false
	}
	if filepath.Base(dir) == ".git" {
		return true
	}
	has := func(name string) bool {
		_, err := os.Stat(filepath.Join(dir, name))
		return err == nil
	}
	if has("HEAD") && has("objects") && has("refs") {
		return true
	}
	if !has("hooks") {
		return false
	}
	config := filepath.Join(dir, "config")
	fi, err := os.Lstat(config)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > 1<<20 {
		return false
	}
	data, err := os.ReadFile(config)
	return err == nil && (len(data) == 0 || strings.Contains(strings.ToLower(string(data)), "[core]"))
}

func (b *planner) protectIfPresent(path string) error {
	if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return b.protectPath(path)
}

func (b *planner) protectPath(path string) error {
	fi, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("sandbox: %w", err)
	}
	if fi.Mode()&fs.ModeSymlink != 0 {
		return fmt.Errorf("sandbox: %s is a symbolic link in a writable folder and cannot be protected; replace it with the real file or folder", path)
	}
	b.set(path, AccessRead)
	return nil
}

// addDenied adds denyWrite, denyRead and OnlyBash's own files.
func (b *planner) addDenied() error {
	deny := func(setting, path string, a Access) error {
		real, links, exists, err := realPath(path)
		if errors.Is(err, fs.ErrPermission) {
			return nil // the user, and so the command, cannot reach it
		}
		if err != nil {
			return fmt.Errorf("sandbox: %s: %w", setting, err)
		}
		if err := b.trustLinks(links); err != nil {
			return fmt.Errorf("%s: %w", setting, err)
		}
		if !exists {
			if b.inherited(real) == AccessWrite {
				return fmt.Errorf("sandbox: %s: %s does not exist, and a missing path in a writable folder cannot be protected; create it or remove the entry", setting, path)
			}
			return nil
		}
		if real == "/" && a == AccessHidden {
			return fmt.Errorf("sandbox: %s: / would hide every command too", setting)
		}
		b.set(real, a)
		return nil
	}
	for _, d := range b.c.Private {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return fmt.Errorf("sandbox: %w", err)
		}
		if err := deny("OnlyBash's folder", d, AccessRead); err != nil {
			return err
		}
	}
	for _, d := range b.c.DenyWrite {
		if err := deny("filesystem.denyWrite", d, AccessRead); err != nil {
			return err
		}
	}
	for _, d := range b.c.DenyRead {
		if err := deny("filesystem.denyRead", d, AccessHidden); err != nil {
			return err
		}
	}
	hide := b.c.Secrets
	if b.c.Network && b.c.SocketDir != "" {
		hide = append(append([]string{}, hide...), b.c.SocketDir)
	}
	for _, f := range hide {
		if _, err := os.Lstat(f); errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err := deny("OnlyBash's keys", f, AccessHidden); err != nil {
			return err
		}
	}
	return nil
}

// finish drops the rules that change nothing and pins the folders above the
// protected paths.
func (b *planner) finish(p *Plan) error {
	paths := make([]string, 0, len(b.rules))
	for path := range b.rules {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	hiddenAbove := func(path string) string {
		for d := filepath.Dir(path); d != "/" && d != "."; d = filepath.Dir(d) {
			if b.rules[d] == AccessHidden {
				return d
			}
		}
		return ""
	}
	pins := map[string]bool{}
	for _, path := range paths {
		a := b.rules[path]
		if h := hiddenAbove(path); h != "" {
			if a == AccessWrite {
				return fmt.Errorf("sandbox: %s must be writable but is inside %s, which filesystem.denyRead hides", path, h)
			}
			continue
		}
		above := b.inherited(path)
		if a == above {
			continue
		}
		p.Rules = append(p.Rules, Rule{Path: path, Access: a})
		if above != AccessWrite {
			continue
		}
		for d := filepath.Dir(path); d != "/"; d = filepath.Dir(d) {
			if _, ok := b.rules[d]; ok && b.inherited(d) != AccessWrite {
				break // already mounted by its own rule
			}
			pins[d] = true
		}
	}
	if p.Access(p.Workspace) == AccessHidden {
		return fmt.Errorf("sandbox: filesystem.denyRead hides the workspace %s", p.Workspace)
	}
	for d := range pins {
		p.Pins = append(p.Pins, d)
	}
	sort.Strings(p.Pins)
	return nil
}

// checkBackend refuses what the Landlock backend cannot do: it limits writes
// and the network, but has no exceptions inside a writable folder.
func (b *planner) checkBackend(p *Plan) error {
	if p.Backend != BackendLandlock {
		return nil
	}
	refuse := func(what string) error {
		return fmt.Errorf(`sandbox: backend "landlock" cannot enforce %s; use backend "auto"`, what)
	}
	switch {
	case b.c.ProtectGit == ProtectGitAll:
		return refuse(`protectGit "all"`)
	case len(b.c.DenyWrite) > 0:
		return refuse("filesystem.denyWrite")
	case len(b.c.DenyRead) > 0:
		return refuse("filesystem.denyRead")
	case p.Network:
		return refuse("the sandbox with network access on")
	}
	for _, d := range b.c.Private {
		real, _, _, err := realPath(d)
		if err != nil {
			return fmt.Errorf("sandbox: %w", err)
		}
		if b.inherited(real) == AccessWrite {
			return refuse("that OnlyBash's own folder " + d + ", inside a writable folder, stays read-only")
		}
	}
	return nil
}

// ReadOnlyRepository returns the folder of the repository that the workspace
// is a subfolder of, when the policy keeps that repository's .git read-only
// and starting there instead would not; "" otherwise.
func (c Confinement) ReadOnlyRepository() string {
	if c.Mode != ModeWorkspaceWrite || c.ProtectGit == ProtectGitAll {
		return ""
	}
	p, err := c.Plan()
	if err != nil {
		return ""
	}
	for dir := p.Workspace; ; dir = filepath.Dir(dir) {
		git := filepath.Join(dir, ".git")
		if fi, err := os.Lstat(git); err == nil {
			if !fi.IsDir() {
				common, _, ok := trustedWorktree(dir)
				if !ok {
					return ""
				}
				git = common
			}
			if dir == p.Workspace || p.Access(git) == AccessWrite {
				return ""
			}
			return dir
		}
		if dir == filepath.Dir(dir) {
			return ""
		}
	}
}

// trustedWorktree returns the repository folder (common) and the worktree's
// own folder inside it (admin) when root is a linked worktree. The pointer
// in root/.git is only believed when the repository points back.
func trustedWorktree(root string) (common, admin string, ok bool) {
	target, ok := readPointer(filepath.Join(root, ".git"), "gitdir:", root)
	if !ok {
		return "", "", false
	}
	admin, err := filepath.EvalSymlinks(target)
	if err != nil || filepath.Base(filepath.Dir(admin)) != "worktrees" {
		return "", "", false
	}
	back, ok := readPointer(filepath.Join(admin, "gitdir"), "", admin)
	if !ok || filepath.Base(back) != ".git" {
		return "", "", false
	}
	if from, err := filepath.EvalSymlinks(filepath.Dir(back)); err != nil || from != root {
		return "", "", false
	}
	common = filepath.Dir(filepath.Dir(admin))
	for _, f := range []string{"HEAD", "objects"} {
		if _, err := os.Stat(filepath.Join(common, f)); err != nil {
			return "", "", false
		}
	}
	return common, admin, true
}

// readPointer reads a one-line path file; a relative path starts at base.
func readPointer(file, prefix, base string) (string, bool) {
	fi, err := os.Lstat(file)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > 64*1024 {
		return "", false
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return "", false
	}
	path, ok := strings.CutPrefix(strings.TrimSpace(string(data)), prefix)
	path = strings.TrimSpace(path)
	if !ok || path == "" || strings.ContainsAny(path, "\n\x00") {
		return "", false
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(base, path)
	}
	return path, true
}

// realPath resolves the symbolic links of an absolute path and reports the
// links it went through. For a missing path, the part that exists is
// resolved and exists is false.
func realPath(path string) (real string, links []string, exists bool, err error) {
	if !filepath.IsAbs(path) {
		return "", nil, false, fmt.Errorf("%q is not an absolute path", path)
	}
	vol := filepath.VolumeName(path)
	todo := splitPath(filepath.Clean(path)[len(vol):])
	cur := vol + string(filepath.Separator)
	exists = true
	for hops := 0; len(todo) > 0; {
		name := todo[0]
		todo = todo[1:]
		if name == ".." {
			cur = filepath.Dir(cur)
			continue
		}
		next := filepath.Join(cur, name)
		if !exists {
			cur = next
			continue
		}
		fi, err := os.Lstat(next)
		if errors.Is(err, fs.ErrNotExist) {
			exists, cur = false, next
			continue
		}
		if err != nil {
			return "", nil, false, err
		}
		if fi.Mode()&fs.ModeSymlink == 0 {
			cur = next
			continue
		}
		if hops++; hops > 40 {
			return "", nil, false, fmt.Errorf("%s: too many symbolic links", path)
		}
		target, err := os.Readlink(next)
		if err != nil {
			return "", nil, false, err
		}
		links = append(links, next)
		if filepath.IsAbs(target) {
			cur = filepath.VolumeName(target) + string(filepath.Separator)
			target = target[len(filepath.VolumeName(target)):]
		}
		todo = append(splitPath(target), todo...)
	}
	return cur, links, exists, nil
}

func splitPath(p string) []string {
	var out []string
	for _, s := range strings.Split(filepath.ToSlash(p), "/") {
		if s != "" && s != "." {
			out = append(out, s)
		}
	}
	return out
}
