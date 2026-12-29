package hooks

import (
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/jymchng/onlybash/internal/agentdefs"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/pin"
	"github.com/jymchng/onlybash/internal/skills"
)

// Hooks in the header of a skill or an agent file (card #410). A skill's run
// from its first use to the end of the conversation, an agent's while it runs.

// What a Source belongs to, when it is no settings file.
const (
	KindSkill = "skill"
	KindAgent = "agent"
)

// FromFile has the hooks of one skill or agent file.
type FromFile struct {
	Kind, Name, Path string
	Project          bool            // the file is a project's, not the person's own
	Hooks            json.RawMessage // nil when Err says why they cannot be read
	Err              string
	Managed          bool   // the administrator's: no approval
	Added            string // the folder of --add-dir that has it
	Plugin           bool   // a plugin's
}

// SkillHooks are those of the skills that can be used.
func SkillHooks(list []skills.Skill) (out []FromFile) {
	for _, s := range list {
		if (s.Hooks != nil || s.HooksError != "") && s.Enabled() {
			path := s.File
			if path == "" {
				path = filepath.Join(s.Dir, skills.FileName)
			}
			out = append(out, FromFile{KindSkill, s.Name, path, s.Scope == skills.ScopeProject, s.Hooks, s.HooksError, s.Scope == skills.ScopeManaged, s.Added, s.Scope == skills.ScopePlugin})
		}
	}
	return out
}

// AgentHooks are those of the agent files.
func AgentHooks(list []agentdefs.Definition) (out []FromFile) {
	for _, d := range list {
		if d.Hooks != nil || d.HooksError != "" {
			out = append(out, FromFile{KindAgent, d.Name, d.Path, d.Scope == agentdefs.ScopeProject, d.Hooks, d.HooksError, d.Scope == agentdefs.ScopeManaged, d.Added, d.Scope == agentdefs.ScopePlugin})
		}
	}
	return out
}

// LoadAll is Load with the hooks of every skill and agent file for the folder.
func LoadAll(projectDir string) *Set {
	set := Load(projectDir, nil)
	found, _ := skills.Discover(config.SkillRoots(projectDir))
	overrides, err := config.SkillOverrides(projectDir)
	if err == nil {
		set.AddFiles(SkillHooks(skills.ApplyOverrides(found, overrides)))
	}
	if st, err := config.LoadSettings(); err == nil && (st.AgentDefinitions == nil || *st.AgentDefinitions) {
		set.AddFiles(AgentHooks(agentdefs.Discover(config.AgentRoots(projectDir)).Definitions))
	}
	return set
}

// AddFiles adds the hooks of skill and agent files, with what the person
// decided about each. A project's file needs a trusted folder besides.
func (set *Set) AddFiles(list []FromFile) {
	if len(list) == 0 {
		return
	}
	store, err := readStore()
	if err != nil {
		store = approvals{} // Load named the problem
	}
	for _, f := range list {
		// A folder of --add-dir answers for itself: its hooks are approved
		// there, and it is trusted there.
		dir := cmp.Or(f.Added, set.dir)
		src := Source{Scope: config.ScopeUser, Kind: f.Kind, Name: f.Name, Path: f.Path, Project: userProject, File: homePath(f.Path)}
		off, pl, limit, hooks := set.offUser || set.locked && !f.Plugin, userPlaces(), set.limit, config.HookSettings{Hooks: f.Hooks}
		if f.Managed {
			src.Scope, src.Project, src.File = config.ScopeManaged, "", filepath.ToSlash(f.Path)
			off, limit, hooks.EnableHooks = set.offAdmin, set.limitAdmin, json.RawMessage("true")
		} else if f.Project {
			if dir == "" || !set.useProject {
				continue
			}
			rel, err := filepath.Rel(dir, f.Path)
			if err != nil {
				rel = f.Path
			}
			src.Scope, src.Project, src.File, src.Added = config.ScopeProject, pin.MainCheckout(pin.Resolved(dir)), filepath.ToSlash(rel), f.Added
			off, pl = off || set.offProject, projectPlaces(dir, dir)
		} else if !set.useUser {
			continue
		}
		if f.Err != "" {
			src.Status, src.Error, src.Handlers = StatusUnreadable, f.Err, []Handler{}
			set.Sources = append(set.Sources, src)
			continue
		}
		before := len(set.Sources)
		set.add(src, hooks, nil, off, store, pl)
		if len(set.Sources) == before {
			continue
		}
		added := &set.Sources[before]
		if f.Project && added.Status == StatusApproved && !config.TrustedRepository(dir) {
			added.Status = StatusUntrusted
		}
		limit(added)
	}
}

// homePath is a path as a person writes it, "~/…" in the home folder.
func homePath(path string) string {
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if rel, err := filepath.Rel(home, path); err == nil && filepath.IsLocal(rel) {
			return "~/" + filepath.ToSlash(rel)
		}
	}
	return filepath.ToSlash(path)
}

// Subagent makes the Stop hooks of agent files SubagentStop hooks, which is
// what happens when a subagent ends.
func (set *Set) Subagent() {
	for i := range set.Sources {
		if src := &set.Sources[i]; src.Kind == KindAgent {
			for j := range src.Handlers {
				if h := &src.Handlers[j]; h.Event == Stop {
					h.Event = SubagentStop
				}
			}
		}
	}
}

// Skill is the source with a skill's hooks, nil without any.
func (set *Set) Skill(name string) *Source {
	for i := range set.Sources {
		if src := &set.Sources[i]; src.Kind == KindSkill && strings.EqualFold(src.Name, name) {
			return src
		}
	}
	return nil
}

// InUse has the skills that conversations use, whose hooks run, and the once
// hooks that ran.
type InUse struct {
	// Load and Save keep a conversation's part where a restart finds it.
	Load func(session string) (keys []string, ok bool)
	Save func(session string, keys []string)

	mu   sync.Mutex
	used map[string][]string // by session: paths, and keys of once hooks
}

func (u *InUse) ofLocked(session string) []string {
	keys, ok := u.used[session]
	if !ok && u.Load != nil {
		if keys, ok = u.Load(session); ok {
			u.setLocked(session, keys)
		}
	}
	return keys
}

func (u *InUse) setLocked(session string, keys []string) {
	if u.used == nil {
		u.used = map[string][]string{}
	}
	u.used[session] = keys
}

func (u *InUse) mark(session, key string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	keys := u.ofLocked(session)
	if slices.Contains(keys, key) {
		return
	}
	keys = append(slices.Clip(keys), key)
	u.setLocked(session, keys)
	if u.Save != nil {
		u.Save(session, keys)
	}
}

// Has reports whether a skill's file is in use in a conversation, or a once
// hook ran.
func (u *InUse) Has(session, key string) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return slices.Contains(u.ofLocked(session), key)
}

// Use begins the hooks of a skill's file in a conversation.
func (u *InUse) Use(session, path string) { u.mark(session, path) }

// Any reports whether the conversation uses a skill with hooks.
func (u *InUse) Any(session string) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return len(u.ofLocked(session)) > 0
}

// End forgets a conversation that ended.
func (u *InUse) End(session string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if len(u.ofLocked(session)) > 0 && u.Save != nil {
		u.Save(session, nil)
	}
	delete(u.used, session)
}

// onceKey names the hook at place i of a skill's file, as it was approved.
func onceKey(src *Source, i int) string { return fmt.Sprintf("%s\n%s\n%d", src.Path, src.Hash, i) }

// runsNow reports whether the source's hook at place i can run in this
// conversation now.
func (r *Runner) runsNow(src *Source, i int) bool {
	return src.Kind != KindSkill || r.InUse.Has(r.Session, src.Path) &&
		!(src.Handlers[i].Once && r.InUse.Has(r.Session, onceKey(src, i)))
}

// ranWell takes a once hook out after a run that succeeded. In settings and
// agent files once does nothing, as in Claude Code.
func (r *Runner) ranWell(j job) {
	if j.h.Once && j.src.Kind == KindSkill {
		r.InUse.mark(r.Session, onceKey(j.src, j.at))
	}
}

// Find is the source that a person names by its file: as `hooks list` does, or
// by a path from dir.
func (set *Set) Find(file, dir string) *Source {
	path := file
	if !filepath.IsAbs(path) {
		path = filepath.Join(dir, path)
	}
	i := slices.IndexFunc(set.Sources, func(s Source) bool {
		return s.Kind != "" && (s.File == file || filepath.Clean(s.Path) == filepath.Clean(path))
	})
	if i < 0 {
		return nil
	}
	return &set.Sources[i]
}

// HowTo is what a person does so that the source's hooks run.
func HowTo(src Source) string {
	how := "onlybash hooks list"
	switch {
	case src.Status == StatusUntrusted && src.Added != "":
		return config.TrustCommand(src.Added)
	case src.Status == StatusUntrusted:
		how = "onlybash trust"
	case src.Pending():
		how = ApproveCommand(src)
	}
	if src.Added != "" {
		how = "cd " + shellQuote(src.Added) + " && " + how
	}
	return how
}
