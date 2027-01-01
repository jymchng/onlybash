package tui

// The /permissions dialog, after Claude Code's (research/claude-code-agent-ux/
// screenshots/cc-permissions-dialog.txt):
//
//	▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔
//	  Permissions  Recently blocked   Allow   Ask   Deny   Workspace   Auto mode
//	  OnlyBash won't ask for these.
//	  ⌕ type to search
//	  ❯ Add a new rule…
//	    Bash(ls:*)
//	  ↓ to navigate · ←/→ to switch · / to search · esc to close
//
// Typing searches; ↓ moves into the list; enter on "Add a new rule…" asks
// for the rule and then where to save it; enter on a rule offers to delete
// it. Closing writes what changed to the transcript. The Auto mode tab
// (auto_rules_tab.go) is there while auto mode can be used.

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/i18n"
)

var allPermTabs = []string{i18n.Mark("Recently blocked"), i18n.Mark("Allow"), i18n.Mark("Ask"), i18n.Mark("Deny"), i18n.Mark("Workspace"), i18n.Mark("Auto mode")}

const (
	permTabBlocked = iota
	permTabAllow
	permTabAsk
	permTabDeny
	permTabWorkspace
	permTabAuto
)

// scopeCLI marks rules from --allowed-tools / --disallowed-tools.
const scopeCLI = "cli"

// permBlock is a tool call a rule or the sandbox refused.
type permBlock struct {
	_             [0]func()
	label, reason string
	at            time.Time
}

// maxPermBlocks bounds "Recently blocked".
const maxPermBlocks = 20

type permSheet struct {
	tab     int
	sel     int  // row of the tab's list; 0 is "Add a new rule…" / "Add directory…"
	focus   bool // ↓ moved into the list; otherwise typing searches
	search  string
	form    *permForm
	confirm *permConfirm
	changes []string // written to the transcript on close
	failed  string   // the last change that could not be saved
	// unread names the settings files whose rules are missing from the
	// lists, and why.
	unread []string
	dead   []DeadRule // rules that can never match
	// blocks is what auto mode blocked; approve marks rows to approve when
	// the dialog closes, true for those the agent is told to retry.
	blocks  []core.AutoBlock
	approve map[string]bool
	discard bool // ctrl+c pressed once
}

// permForm adds a rule (then asks where to save it) or a directory.
type permForm struct {
	_      [0]func()
	dir    bool
	auto   bool   // an entry for auto mode: first the list, then its text
	list   string // allow, ask or deny
	input  string
	rule   string // entered: now choosing where to save it
	choice int
	err    string
}

// permConfirm asks before deleting a rule or removing a directory.
type permConfirm struct {
	rule config.PermissionRule
	dir  string
	yes  bool // the selection; "No, cancel" first
}

// openPermissions opens the dialog on the Allow tab.
func (m *model) openPermissions() tea.Cmd {
	m.permPanel = &permSheet{tab: permTabAllow, unread: unreadSettings(), dead: m.deadRules("")}
	m.menuOpen, m.mentionOpen = false, false
	return m.loadAutoBlocks(false)
}

// unreadSettings is one line for each settings file that cannot be read: its
// rules are missing from the lists, which must not look like "no rules".
func unreadSettings() []string {
	var out []string
	for _, p := range config.SettingsPaths() {
		data, err := config.ReadSettingsFile(p)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err == nil {
			err = config.CheckSettingsFile(p, data)
		}
		if err != nil {
			out = append(out, i18n.F("Rules in %s are not shown, the file cannot be read: %s. Correct it (onlybash config check), then ctrl+r.", p, rootCause(err)))
		}
	}
	return out
}

func permList(tab int) string {
	switch tab {
	case permTabAllow:
		return "allow"
	case permTabAsk:
		return "ask"
	case permTabDeny:
		return "deny"
	}
	return ""
}

// ruleSources are the settings files whose rules apply here besides the
// managed ones, as the server's ruleSources.
func (m *model) ruleSources() []string {
	if m.opts.Bare {
		return []string{"none"}
	}
	var sources []string
	for _, s := range strings.Split(m.opts.SettingSources, ",") {
		if s = strings.TrimSpace(s); s != "" {
			sources = append(sources, s)
		}
	}
	return sources
}

// permRules lists the rules of one list that apply here: the settings
// files', then this conversation's flags.
func (m *model) permRules(list string) []config.PermissionRule {
	dir, _ := os.Getwd()
	sources := m.ruleSources()
	var out []config.PermissionRule
	seen := map[string]bool{}
	for _, r := range config.PermissionRules(dir, sources) {
		if r.Scope == config.ScopeFlag {
			r.Scope = scopeCLI
		}
		if r.List == list {
			out, seen[r.Rule] = append(out, r), true
		}
	}
	var flags []string
	switch list {
	case "allow":
		if !config.ManagedOnly().AllowManagedPermissionRulesOnly {
			flags = m.flagRules("allowed_tools", m.opts.AllowedTools)
		}
	case "deny":
		flags = m.flagRules("disallowed_tools", m.opts.DisallowedTools)
	}
	for _, f := range flags {
		if !seen[f] {
			out, seen[f] = append(out, config.PermissionRule{List: list, Rule: f, Scope: scopeCLI}), true
		}
	}
	return out
}

// permRows is the current tab's list: for a rules tab the rules (filtered
// by the search), after "Add a new rule…" when not searching; for Workspace
// "Add directory…" and the directories added this session.
func (m *model) permRows() (rules []config.PermissionRule, dirs []string, hasAdd bool) {
	s := m.permPanel
	switch s.tab {
	case permTabWorkspace:
		return nil, m.opts.AddDirs, true
	case permTabBlocked:
		return nil, nil, false
	}
	all := m.autoEntries()
	if s.tab != permTabAuto {
		all = m.permRules(permList(s.tab))
	}
	if s.search == "" {
		return all, nil, true
	}
	q := strings.ToLower(s.search)
	for _, r := range all {
		if strings.Contains(strings.ToLower(r.Rule), q) {
			rules = append(rules, r)
		}
	}
	return rules, nil, false
}

func (m *model) permRowCount() int {
	if m.permPanel.tab == permTabBlocked {
		return len(m.blockRows())
	}
	rules, dirs, add := m.permRows()
	n := len(rules) + len(dirs)
	if add {
		n++
	}
	return n
}

// handlePermissionsKey drives the dialog.
func (m *model) handlePermissionsKey(msg tea.KeyMsg) tea.Cmd {
	s := m.permPanel
	key := msg.String()
	if s.confirm != nil {
		m.permConfirmKey(key)
		return nil
	}
	if s.form != nil {
		m.permFormKey(msg)
		return nil
	}
	n := m.permRowCount()
	discard := s.discard
	s.discard = false
	switch key {
	case "ctrl+c":
		// Twice: close without the approvals marked in this visit.
		if s.discard = !discard; discard {
			s.approve = nil
			return m.closePermissions()
		}
		return nil
	case "a":
		if s.tab == permTabBlocked {
			m.ruleFromBlock()
			return nil
		}
	case "r":
		if s.tab == permTabBlocked {
			m.markBlock(true)
			return nil
		}
	case "esc":
		if s.search != "" {
			s.search, s.sel = "", 0
			return nil
		}
		return m.closePermissions()
	case "left", "right":
		d := 1
		if key == "left" {
			d = len(m.permTabs()) - 1
		}
		s.tab = (s.tab + d) % len(m.permTabs())
		s.sel, s.focus, s.search, s.failed = 0, false, "", ""
		return nil
	case "down":
		if n == 0 {
			return nil
		}
		if !s.focus {
			s.focus = true
		} else if s.sel < n-1 {
			s.sel++
		}
		return nil
	case "up":
		if s.sel > 0 {
			s.sel--
		} else {
			s.focus = false
		}
		return nil
	case "enter":
		if (s.focus || s.search != "") && n > 0 {
			m.permSelect()
		}
		return nil
	case "/":
		if s.tab != permTabBlocked && s.tab != permTabWorkspace && (s.focus || s.search == "") { // else it is part of what is searched
			s.focus = false
			return nil
		}
	case "backspace":
		if r := []rune(s.search); len(r) > 0 {
			s.search, s.sel = string(r[:len(r)-1]), 0
		}
		return nil
	}
	if s.tab == permTabBlocked || s.tab == permTabWorkspace {
		return nil
	}
	if msg.Type == tea.KeyRunes || msg.Type == tea.KeySpace {
		s.search += typedLine(msg.Runes)
		if msg.Type == tea.KeySpace && len(msg.Runes) == 0 {
			s.search += " "
		}
		s.sel, s.focus = 0, false
	}
	return nil
}

// permSelect acts on the selected row.
func (m *model) permSelect() {
	s := m.permPanel
	if s.tab == permTabBlocked {
		m.markBlock(false)
		return
	}
	rules, dirs, add := m.permRows()
	i := s.sel
	if add {
		if i == 0 {
			s.form = &permForm{dir: s.tab == permTabWorkspace, auto: s.tab == permTabAuto, list: permList(s.tab)}
			return
		}
		i--
	}
	switch {
	case i < len(rules):
		s.confirm = &permConfirm{rule: rules[i]}
	case i-len(rules) < len(dirs):
		s.confirm = &permConfirm{dir: dirs[i-len(rules)]}
	}
}

// permScopes are where a new rule of list can be saved. A committed
// project file's allow rules do not apply (config.TaskPermissions), so it
// is offered for ask and deny only.
func permScopes(list string) []string {
	if list == "allow" {
		return []string{config.ScopeLocal, config.ScopeUser}
	}
	return []string{config.ScopeLocal, config.ScopeProject, config.ScopeUser}
}

func (m *model) permFormKey(msg tea.KeyMsg) {
	s := m.permPanel
	f := s.form
	key := msg.String()
	if f.auto && f.list == "" {
		m.autoListKey(key)
		return
	}
	if f.rule != "" { // choosing where to save
		scopes := permScopes(f.list)
		switch key {
		case "esc":
			s.form = nil
		case "up":
			f.choice = max(0, f.choice-1)
		case "down":
			f.choice = min(len(scopes)-1, f.choice+1)
		case "1", "2", "3":
			if k := int(key[0] - '1'); k < len(scopes) {
				f.choice = k
				m.permSave()
			}
		case "enter":
			m.permSave()
		}
		return
	}
	switch key {
	case "esc":
		s.form = nil
	case "enter":
		in := strings.TrimSpace(f.input)
		if in == "" {
			return
		}
		if f.dir {
			abs, added, err := m.addDir(in)
			switch {
			case err != nil:
				f.err = err.Error()
				return
			case added:
				s.changes = append(s.changes, i18n.F("Added %s as a working directory for this session", abs))
			}
			s.form = nil
			return
		}
		if f.auto {
			m.saveAutoEntry(in)
			return
		}
		if err := checkPermRule(in); err != nil {
			f.err = err.Error()
			return
		}
		f.rule, f.err = in, ""
	case "backspace":
		if r := []rune(f.input); len(r) > 0 {
			f.input = string(r[:len(r)-1])
		}
	default:
		if msg.Type == tea.KeyRunes {
			f.input += typedLine(msg.Runes)
		} else if msg.Type == tea.KeySpace {
			f.input += " "
		}
	}
}

// checkPermRule accepts Claude Code's rule form: a tool name, optionally
// followed by a specifier in parentheses.
func checkPermRule(rule string) error {
	name, spec, hasSpec := strings.Cut(rule, "(")
	if name == "" || strings.ContainsAny(name, " )") {
		return errs.Errorf("a rule is a tool name, optionally followed by a specifier in parentheses, e.g. Bash(ls *)")
	}
	if hasSpec && (!strings.HasSuffix(spec, ")") || strings.TrimSuffix(spec, ")") == "") {
		return errs.Errorf("close the specifier: %s(…)", name)
	}
	return nil
}

func (m *model) permSave() {
	s := m.permPanel
	f := s.form
	scope := permScopes(f.list)[f.choice]
	dir, _ := os.Getwd()
	changed, err := config.EditPermissionRule(config.PermissionScopePath(dir, scope), f.list, f.rule, true)
	if err != nil {
		f.err = i18n.T("Not saved. ") + m.errText(err, i18n.T("press enter."))
		return
	}
	if changed {
		s.changes = append(s.changes, i18n.F("Added %s rule %s", f.list, f.rule))
		s.dead = m.deadRules("")
	}
	s.form = nil
}

func (m *model) permConfirmKey(key string) {
	s := m.permPanel
	c := s.confirm
	fixed := c.dir == "" && (c.rule.Scope == config.ScopeManaged || c.rule.Scope == scopeCLI)
	switch key {
	case "esc":
		s.confirm = nil
	case "up", "down":
		c.yes = !c.yes
	case "enter":
		if fixed || !c.yes {
			s.confirm = nil
			return
		}
		if c.dir != "" {
			kept := m.opts.AddDirs[:0:0]
			for _, d := range m.opts.AddDirs {
				if d != c.dir {
					kept = append(kept, d)
				}
			}
			m.opts.AddDirs = kept
			s.changes = append(s.changes, i18n.F("Removed %s from the working directories", c.dir))
		} else {
			remove := func() (bool, error) { return config.EditPermissionRule(c.rule.Path, c.rule.List, c.rule.Rule, false) }
			said := i18n.T("Deleted %s rule %s")
			if s.tab == permTabAuto {
				remove = func() (bool, error) { return config.EditAutoModeEntry(c.rule.List, c.rule.Rule, false) }
				said = i18n.T("Deleted auto mode %s entry %s")
			}
			changed, err := remove()
			if err != nil {
				s.failed = i18n.F("Could not delete %s. ", c.rule.Rule) + m.errText(err, "")
			} else if changed {
				s.failed = ""
				s.dead = m.deadRules("")
				s.changes = append(s.changes, fmt.Sprintf(said, c.rule.List, c.rule.Rule))
			}
		}
		s.confirm = nil
		s.sel = min(s.sel, max(0, m.permRowCount()-1))
	}
}

// closePermissions closes the dialog; what changed goes to the transcript
// (nothing when nothing changed, as the reference), and approvals to the
// daemon.
func (m *model) closePermissions() tea.Cmd {
	s := m.permPanel
	m.permPanel = nil
	if len(s.changes) > 0 {
		m.sessionReply("/permissions", strings.Join(s.changes, "\n"), false)
	}
	return m.sendApprovals(s)
}

// recordPermBlock notes a tool call refused by a rule or the sandbox.
func (m *model) recordPermBlock(label, summary string) {
	reason := strings.TrimSpace(strings.TrimPrefix(summary, "Error:"))
	if i := strings.Index(reason, ". "); i > 0 {
		reason = reason[:i+1]
	}
	m.permBlocks = append([]permBlock{{label: label, reason: reason, at: time.Now()}}, m.permBlocks...)
	if len(m.permBlocks) > maxPermBlocks {
		m.permBlocks = m.permBlocks[:maxPermBlocks]
	}
}

// isPermBlock reports whether a failed tool result is a refusal.
func isPermBlock(summary string) bool {
	return strings.Contains(summary, "has been denied by the rule") || strings.Contains(summary, "denied by sandbox")
}

// ruleDescription says what a rule matches, as the reference's dialogs do.
func ruleDescription(rule string) string {
	name, spec, ok := strings.Cut(rule, "(")
	spec = strings.TrimSuffix(spec, ")")
	switch {
	case !ok:
		return i18n.F("Any use of the %s tool", name)
	case name == "Bash" && (strings.HasSuffix(spec, ":*") || strings.HasSuffix(spec, " *")):
		return i18n.F("Bash commands that start with %s", strings.TrimSuffix(strings.TrimSuffix(spec, ":*"), " *"))
	case name == "Bash":
		return i18n.F("The Bash command %s", spec)
	}
	return i18n.F("%s with %s", name, spec)
}

func scopeFrom(scope string) string {
	switch scope {
	case config.ScopeLocal:
		return i18n.T("From project local settings")
	case config.ScopeProject:
		return i18n.T("From project settings")
	case config.ScopeUser:
		return i18n.T("From user settings")
	case config.ScopeManaged:
		return i18n.T("From managed settings")
	}
	return i18n.T("From command-line arguments")
}

func scopeOption(scope string) (name, where string) {
	switch scope {
	case config.ScopeLocal:
		return i18n.T("Project settings (local)"), i18n.F("Saved in %s", config.PermissionScopeLabel(scope))
	case config.ScopeProject:
		return i18n.T("Project settings"), i18n.F("Checked in at %s", config.PermissionScopeLabel(scope))
	}
	return i18n.T("User settings"), i18n.F("Saved in %s", config.PermissionScopeLabel(scope))
}

// renderPermissionsSheet draws the dialog.
func (m *model) renderPermissionsSheet(width int) string {
	s, st := m.permPanel, m.styles
	var b textBuilder
	line := indentedLines(&b)
	b.WriteString(st.dim.Render(strings.Repeat("▔", max(1, width))) + "\n")
	pointer := pointedRows(st)
	switch {
	case s.confirm != nil && s.confirm.dir != "":
		c := s.confirm
		line(st.bold.Render(i18n.T("Remove directory from workspace?")))
		for _, l := range folderRows(c.dir, width-6) {
			line("  " + l)
		}
		for _, l := range wrapText(i18n.T("OnlyBash stops reading and editing files there in this session."), max(10, width-4)) {
			line(st.dim.Render(l))
		}
		line(pointer(c.yes, i18n.T("Yes, remove")))
		line(pointer(!c.yes, i18n.T("No, cancel")))
		line(st.dim.Render(i18n.T("enter to confirm · esc to cancel")))
		return b.String()
	case s.confirm != nil && s.tab == permTabAuto:
		m.renderAutoConfirm(width, line, pointer)
		return b.String()
	case s.form != nil && s.form.auto:
		m.renderAutoForm(width, line, pointer)
		return b.String()
	case s.confirm != nil:
		c := s.confirm
		fixed := c.rule.Scope == config.ScopeManaged || c.rule.Scope == scopeCLI
		line(st.bold.Render(i18n.F("Delete %s rule?", c.rule.List)))
		line("  " + st.bold.Render(c.rule.Rule))
		line("  " + st.dim.Render(ruleDescription(c.rule.Rule)))
		line("  " + st.dim.Render(scopeFrom(c.rule.Scope)))
		if fixed {
			line(i18n.T("This rule can't be deleted here."))
			line(st.dim.Render(i18n.T("esc to go back")))
			return b.String()
		}
		line(i18n.T("OnlyBash stops applying this rule."))
		line(pointer(c.yes, i18n.T("Yes, delete")))
		line(pointer(!c.yes, i18n.T("No, cancel")))
		line(st.dim.Render(i18n.T("enter to confirm · esc to cancel")))
		return b.String()
	case s.form != nil && s.form.dir:
		f := s.form
		line(st.bold.Render(i18n.T("Add directory to workspace")))
		line(st.dim.Render(i18n.T("OnlyBash will be able to read files in this directory and make edits when auto-accept edits is on.")))
		line(i18n.T("Directory path"))
		in := f.input
		if in == "" {
			in = st.dim.Render("../other-project")
		}
		line("> " + in)
		if f.err != "" {
			line(st.red.Render(f.err))
		}
		line(st.dim.Render(i18n.T("enter to add · esc to cancel")))
		return b.String()
	case s.form != nil && s.form.rule != "":
		f := s.form
		line(st.bold.Render(i18n.F("Add %s permission rule", f.list)))
		line("  " + st.bold.Render(f.rule))
		line("  " + st.dim.Render(ruleDescription(f.rule)))
		line(i18n.T("Where should this rule be saved?"))
		for i, sc := range permScopes(f.list) {
			name, where := scopeOption(sc)
			name += strings.Repeat(" ", max(0, 26-ansi.StringWidth(name)))
			text := fmt.Sprintf("%s%s %s", st.dim.Render(fmt.Sprintf("%d. ", i+1)), name, st.dim.Render(where))
			hit := st.hit(hitEnter, i, i == f.choice)
			if i == f.choice {
				text = st.accent.Render("❯ ") + st.dim.Render(fmt.Sprintf("%d. ", i+1)) + st.accent.Render(name) + " " + st.dim.Render(where)
				line(hit + text)
				continue
			}
			line(hit + "  " + text)
		}
		if f.err != "" {
			line(st.red.Render(f.err))
		}
		line(st.dim.Render(i18n.T("↑/↓ to navigate · enter to select · esc to cancel")))
		return b.String()
	case s.form != nil:
		f := s.form
		line(st.bold.Render(i18n.F("Add %s permission rule", f.list)))
		line(st.dim.Render(i18n.T("Permission rules are a tool name, optionally followed by a specifier in parentheses.")))
		line(i18n.T("Rule"))
		line("> " + f.input)
		if f.err != "" {
			line(st.red.Render(f.err))
		} else {
			line(st.dim.Render(i18n.T("e.g., WebFetch or Bash(ls *)")))
		}
		line(st.dim.Render(i18n.T("enter to continue · esc to cancel")))
		return b.String()
	}

	bar := st.bold.Render(i18n.T("Permissions"))
	for i, t := range m.permTabs() {
		bar += " " + tabLabel(st, i18n.Look(t), i == s.tab)
	}
	line(bar)
	switch s.tab {
	case permTabBlocked:
		m.renderBlockedTab(width, line, pointer)
		return b.String()
	case permTabWorkspace:
		dir, _ := os.Getwd()
		for _, l := range wrapText(i18n.T("OnlyBash can read files in the workspace, and make edits when auto-accept edits is on."), max(10, width-4)) {
			line(st.dim.Render(l))
		}
		if started := i18n.F("Started in:  %s", dir); lipgloss.Width(started) <= width-4 {
			line(started)
		} else {
			line(strings.TrimRight(i18n.F("Started in:  %s", ""), " "))
			for _, l := range folderRows(dir, width-6) {
				line("  " + l)
			}
		}
		line(pointer(s.sel == 0, i18n.T("Add directory…")))
		for i, d := range m.opts.AddDirs {
			rows := folderRows(d, width-6)
			line(pointer(s.focus && s.sel == i+1, rows[0]))
			for _, l := range rows[1:] {
				line("  " + l)
			}
		}
		hint := i18n.T("↓ to navigate · ←/→ to switch · esc to close")
		if s.focus {
			hint = i18n.T("↑/↓ to navigate · ←/→ to switch · enter to select · esc to close")
		}
		line(st.dim.Render(hint))
		return b.String()
	}
	desc := map[int]string{
		permTabAllow: i18n.T("OnlyBash won't ask for these."),
		permTabAsk:   i18n.T("OnlyBash will always ask for confirmation before using these tools."),
		permTabDeny:  i18n.T("OnlyBash will always reject requests to use denied tools."),
		permTabAuto:  i18n.Look(autoTabText),
	}[s.tab]
	for _, l := range wrapText(desc, max(10, width-4)) {
		line(st.dim.Render(l))
	}
	for _, u := range s.unread {
		b.WriteString(errorRows(st, u, width))
	}
	if s.failed != "" {
		b.WriteString(errorRows(st, s.failed, width))
	}
	var dead []DeadRule
	for _, d := range s.dead {
		if d.List == permList(s.tab) {
			dead = append(dead, d)
		}
	}
	for _, l := range DeadRuleLines(dead) {
		b.WriteString(warningRows(st, l, width))
	}
	if s.search == "" {
		line(st.dim.Render(i18n.T("⌕ type to search")))
	} else {
		line("⌕ " + s.search)
	}
	rules, _, add := m.permRows()
	row := 0
	if add {
		what := i18n.T("Add a new rule…")
		if s.tab == permTabAuto {
			what = i18n.T("Add a new entry…")
		}
		line(pointer(s.sel == 0, what))
		row++
	}
	for _, r := range rules {
		label := r.Rule
		if s.tab == permTabAuto {
			label = fitWidth(autoEntryLabel(r), max(10, width-6))
		}
		line(pointer((s.focus || s.search != "") && s.sel == row, label))
		row++
	}
	switch {
	case s.search != "" && len(rules) == 0:
		line(st.dim.Render(i18n.F("No rules match %q", s.search)))
		line(st.dim.Render(i18n.T("esc to clear")))
	case s.search != "":
		line(st.dim.Render(i18n.T("↑/↓ to navigate · enter to select · esc to clear")))
	case s.focus:
		line(st.dim.Render(i18n.T("↑/↓ to navigate · ←/→ to switch · / to search · enter to select · esc to close")))
	default:
		line(st.dim.Render(i18n.T("↓ to navigate · ←/→ to switch · / to search · esc to close")))
	}
	return b.String()
}

// pointedRows marks the chosen row of a list, whose rows are all drawn, in
// their order.
//
//go:noinline
func pointedRows(st *styles) func(on bool, text string) string {
	i := -1
	return func(on bool, text string) string {
		i++
		if on {
			return st.hit(hitEnter, i, true) + st.accent.Render("❯ "+text)
		}
		return st.hit(hitEnter, i, false) + "  " + text
	}
}
