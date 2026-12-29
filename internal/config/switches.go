package config

import (
	"slices"
	"sync/atomic"

	"github.com/jymchng/onlybash/internal/envvar"
)

// Switches are settings that are on by default. Turning one off limits what
// runs may do.
type Switches struct {
	WebTools          bool // runs get web_fetch and web_search
	SpawnSessions     bool // runs get spawn_session and session_status
	AcceptRemoteSpawn bool // other hosts may start sessions here
	ProjectWorkspace  bool // runs work in the client's folder
	SubagentWorktrees bool // subagents get their own git worktree
	Workflows         bool // workflow scripts run; off with disableWorkflows
	SkillCommands     bool // a skill's !`command` lines run; off with disableSkillShellExecution
	// SessionBudgetUSD is defaultSessionBudgetUsd, 0 for none. A project's
	// file can only lower it. It also holds with an error: a broken file
	// must not lift it.
	SessionBudgetUSD float64
}

// ReadSwitches reads the switches for a run in projectDir ("" for none): from
// the user's and the managed settings, which no flag of a run leaves out, from
// the server's own folder, and from those of the project's files that sources
// names (all when empty). A project's file can turn a switch off, never on:
// an agent can write there.
//
// A file that cannot be read may turn any of them off, so with an error all
// are off (card #154).
func ReadSwitches(projectDir string, sources []string, flag ...*Settings) (Switches, error) {
	st, err := switchSettings(flag...)
	if err != nil {
		var out Switches
		if p := knownBudget.Load(); p != nil {
			out.SessionBudgetUSD = *p
		}
		if f := flagLayer(flag); f != nil {
			out.SessionBudgetUSD = lowerBudget(out.SessionBudgetUSD, f.DefaultSessionBudgetUSD)
		}
		return out, err
	}
	out := Switches{WebTools: true, SpawnSessions: true, AcceptRemoteSpawn: !envvar.Truthy("ONLYBASH_REFUSE_REMOTE_SPAWN"),
		ProjectWorkspace: true, SubagentWorktrees: true, SkillCommands: true, Workflows: !envvar.Truthy("ONLYBASH_DISABLE_WORKFLOWS")}
	out.narrow(st)
	if projectDir == "" {
		return out, nil
	}
	shared, local := projectSettingsPaths(projectDir)
	for _, f := range []struct{ source, path string }{{SourceProject, shared}, {SourceLocal, local}} {
		if len(sources) > 0 && !slices.Contains(sources, f.source) || samePath(f.path, SettingsPath()) {
			continue
		}
		own, err := settledLayer(f.path, settleTries)
		if err != nil {
			return Switches{SessionBudgetUSD: out.SessionBudgetUSD}, err
		}
		own.withoutSwitches(flagLayer(flag))
		out.narrow(own)
	}
	return out, nil
}

// withoutSwitches drops from a project's file the switches the run's own
// --settings, which goes before it, decides.
func (s *Settings) withoutSwitches(flag *Settings) {
	if flag == nil {
		return
	}
	for own, v := range map[**bool]*bool{
		&s.WebTools: flag.WebTools, &s.SpawnSessions: flag.SpawnSessions, &s.ProjectWorkspace: flag.ProjectWorkspace,
		&s.SubagentWorktrees: flag.SubagentWorktrees, &s.DisableSkillShellExecution: flag.DisableSkillShellExecution,
		&s.DisableWorkflows: flag.DisableWorkflows, &s.EnableWorkflows: flag.EnableWorkflows,
	} {
		if v != nil {
			*own = nil
		}
	}
	if flag.DefaultSessionBudgetUSD > 0 {
		s.DefaultSessionBudgetUSD = 0
	}
}

// narrow turns off what st turns off.
func (w *Switches) narrow(st *Settings) {
	for on, v := range map[*bool]*bool{
		&w.WebTools: st.WebTools, &w.SpawnSessions: st.SpawnSessions, &w.AcceptRemoteSpawn: st.AcceptRemoteSpawn,
		&w.ProjectWorkspace: st.ProjectWorkspace, &w.SubagentWorktrees: st.SubagentWorktrees,
	} {
		if v != nil && !*v {
			*on = false
		}
	}
	if v := st.DisableSkillShellExecution; v != nil && *v {
		w.SkillCommands = false
	}
	if v, own := st.DisableWorkflows, st.EnableWorkflows; v != nil && *v || own != nil && !*own {
		w.Workflows = false
	}
	w.SessionBudgetUSD = lowerBudget(w.SessionBudgetUSD, st.DefaultSessionBudgetUSD)
}

// WorkflowSize is workflowSizeGuideline for a run in projectDir, "" for none.
func WorkflowSize(projectDir string, flag ...*Settings) string {
	paths := []string{SettingsPath()}
	if projectDir != "" {
		shared, local := projectSettingsPaths(projectDir)
		paths = append(paths, shared, local)
	}
	size := ""
	for _, p := range append(withFlag(paths, flag), ManagedSettingsPath()) {
		if s, err := readLayerOr(p, flag, readKnown); err == nil && s.WorkflowSizeGuideline != "" {
			size = s.WorkflowSizeGuideline
		}
	}
	return size
}

// lowerBudget is the lower of two budgets; one that is not positive is none.
func lowerBudget(a, b float64) float64 {
	if b > 0 && (a <= 0 || b < a) {
		return b
	}
	return a
}

// narrowSwitches drops from a project's layer the switches that would turn on
// what lower, the layers below it, turns off, and returns their keys.
func (s *Settings) narrowSwitches(lower *Settings) []string {
	var keys []string
	for _, f := range []struct {
		key   string
		own   **bool
		below *bool
	}{
		{"webTools", &s.WebTools, lower.WebTools}, {"spawnSessions", &s.SpawnSessions, lower.SpawnSessions},
		{"acceptRemoteSpawn", &s.AcceptRemoteSpawn, lower.AcceptRemoteSpawn},
		{"projectWorkspace", &s.ProjectWorkspace, lower.ProjectWorkspace},
		{"subagentWorktrees", &s.SubagentWorktrees, lower.SubagentWorktrees}, {"enableWorkflows", &s.EnableWorkflows, lower.EnableWorkflows},
	} {
		if *f.own != nil && **f.own && f.below != nil && !*f.below {
			*f.own = nil
			keys = append(keys, f.key)
		}
	}
	for _, f := range []struct {
		key        string
		own, below **bool
	}{
		{"disableSkillShellExecution", &s.DisableSkillShellExecution, &lower.DisableSkillShellExecution},
		{"disableWorkflows", &s.DisableWorkflows, &lower.DisableWorkflows},
	} {
		if own, below := *f.own, *f.below; own != nil && !*own && below != nil && *below {
			*f.own = nil
			keys = append(keys, f.key)
		}
	}
	return keys
}

// switchProblem is the error the switches were last off for. The next read
// does not wait again for a file that is known to be broken.
var switchProblem atomic.Pointer[string]

// knownBudget is the budget of the last settings that could be read.
var knownBudget atomic.Pointer[float64]

func switchSettings(flag ...*Settings) (*Settings, error) {
	read := func(tries int) (*Settings, error) {
		return loadSettings(func(path string) (*Settings, error) { return settledLayer(path, tries) }, flag...)
	}
	st, err := read(1)
	if err != nil {
		if known := switchProblem.Load(); known != nil && *known == err.Error() {
			return nil, err
		}
		st, err = read(settleTries) // it may just be being saved
	}
	if err != nil {
		text := err.Error()
		switchProblem.Store(&text)
		return nil, err
	}
	switchProblem.Store(nil)
	if f := flagLayer(flag); f == nil || f.DefaultSessionBudgetUSD == 0 { // one conversation's is not the others'
		knownBudget.Store(&st.DefaultSessionBudgetUSD)
	}
	return st, nil
}

// SwitchProblem says for a person why the switches are off although no file
// that can be read says so, or "".
func SwitchProblem() string {
	_, err := switchSettings()
	if err == nil {
		return ""
	}
	return "webTools, spawnSessions, acceptRemoteSpawn and subagentWorktrees count as off, and no command in a skill runs, because a settings file that may say so cannot be read: " +
		err.Error() + ". Correct the file; `onlybash config check` shows what is wrong"
}
