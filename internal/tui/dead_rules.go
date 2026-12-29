package tui

import (
	"os"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/agentdefs"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/rulecheck"
	"github.com/jymchng/onlybash/internal/termtext"
)

// DeadRule is a deny or ask rule that can never match (card #135), or another
// restriction that has no effect (card #393).
type DeadRule struct {
	List string // deny or ask; "" for what is no rule
	Text string // the rule, where it is, why, and the likely right spelling
}

// maxDeadRules bounds the dead rules shown at once; onlybash config check
// lists them all.
const maxDeadRules = 5

// RuleSources say which rules apply to a conversation.
type RuleSources struct {
	Dir     string   // the project
	Setting string   // --setting-sources
	Bare    bool     // --bare: no settings or agent files
	Remote  bool     // a server that reads its own files, not those here
	Deny    []string // --disallowedTools
}

// DeadRules finds the rules that can never match in the settings files, the
// flags and the agent files.
func DeadRules(from RuleSources) []DeadRule {
	var out []DeadRule
	add := func(list, rule, where, why string) {
		if why != "" {
			short := []rune(rule)
			if len(short) > 80 {
				short = append(short[:79], '…')
			}
			out = append(out, DeadRule{List: list, Text: strings.ToUpper(list[:1]) + list[1:] + " rule " +
				termtext.Printable(string(short)+" in "+where+" "+why)})
		}
	}
	files := !from.Bare && !from.Remote
	var sources []string
	for _, s := range strings.Split(from.Setting, ",") {
		if s = strings.TrimSpace(s); s != "" {
			sources = append(sources, s)
		}
	}
	if files {
		for _, r := range config.PermissionRules(from.Dir, sources) {
			add(r.List, r.Rule, r.Path, rulecheck.Explain(r.List, r.Rule))
		}
	}
	if !files {
		for _, r := range config.FlagRules() { // the settings files are not read, --settings is
			add(r.List, r.Rule, r.Path, rulecheck.Explain(r.List, r.Rule))
		}
	}
	limits := config.Limits(files, sources)
	if files {
		limits = append(limits, hooks.FileHooks(hooks.Load(from.Dir, sources))...)
	}
	for _, l := range limits {
		out = append(out, DeadRule{Text: termtext.Printable(l)})
	}
	for _, r := range from.Deny {
		add("deny", r, "--disallowedTools", rulecheck.Explain("deny", r))
	}
	if !files {
		return out
	}
	st, err := config.LoadSettings()
	if err != nil || st.AgentDefinitions != nil && !*st.AgentDefinitions {
		return out
	}
	on, _ := config.Plugins(from.Dir)
	roots := slices.DeleteFunc(append(config.AgentRoots(from.Dir), agentdefs.PluginRoots(on)...), func(r agentdefs.Root) bool {
		return len(sources) > 0 && r.Scope != agentdefs.ScopePlugin && r.Scope != agentdefs.ScopeManaged && !slices.Contains(sources, string(r.Scope))
	})
	for _, d := range agentdefs.Discover(roots).Definitions {
		for _, w := range d.DeadRules() {
			out = append(out, DeadRule{List: "deny", Text: termtext.Printable(i18n.F("In the agent file %s, disallowedTools %s", d.Path, w))})
		}
	}
	return out
}

// DeadRuleLines are the texts of dead, at most a few, and then how to see
// the rest.
func DeadRuleLines(dead []DeadRule) []string {
	var out []string
	for i, d := range dead {
		if i == maxDeadRules {
			return append(out, i18n.T("There is more that has no effect. To see it all: onlybash config check"))
		}
		out = append(out, d.Text)
	}
	return out
}

// deadRules are this conversation's dead rules of one list.
func (m *model) deadRules(list string) []DeadRule {
	dir, _ := os.Getwd()
	all := DeadRules(RuleSources{Dir: dir, Setting: m.opts.SettingSources, Bare: m.opts.Bare, Remote: m.opts.RemoteServer, Deny: m.opts.DisallowedTools})
	return slices.DeleteFunc(all, func(d DeadRule) bool { return list != "" && d.List != list })
}

func warningRows(st *styles, text string, width int) string {
	var b textBuilder
	for _, l := range wrapText("⚠ "+text, max(20, width-4)) {
		b.WriteString("  " + st.yellow.Render(l) + "\n")
	}
	return b.String()
}
