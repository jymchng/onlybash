package hooks

import (
	"path/filepath"
	"strings"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/plugins"
)

// ScopePlugin is the Scope of a plugin's hooks (PRD-069).
const ScopePlugin = "plugin"

// addPlugins appends the hooks of the installed plugins that are on. off is
// disableAllHooks or allowManagedHooksOnly; a project's own disableAllHooks
// does not count, as for the person's other hooks.
func (set *Set) addPlugins(projectDir string, user, project, off bool) {
	list, err := config.PluginHookSources(projectDir, user, project)
	if err != nil {
		set.Sources = append(set.Sources, Source{Scope: ScopePlugin, Path: config.PluginStore().Root,
			Status: StatusUnreadable, Error: err.Error(), Handlers: []Handler{}})
		return
	}
	for _, p := range list {
		base := Source{Scope: ScopePlugin, Plugin: p.ID, Path: p.Root, Hash: p.Hash, Status: StatusApproved, Handlers: []Handler{}, verify: p.Verify, version: max(p.Version, 3)}
		if p.Err != nil {
			base.Status, base.Error = StatusChanged, p.Err.Error()
		}
		if off {
			base.Status = StatusDisabled
		}
		if p.Err != nil {
			set.Sources = append(set.Sources, base)
		}
		set.addPlugin(base, p.Sources)
	}
}

// AddPluginDirs lists the hooks of --plugin-dir folders. They do not run:
// the folder is used as it is, so nothing pins what a person would approve.
func (set *Set) AddPluginDirs(list []*plugins.Plugin) {
	for _, p := range list {
		set.addPlugin(Source{Scope: ScopePlugin, Plugin: p.ID, Path: p.Root, Status: StatusUnapproved,
			Error: "hooks of a --plugin-dir folder do not run; install the plugin to approve them"}, p.Hooks)
	}
}

func (set *Set) addPlugin(base Source, list []plugins.HookSource) {
	for _, h := range list {
		src := base
		if strings.HasSuffix(h.File, ".json") {
			src.Path = filepath.Join(base.Path, filepath.FromSlash(h.File))
		}
		canon, err := canonical(h.Hooks)
		if err != nil { // cannot happen: the plugin loaded
			continue
		}
		if src.Handlers = parse(canon); len(src.Handlers) == 0 {
			continue
		}
		for i := range src.Handlers {
			if x := &src.Handlers[i]; x.State == "" {
				if strings.Contains(string(encode([]any{x.Line(), x.headers})), "${user_config.") {
					x.State, x.Problem = StateUnsupported, "it uses a plugin option, which OnlyBash does not have"
				} else if base.version > 0 && x.version() > base.version {
					x.State, x.Problem = StateUnapproved, "the plugin was approved before OnlyBash ran "+x.newKind()+" hooks; to read and approve it again: onlybash plugin update "+src.Plugin
				}
			}
		}
		src.env = h.Env
		set.Sources = append(set.Sources, src)
	}
}
