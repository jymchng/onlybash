package hooks

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/pin"
	"github.com/jymchng/onlybash/internal/termtext"
)

// Status is whether a source's hooks run, and why not.
type Status string

const (
	StatusApproved   Status = "approved"
	StatusUnapproved Status = "not_approved" // nobody decided yet
	StatusChanged    Status = "changed"      // decided, then edited
	StatusDenied     Status = "denied"
	StatusDisabled   Status = "disabled"    // disableAllHooks or allowManagedHooksOnly
	StatusNotEnabled Status = "not_enabled" // managed file without enableHooks
	StatusUnreadable Status = "unreadable"  // the settings file or a script
	StatusUntrusted  Status = "untrusted"   // approved, in a project's skill or agent file, but the folder is not trusted
)

// Source is one settings file's hooks, or those of --settings.
type Source struct {
	Scope string `json:"scope"` // user, plugin, project, local or managed
	Path  string `json:"path"`
	// Kind is "skill" or "agent" when the hooks are in the header of such a
	// file, and Name is what it is called.
	Kind string `json:"kind,omitempty"`
	Name string `json:"name,omitempty"`
	// Plugin is the id of the plugin (PRD-069) the hooks belong to. They
	// were approved with it, and Hash is the whole plugin's.
	Plugin string `json:"plugin,omitempty"`
	// Project and File name the approval: the folder with links resolved
	// ("~" for the user's own file) and the settings file's name. Empty for
	// the managed file, which takes no approval.
	Project string `json:"project,omitempty"`
	File    string `json:"file,omitempty"`
	Status  Status `json:"status"`
	// Added is the folder of --add-dir that the file is in, whose hooks are
	// approved there.
	Added string `json:"added,omitempty"`
	// Hash pins the definitions and Files the scripts they name;
	// ApprovalHash covers both.
	Hash         string            `json:"hash,omitempty"`
	Files        map[string]string `json:"files,omitempty"`
	ApprovalHash string            `json:"approval_hash,omitempty"`
	// Changes says what differs from the last decision (status changed).
	Changes []string `json:"changes,omitempty"`
	// Notes are what an approval of this source cannot cover.
	Notes    []string  `json:"notes,omitempty"`
	Error    string    `json:"error,omitempty"`
	Handlers []Handler `json:"hooks"`

	env     map[string]string // a plugin's variables
	options map[string]string // and its option values, which are not listed
	verify  func() error      // checks a plugin's files again
	version int               // the hooks a plugin's approval is about (Handler.version)
}

// Pending reports whether a person still has to decide.
// A plugin's hooks are decided with the plugin.
func (s Source) Pending() bool { return s.PendingHooks() > 0 }

// PendingHooks counts the hooks a person still has to decide about.
func (s Source) PendingHooks() int {
	switch {
	case s.Scope == ScopePlugin:
		return 0
	case s.Status == StatusUnapproved || s.Status == StatusChanged:
		return len(s.Handlers)
	case s.Status != StatusApproved:
		return 0
	}
	n := 0
	for _, h := range s.Handlers {
		if h.State == StateUnapproved {
			n++
		}
	}
	return n
}

// Label names the source's file for a person.
func (s Source) Label() string {
	if s.Scope == ScopePlugin {
		return strings.TrimSpace("plugin " + s.Plugin)
	}
	if s.Kind != "" {
		return s.File
	}
	return filepath.ToSlash(config.PermissionScopeLabel(s.Scope))
}

// Set is every hook that applies to one folder.
type Set struct {
	Sources []Source `json:"sources"`
	// Problems are mistakes outside a single hook.
	Problems []string `json:"problems,omitempty"`
	// Monitors are the plugins' that may run here (monitors.go).
	Monitors []*Monitor `json:"-"`

	dir string // the settings folder
	// For AddFiles: the switches, the setting sources and the http limits.
	offUser, offProject, useUser, useProject bool
	locked                                   bool // but for plugins' and the administrator's
	limit                                    func(*Source)
	offAdmin                                 bool // the same for the administrator's
	limitAdmin                               func(*Source)
}

// PendingCount counts the hooks waiting for a decision.
func (s *Set) PendingCount() int {
	n := 0
	for _, src := range s.Sources {
		n += src.PendingHooks()
	}
	return n
}

// Missing is an error naming what keeps a configured hook from running, or
// nil when every one can run.
func (s *Set) Missing() error {
	var why []string
	for _, src := range s.Sources {
		if src.Status != StatusApproved {
			line := fmt.Sprintf("%s: %s", src.Label(), strings.ReplaceAll(string(src.Status), "_", " "))
			if src.Error != "" {
				line += " (" + src.Error + ")"
			}
			why = append(why, line)
			continue
		}
		for _, h := range src.Handlers {
			if h.State != "" {
				why = append(why, fmt.Sprintf("%s: a %s hook is %s (%s)", src.Label(), termtext.Printable(h.Event), h.State, termtext.Printable(h.Problem)))
			}
		}
	}
	if len(why) == 0 {
		return nil
	}
	return errors.New("hooks are required, but some would not run: " + strings.Join(why, "; ") + ". See: onlybash hooks list")
}

// Load reads the hooks that apply to projectDir ("" for none), from the
// given setting sources (config.SourceUser …; all when empty; the managed
// file always counts), in the order they run, with what the person decided
// about each. Files are read once: what is approved is what a Runner runs.
func Load(projectDir string, sources []string, flag ...*config.Settings) *Set {
	set := &Set{Sources: []Source{}, dir: projectDir}
	use := func(s string) bool { return len(sources) == 0 || slices.Contains(sources, s) }

	managedPath, userPath := config.ManagedSettingsPath(), config.SettingsPath()
	managed, managedErr := config.ReadHookSettings(managedPath)
	// An administrator's file that cannot be read may have switched hooks off.
	off := set.flag(managedPath, "disableAllHooks", managed.DisableAllHooks) || managedErr != nil
	managedOnly := set.flag(managedPath, "allowManagedHooksOnly", managed.AllowManagedHooksOnly)

	set.locked = config.PluginOnly(config.LockHooks)

	store, storeErr := readStore()
	if storeErr != nil {
		set.Problems = append(set.Problems, storeErr.Error())
		store = approvals{}
	}

	var byAdmin, own, project httpLimits // for the http hooks
	byAdmin.add(set, managedPath, managed, managedErr)
	own.add(set, managedPath, managed, managedErr)
	// The run's --settings can switch off what the person's own can.
	offUser := len(flag) > 0 && flag[0] != nil && set.flag(config.FlagPath, "disableAllHooks", flag[0].DisableAllHooks)
	user, err := config.ReadHookSettings(userPath)
	own.add(set, userPath, user, err)
	if use(config.SourceUser) {
		offUser = set.flag(userPath, "disableAllHooks", user.DisableAllHooks) || offUser
		src := Source{Scope: config.ScopeUser, Path: userPath, Project: userProject, File: config.SettingsFile}
		set.add(src, user, err, off || managedOnly || offUser || set.locked, store, userPlaces())
	}
	set.offUser, set.useUser, set.useProject = off || managedOnly || offUser, use(config.SourceUser), use(config.SourceProject)
	set.addPlugins(projectDir, use(config.SourceUser), use(config.SourceProject) || use(config.SourceLocal), off || managedOnly || offUser)
	if projectDir != "" {
		for _, f := range []struct{ source, scope, name string }{
			{config.SourceProject, config.ScopeProject, config.SettingsFile},
			{config.SourceLocal, config.ScopeLocal, config.LocalSettingsFile},
		} {
			path := config.PermissionScopePath(projectDir, f.scope)
			if !use(f.source) || pin.Resolved(path) == pin.Resolved(userPath) {
				continue // in the home folder it is the user's own file
			}
			s, err := config.ReadHookSettings(path)
			project.add(set, path, s, err)
			offHere := set.flag(path, "disableAllHooks", s.DisableAllHooks)
			set.offProject = set.offProject || offHere
			src := Source{Scope: f.scope, Path: path, Project: pin.MainCheckout(pin.Resolved(projectDir)), File: f.name}
			set.add(src, s, err, off || managedOnly || offUser || set.locked || offHere, store, projectPlaces(projectDir, projectDir))
		}
	}
	if len(flag) > 0 {
		set.addFlag(flag[0], off || managedOnly || set.locked, set.flag(userPath, "disableAllHooks", user.DisableAllHooks))
	}
	set.add(Source{Scope: config.ScopeManaged, Path: managedPath}, managed, managedErr, off, store, pin.Places{})
	for i := range set.Sources {
		if src := &set.Sources[i]; src.Scope == config.ScopeManaged {
			byAdmin.limit(src)
		} else {
			own.or(project).limit(src)
		}
	}
	set.limit = func(src *Source) { own.or(project).limit(src) }
	set.offAdmin, set.limitAdmin = off, byAdmin.limit
	return set
}

// addFlag adds the hooks of --settings. They need no approval: the person
// wrote them on the command line, and the server takes them from nobody else.
// A settings file's disableAllHooks counts unless the flag has its own.
func (set *Set) addFlag(s *config.Settings, off, offByFile bool) {
	if s == nil {
		return
	}
	if own, _ := boolSetting(s.DisableAllHooks); own || len(s.DisableAllHooks) == 0 && offByFile {
		off = true
	}
	set.add(Source{Scope: config.ScopeFlag, Path: config.FlagPath}, config.HookSettings{Hooks: s.Hooks}, nil, off, approvals{}, pin.Places{})
}

// AddFlag puts the hooks of this process's own --settings in a list that a
// server made without knowing them.
func (set *Set) AddFlag() {
	if s := config.FlagSettings(); s != nil {
		managed, err := config.ReadHookSettings(config.ManagedSettingsPath())
		user, _ := config.ReadHookSettings(config.SettingsPath())
		off := set.flag("", "disableAllHooks", managed.DisableAllHooks) || set.flag("", "allowManagedHooksOnly", managed.AllowManagedHooksOnly) || config.PluginOnly(config.LockHooks)
		set.addFlag(s, off || err != nil, set.flag("", "disableAllHooks", user.DisableAllHooks))
	}
}

// FlagProblems says which hooks of this process's own --settings do not run.
func FlagProblems() []string {
	set := &Set{}
	set.AddFlag()
	var out []string
	for _, src := range set.Sources {
		if src.Status == StatusDisabled {
			return []string{"its hooks are switched off by disableAllHooks, allowManagedHooksOnly or strictPluginOnlyCustomization"}
		}
		for _, h := range src.Handlers {
			if h.State != "" {
				out = append(out, termtext.Printable(fmt.Sprintf("a %s hook does not run: %s", h.Event, h.Problem)))
			}
		}
	}
	return out
}

// add appends src, unless its file has no hooks.
func (set *Set) add(src Source, s config.HookSettings, err error, off bool, store approvals, pl pin.Places) {
	fail := func(err error) {
		src.Status, src.Error, src.Handlers = StatusUnreadable, err.Error(), []Handler{}
		set.Sources = append(set.Sources, src)
	}
	if err != nil {
		fail(err)
		return
	}
	enabled, ok := boolSetting(s.EnableHooks)
	if src.Scope != config.ScopeManaged {
		if enabled || !ok {
			set.Problems = append(set.Problems, src.Path+": enableHooks counts in the managed settings only; these hooks need an approval")
		}
		if len(s.AllowManagedHooksOnly) > 0 {
			set.Problems = append(set.Problems, src.Path+": allowManagedHooksOnly counts in the managed settings only")
		}
	}
	if len(s.Hooks) == 0 || string(s.Hooks) == "null" {
		return
	}
	canon, err := canonical(s.Hooks)
	if err != nil { // cannot happen: the file parsed
		fail(err)
		return
	}
	if src.Handlers = parse(canon); len(src.Handlers) == 0 {
		return
	}
	switch {
	case src.Scope == config.ScopeFlag:
		src.Status = StatusApproved
	case src.Scope != config.ScopeManaged:
		src.judge(canon, store, pl)
	case enabled:
		src.Status = StatusApproved
	default:
		src.Status = StatusNotEnabled
	}
	if off {
		src.Status = StatusDisabled
	}
	set.Sources = append(set.Sources, src)
}

// judge pins the source's content and compares it with the last decision.
func (s *Source) judge(canon []byte, store approvals, pl pin.Places) {
	version := 1
	for _, h := range s.Handlers {
		version = max(version, h.version())
	}
	s.Hash, s.Files = contentHash(version, s.File, canon), map[string]string{}
	for _, h := range s.Handlers {
		files, err := h.pin(pl)
		if err != nil {
			s.Status, s.Error = StatusUnreadable, err.Error()
			return
		}
		maps.Copy(s.Files, files)
		if s.Scope == config.ScopeUser {
			for _, w := range h.openEnded() {
				if note := w + " is taken from whatever project is open, so it cannot be pinned"; !slices.Contains(s.Notes, note) {
					s.Notes = append(s.Notes, note)
				}
			}
		}
	}
	s.ApprovalHash = approvalHash(s.Hash, s.Files)
	prev, known := store.find(s.Project, s.File)
	covers := version // the hooks the decision is about
	for v := 1; known && v < version; v++ {
		if prev.Hash == contentHash(v, s.File, canon) {
			covers, prev.Hash = v, s.Hash // the same text; its newer hooks still wait
			break
		}
	}
	changes := prev.changes(*s)
	switch {
	case !known:
		s.Status = StatusUnapproved
	case len(changes) > 0:
		s.Status, s.Changes = StatusChanged, changes
	case prev.Decision == Approved:
		s.Status = StatusApproved
		for i := range s.Handlers {
			if h := &s.Handlers[i]; h.version() > covers && h.State == "" {
				h.State, h.Problem = StateUnapproved, "this file was approved before OnlyBash ran "+h.newKind()+" hooks; approve it again"
			}
		}
	case prev.Decision == Denied:
		s.Status = StatusDenied
	default:
		s.Status = StatusUnapproved
	}
}

// flag reads a switch that turns hooks off. A value that is not true or
// false is reported and counts as true: the safe reading.
func (set *Set) flag(path, key string, raw []byte) bool {
	on, ok := boolSetting(raw)
	if !ok {
		set.Problems = append(set.Problems, fmt.Sprintf("%s: %s must be true or false; taken as true", path, key))
		return true
	}
	return on
}

// userPlaces resolves the user's own commands, which run in any project.
func userPlaces() pin.Places {
	home, _ := os.UserHomeDir()
	return pin.Places{Home: home, Roots: []string{home, config.Home()}}
}

// projectPlaces resolves a project's commands for a run in cwd.
func projectPlaces(dir, cwd string) pin.Places {
	home, _ := os.UserHomeDir()
	return pin.Places{Project: dir, Cwd: cwd, Home: home, Roots: []string{dir, cwd, pin.MainCheckout(pin.Resolved(dir))}}
}
