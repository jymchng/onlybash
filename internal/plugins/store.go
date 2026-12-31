package plugins

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/errs"
)

// Store is ~/.onlybash/plugins:
//
//	installed.json                       approvals and marketplaces (0600)
//	marketplaces/<name>.json             each marketplace's list, as fetched
//	cache/<marketplace>/<name>/<hash>/   approved copies
//	data/<id>/                           ${CLAUDE_PLUGIN_DATA}
//	options.json                         sensitive option values (0600)
//	urls/<hash>/                         what --plugin-url unpacked (url.go)
//	staging/                             fetched, not approved yet
type Store struct {
	Root string
	// Policy says from where may be fetched; nil for everywhere.
	Policy func() (*SourcePolicy, error)
	// Transport fetches what --plugin-url names; nil for the usual one.
	Transport http.RoundTripper
}

// HookVersion counts the times OnlyBash learned to run more hooks
// (internal/hooks, Handler.version), and 17 its monitors and programs.
const (
	HookVersion     = 19
	hookKinds       = 19 // the newest that is about hooks
	programsVersion = 17
)

// Record is one approved plugin.
type Record struct {
	Name    string `json:"name"`
	Version string `json:"version,omitempty"`
	Source  Source `json:"source"`
	// Commit is empty for a plain folder.
	Commit string `json:"commit,omitempty"`
	Hash   string `json:"hash"`
	// Dir is the copy, relative to the store.
	Dir   string          `json:"dir"`
	Files map[string]File `json:"files"`
	// Entry is the marketplace entry, part of what was approved.
	Entry json.RawMessage `json:"entry,omitempty"`
	// User and Projects say where a person allowed it to be switched on.
	User     bool     `json:"user,omitempty"`
	Projects []string `json:"projects,omitempty"`
	// HooksOff are projects where the person switched the plugin off in
	// settings.local.json. A repository can ship that file too, so only an
	// answer recorded here stops the hooks of a plugin they have on.
	HooksOff   []string  `json:"hooks_off,omitempty"`
	ApprovedAt time.Time `json:"approved_at"`
	// Helpers says that the cwd and headersHelper of its MCP servers were
	// shown, which an older OnlyBash did not do.
	Helpers bool `json:"helpers,omitempty"`
	// Languages says the same of its language servers.
	Languages bool `json:"languages,omitempty"`
	// HookVersion is OnlyBash's at the approval: a kind of hook it did not run
	// then waits for another one.
	HookVersion int `json:"hook_version,omitempty"`
}

// ApprovedIn reports whether a person allowed the plugin for a project.
//
//go:noinline
func (r Record) ApprovedIn(project string) bool { return slices.Contains(r.Projects, project) }

// HooksOffIn reports whether the person switched the plugin off there.
func (r Record) HooksOffIn(project string) bool { return slices.Contains(r.HooksOff, project) }

// MarketplaceRecord is one registered marketplace.
type MarketplaceRecord struct {
	Source    Source    `json:"source"`
	Commit    string    `json:"commit,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
}

// State is installed.json.
type State struct {
	Version      int                          `json:"version"`
	Marketplaces map[string]MarketplaceRecord `json:"marketplaces,omitempty"`
	Plugins      map[string]Record            `json:"plugins,omitempty"`
}

const stateVersion = 1

//go:noinline
func (s Store) statePath() string { return filepath.Join(s.Root, "installed.json") }

// State reads installed.json. A file that is missing holds nothing; one that
// cannot be understood approves nothing and is an error.
func (s Store) State() (*State, error) {
	st := &State{Version: stateVersion, Marketplaces: map[string]MarketplaceRecord{}, Plugins: map[string]Record{}}
	data, err := disk.ReadFile(s.statePath())
	if errors.Is(err, fs.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return nil, err
	}
	var in State
	if err := json.Unmarshal(data, &in); err != nil {
		return nil, disk.Damaged(s.statePath(), err, "No plugin is on until then: correct it, or delete it and install the plugins again")
	}
	if in.Version != stateVersion {
		return nil, errs.Errorf("%s: unknown version %d", s.statePath(), in.Version)
	}
	for k, v := range in.Marketplaces {
		if ValidName(k) {
			st.Marketplaces[k] = v
		}
	}
	for k, v := range in.Plugins {
		if _, _, err := SplitID(k); err == nil {
			st.Plugins[k] = v
		}
	}
	return st, nil
}

// update changes installed.json under a lock file, atomically.
func (s Store) update(ctx context.Context, edit func(*State) error) error {
	return s.locked(ctx, func() error {
		st, err := s.State()
		if err != nil {
			return err
		}
		if err := edit(st); err != nil {
			return err
		}
		data, err := json.MarshalIndent(st, "", " ")
		if err != nil {
			return err
		}
		return disk.Replace(s.statePath(), append(data, '\n'), 0o600)
	})
}

// locked runs edit while no other process changes the store's files.
func (s Store) locked(ctx context.Context, edit func() error) error {
	if err := os.MkdirAll(s.Root, 0o700); err != nil {
		return err
	}
	lock := s.statePath() + ".lock"
	deadline := time.Now().Add(5 * time.Second)
	for {
		f, err := os.OpenFile(lock, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			_ = f.Close()
			break
		}
		if !errors.Is(err, fs.ErrExist) && !errors.Is(err, fs.ErrPermission) {
			return disk.Explain(err)
		}
		// The lock is held only while a small file is rewritten.
		if st, serr := os.Stat(lock); serr == nil && time.Since(st.ModTime()) > time.Minute {
			_ = os.Remove(lock)
			continue
		}
		if time.Now().After(deadline) {
			return errs.Errorf("another plugin command is running (%s)", lock)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
	defer os.Remove(lock)
	return edit()
}

// tree is the approved file list over the installed copy.
func (s Store) tree(r Record) (*Tree, error) {
	if !filepath.IsLocal(filepath.FromSlash(r.Dir)) {
		return nil, errors.New("invalid folder in installed.json")
	}
	t := &Tree{Root: filepath.Join(s.Root, filepath.FromSlash(r.Dir)), Files: r.Files}
	for p := range t.Files {
		if !safePath(p) {
			return nil, errors.New("invalid path in installed.json")
		}
	}
	if t.Hash() != r.Hash {
		return nil, errors.New("installed.json does not match its hash")
	}
	return t, nil
}

// Load reads an approved plugin after checking every file against what was
// approved. A changed file withholds the whole plugin.
func (s Store) Load(id string, r Record, projectDir string, values Values) (*Plugin, error) {
	t, err := s.tree(r)
	if err == nil {
		err = t.verify()
	}
	if err != nil {
		return nil, errs.Errorf("plugin %s is not loaded: %w since you approved it; reinstall it with: onlybash plugin update %s", id, err, id)
	}
	return load(t, loadOptions{id: id, data: DataDir(s.Root, id), projectDir: projectDir, entry: r.Entry, unseen: !r.Helpers, noLanguages: !r.Languages, noPrograms: r.HookVersion < programsVersion, values: values})
}

// Staged is a fetched plugin waiting for a person's decision.
type Staged struct {
	ID     string
	Plugin *Plugin
	// Update is set when another version is installed, Unchanged when this
	// very content is.
	Update, Unchanged bool
	// DefaultOff is the plugin's own wish to start switched off.
	DefaultOff bool

	rec     Record
	tree    *Tree
	changes func(say func(string) string) []string
	store   Store
}

// Text is what to show before asking.
func (g *Staged) Text() []string { return g.text(asIs) }

func (g *Staged) text(say func(string) string) []string {
	head := g.ID
	if g.Plugin.Version != "" {
		head += " " + Clean(g.Plugin.Version)
	}
	out := []string{head, fmt.Sprintf(say("From %s"), g.rec.Source.String())}
	if g.rec.Commit != "" {
		out = append(out, fmt.Sprintf(say("Commit %s"), g.rec.Commit))
	}
	out = append(out, fmt.Sprintf(say("Content %s"), g.rec.Hash), "")
	if g.Update && !g.Unchanged {
		out = append(append(out, g.changes(say)...), "", say("The new version:"))
	}
	return append(out, review(g.Plugin, g.tree, say)...)
}

// Discard removes the staged copy.
//
//go:noinline
func (g *Staged) Discard() {
	if g != nil && g.tree != nil {
		_ = os.RemoveAll(g.tree.Root)
	}
}

func (s Store) stagingDir() (string, error) {
	dir := filepath.Join(s.Root, "staging")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	// Left by a process that was killed. A download is large and has ended
	// after two minutes; a copy may wait for the person's answer.
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		keep := 24 * time.Hour
		if strings.HasPrefix(e.Name(), scratchPrefix) {
			keep = 10 * time.Minute
		}
		if st, err := e.Info(); err == nil && time.Since(st.ModTime()) > keep {
			_ = os.RemoveAll(filepath.Join(dir, e.Name()))
		}
	}
	return os.MkdirTemp(dir, "p-")
}

// Prepare fetches what a person asked to install: "name@marketplace", a bare
// name found in one registered marketplace, or a source. It installs
// nothing; show Text, ask, then call Commit or Discard.
func (s Store) Prepare(ctx context.Context, arg, cwd string) (*Staged, error) {
	st, err := s.State()
	if err != nil {
		return nil, err
	}
	name, market, idErr := SplitID(arg)
	if idErr != nil && ValidName(arg) {
		var in []string
		for _, m := range sortedKeys(st.Marketplaces) {
			if f, err := s.marketplaceFile(m); err == nil {
				if _, ok := f.entry(arg); ok {
					in = append(in, ID(arg, m))
				}
			}
		}
		switch len(in) {
		case 0:
			return nil, errs.Errorf("no registered marketplace offers %q (for a folder write ./%s; to add a marketplace: onlybash plugin marketplace add SOURCE)", arg, arg)
		case 1:
			name, market, idErr = SplitID(in[0])
		default:
			return nil, errs.Errorf("%q is in several marketplaces: %s", arg, strings.Join(in, ", "))
		}
	}
	if idErr != nil || market == DirectMarketplace {
		if idErr == nil {
			r, ok := st.Plugins[arg]
			if !ok {
				return nil, errs.Errorf("%s is not installed", arg)
			}
			return s.stage(ctx, st, arg, r.Source, nil)
		}
		src, err := ParseSource(arg, cwd)
		if err != nil {
			return nil, err
		}
		return s.stage(ctx, st, "", src, nil)
	}
	src, entry, err := s.fromMarketplace(st, name, market)
	if err != nil {
		return nil, err
	}
	return s.stage(ctx, st, ID(name, market), src, entry)
}

// PrepareUpdate fetches the newest version of an installed plugin.
func (s Store) PrepareUpdate(ctx context.Context, id string) (*Staged, error) {
	st, err := s.State()
	if err != nil {
		return nil, err
	}
	r, ok := st.Plugins[id]
	if !ok {
		return nil, errs.Errorf("%s is not installed", Clean(id))
	}
	if _, market, _ := SplitID(id); market != DirectMarketplace {
		if err := s.UpdateMarketplace(ctx, market); err != nil {
			return nil, err
		}
		return s.Prepare(ctx, id, "")
	}
	return s.stage(ctx, st, id, r.Source, nil)
}

// stage fetches src and reads it. An empty id is derived from the plugin's
// own name.
func (s Store) stage(ctx context.Context, st *State, id string, src Source, entry json.RawMessage) (_ *Staged, err error) {
	if entry == nil { // else the marketplace was asked about
		if err := s.allowed(src); err != nil {
			return nil, err
		}
	}
	dir, err := s.stagingDir()
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			_ = os.RemoveAll(dir)
		}
	}()
	commit, skipped, err := fetch(ctx, src, dir)
	if err != nil {
		return nil, errs.Errorf("fetch %s: %w", src, err)
	}
	t, err := ScanDir(ctx, dir)
	if err != nil {
		return nil, err
	}
	badBundles, again := unpackBundles(ctx, t, entry)
	if again {
		if t, err = ScanDir(ctx, dir); err != nil {
			return nil, err
		}
	}
	t.Skipped = skipped
	name := id
	if name == "" { // the folder's or repository's name, if the manifest has none
		base := strings.TrimSuffix(filepath.Base(filepath.ToSlash(strings.ReplaceAll(src.Location, ":", "/"))), ".git")
		name = ID(base, DirectMarketplace)
	}
	p, err := load(t, loadOptions{id: name, data: DataDir(s.Root, name), entry: entry, badBundles: badBundles})
	if err != nil {
		return nil, err
	}
	if p.empty() {
		if t.has(claudeMarketplace) || t.has(codexMarketplace) {
			return nil, errs.Errorf("%s is a marketplace, not a plugin; add it with: onlybash plugin marketplace add", src)
		}
		return nil, errs.Errorf("%s holds no plugin (no skills, commands, MCP servers, agents or hooks)", src)
	}
	if id == "" {
		id = ID(p.Name, DirectMarketplace)
		p.ID, p.Data = id, DataDir(s.Root, id)
	}
	g := &Staged{ID: id, Plugin: p, DefaultOff: p.defaultOff, tree: t, store: s, rec: Record{
		Name: p.Name, Version: p.Version, Source: src, Commit: commit, Hash: t.Hash(), Files: t.Files, Entry: entry, Helpers: true, Languages: true,
	}}
	old, ok := st.Plugins[id]
	if !ok {
		return g, nil
	}
	if !old.Source.sameOrigin(src) && strings.HasSuffix(id, "@"+DirectMarketplace) {
		return nil, errs.Errorf("%s is already installed from %s; uninstall it first", id, old.Source)
	}
	g.Update = true
	oldTree, terr := s.tree(old)
	if terr == nil {
		terr = oldTree.verify()
	}
	g.Unchanged = terr == nil && old.Hash == g.rec.Hash && sameJSON(old.Entry, entry) && (old.Helpers || !p.helpers) && (old.Languages || len(p.Languages) == 0)
	more := ""
	if len(p.Hooks) > 0 && old.HookVersion < hookKinds {
		more = "The plugin is the same, but OnlyBash runs more kinds of hooks than when you approved it. Read all of it:"
	} else if len(p.Monitors)+len(p.Programs) > 0 && old.HookVersion < programsVersion {
		more = "The plugin is the same, but OnlyBash now uses its monitors and the programs in its bin/. Read all of it:"
	}
	if g.Unchanged && more != "" {
		g.Unchanged = false
		g.changes = func(say func(string) string) []string { return []string{say(more)} }
		return g, nil
	}
	if g.Unchanged {
		return g, nil
	}
	if terr == nil {
		if oldP, err := load(oldTree, loadOptions{id: id, data: p.Data, entry: old.Entry, unseen: !old.Helpers, noLanguages: !old.Languages, noPrograms: old.HookVersion < programsVersion}); err == nil {
			g.changes = func(say func(string) string) []string { return changes(oldP, p, oldTree, t, say) }
			return g, nil
		}
	}
	g.changes = func(say func(string) string) []string {
		return []string{say("The installed copy was changed or damaged, so there is nothing to compare with. Read all of it:")}
	}
	return g, nil
}

// Commit records a person's approval: it moves the staged copy into place and
// allows the plugin for the user (project "") or one project.
func (g *Staged) Commit(ctx context.Context, project string) error {
	defer g.Discard()
	s := g.store
	now, err := ScanDir(ctx, g.tree.Root)
	if err != nil {
		return err
	}
	if now.Hash() != g.rec.Hash {
		return errors.New("the fetched copy changed after it was shown; nothing was installed")
	}
	name, market, err := SplitID(g.ID)
	if err != nil {
		return err
	}
	rel := filepath.Join("cache", market, name, strings.TrimPrefix(g.rec.Hash, "sha256:")[:16])
	dir := filepath.Join(s.Root, rel)
	return s.update(ctx, func(st *State) error {
		rec := g.rec
		rec.Dir, rec.ApprovedAt = filepath.ToSlash(rel), time.Now().UTC().Truncate(time.Second)
		old, had := st.Plugins[g.ID]
		rec.User, rec.Projects, rec.HooksOff = old.User, old.Projects, old.HooksOff
		rec.HookVersion = HookVersion
		allow(&rec, project)
		if err := os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
			return err
		}
		if err := os.RemoveAll(dir); err != nil {
			return err
		}
		if err := disk.Rename(g.tree.Root, dir); err != nil {
			return err
		}
		st.Plugins[g.ID] = rec
		// Keep the version just replaced: a running session may use it.
		entries, _ := os.ReadDir(filepath.Dir(dir))
		for _, e := range entries {
			if e.Name() != filepath.Base(dir) && !(had && e.Name() == filepath.Base(filepath.FromSlash(old.Dir))) {
				_ = os.RemoveAll(filepath.Join(filepath.Dir(dir), e.Name()))
			}
		}
		return nil
	})
}

func without(list []string, s string) []string {
	return slices.DeleteFunc(slices.Clone(list), func(x string) bool { return x == s })
}

func allow(r *Record, project string) {
	r.HooksOff = without(r.HooksOff, project)
	if project == "" {
		r.User = true
	} else if !r.ApprovedIn(project) {
		r.Projects = append(r.Projects, project)
		sort.Strings(r.Projects)
	}
}

// Allow records that a person switched an installed plugin on for the user
// (project "") or one project.
func (s Store) Allow(ctx context.Context, id, project string) error {
	return s.update(ctx, func(st *State) error {
		r, ok := st.Plugins[id]
		if !ok {
			return errs.Errorf("%s is not installed", Clean(id))
		}
		allow(&r, project)
		st.Plugins[id] = r
		return nil
	})
}

// HooksOff records that a person switched a plugin off in one project.
func (s Store) HooksOff(ctx context.Context, id, project string) error {
	return s.update(ctx, func(st *State) error {
		r, ok := st.Plugins[id]
		if !ok {
			return errs.Errorf("%s is not installed", Clean(id))
		}
		if !r.HooksOffIn(project) {
			r.HooksOff = append(r.HooksOff, project)
		}
		st.Plugins[id] = r
		return nil
	})
}

// Verify checks an installed copy against what was approved.
func (s Store) Verify(r Record) error {
	t, err := s.tree(r)
	if err != nil {
		return err
	}
	return t.verify()
}

// Remove withdraws the approval for the user (project "") or one project.
// When none is left the copies go too, and the data unless keepData.
func (s Store) Remove(ctx context.Context, id, project string, keepData bool) (gone bool, err error) {
	name, market, err := SplitID(id)
	if err != nil {
		return false, err
	}
	err = s.update(ctx, func(st *State) error {
		r, ok := st.Plugins[id]
		if !ok || project == "" && !r.User || project != "" && !r.ApprovedIn(project) {
			return errs.Errorf("%s is not installed there", id)
		}
		if project == "" {
			r.User = false
		} else {
			r.Projects, r.HooksOff = without(r.Projects, project), without(r.HooksOff, project)
		}
		if r.User || len(r.Projects) > 0 {
			st.Plugins[id] = r
			return nil
		}
		gone = true
		delete(st.Plugins, id)
		if err := os.RemoveAll(filepath.Join(s.Root, "cache", market, name)); err != nil {
			return err
		}
		if !keepData {
			return os.RemoveAll(DataDir(s.Root, id))
		}
		return nil
	})
	return gone, err
}

// sameJSON compares marketplace entries whatever their spacing.
func sameJSON(a, b json.RawMessage) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}
