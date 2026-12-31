package tui

// The /skills panel, after Claude Code's (research/claude-code-agent-ux/
// screenshots/cc-48..52): a list in the prompt box's place, not a dump in
// the transcript.
//
//	▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔
//	  Skills
//	  2 skills · sorted by tokens
//
//	  ⌕ Search skills…
//
//	  ❯ ✔ hello              name-only · project · < 20 tokens
//	    ◯ release-notes      project · ~30 tokens
//
//	  ↑/↓ to navigate · space to change · / to search · t to sort · esc to close
//
// Space cycles a skill on → name-only → user-only → off; Esc closes and
// writes the changes to skillOverrides in the project's
// .onlybash/settings.local.json ("Updated 1 skill in this project").

import (
	"cmp"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/skills"
	"github.com/jymchng/onlybash/internal/termtext"
)

type skillsSheet struct {
	all       []skills.Skill    // the person's own
	bundled   []skills.Skill    // a group at the end (skills_bundled.go)
	open      bool              // the group is
	start     map[string]string // modes when opened
	cursor    int
	query     string
	searching bool
	byTokens  bool
	problems  []string
	locked    bool // they come from plugins only
	loading   bool
	err       string // why the skills could not be read
}

// ownSkills leaves out the bundled ones: the counts show whether the person's
// own were found.
func ownSkills(list []skills.Skill) []skills.Skill {
	return slices.DeleteFunc(slices.Clone(list), func(k skills.Skill) bool { return k.Scope == skills.ScopeBundled })
}

func (m *model) openSkillsSheet(list []skills.Skill, problems []string) {
	own := ownSkills(list)
	s := &skillsSheet{all: own, bundled: bundledSkills(list), start: map[string]string{}, problems: problems}
	for _, k := range slices.Concat(s.all, s.bundled) {
		s.start[k.Name] = k.Mode
	}
	s.cursor = max(0, slices.IndexFunc(own, func(k skills.Skill) bool { return k.Name == m.skillsAt }))
	m.skillsPanel, m.skillsAt = s, ""
	m.menuOpen, m.mentionOpen = false, false
}

// visible is the filtered, sorted list, with nil for the heading of the
// bundled ones.
func (s *skillsSheet) visible() []*skills.Skill {
	var out []*skills.Skill
	q := strings.ToLower(s.query)
	for i := range s.all {
		k := &s.all[i]
		if q == "" || strings.Contains(strings.ToLower(k.Name), q) || strings.Contains(strings.ToLower(k.Description), q) {
			out = append(out, k)
		}
	}
	if s.byTokens {
		sort.SliceStable(out, func(i, j int) bool { return out[i].Tokens() > out[j].Tokens() })
	}
	return append(out, s.bundledRows(q)...)
}

func (m *model) handleSkillsKey(msg tea.KeyMsg) tea.Cmd {
	s := m.skillsPanel
	vis := s.visible()
	key := msg.String()
	if s.searching {
		switch key {
		case "esc":
			s.query, s.searching, s.cursor = "", false, 0
		case "enter", "down":
			s.searching = false
		case "backspace":
			if r := []rune(s.query); len(r) > 0 {
				s.query = string(r[:len(r)-1])
				s.cursor = 0
			}
		default:
			if msg.Type == tea.KeyRunes || msg.Type == tea.KeySpace {
				s.query += typedLine(msg.Runes)
				if msg.Type == tea.KeySpace && len(msg.Runes) == 0 {
					s.query += " "
				}
				s.cursor = 0
			}
		}
		return nil
	}
	switch key {
	case "esc", "ctrl+c", "q":
		if s.loading || s.err != "" {
			m.skillsPanel = nil // nothing was shown, so nothing changed
			return nil
		}
		return m.closeSkillsSheet()
	case "up", "k":
		if s.cursor > 0 {
			s.cursor--
		}
	case "down", "j":
		if s.cursor < len(vis)-1 {
			s.cursor++
		}
	case "right", "left":
		s.openBundled(key == "right")
	case " ", "enter":
		if s.cursor < len(vis) && vis[s.cursor] == nil {
			s.open = !s.open
		} else if s.cursor < len(vis) {
			vis[s.cursor].Mode = skills.NextMode(vis[s.cursor].Mode)
		}
	case "/":
		s.searching = true
	case "t":
		s.byTokens = !s.byTokens
		s.cursor = 0
	}
	return nil
}

// closeSkillsSheet writes what changed and reports it, as Claude Code does.
func (m *model) closeSkillsSheet() tea.Cmd {
	s := m.skillsPanel
	m.skillsPanel = nil
	changes := map[string]string{}
	for _, k := range slices.Concat(s.all, s.bundled) {
		if k.Mode != s.start[k.Name] {
			changes[k.Name] = k.Mode
		}
	}
	// As Claude Code: the command, then its outcome.
	m.history = append(m.history, RenderUserTurn(&m.opts, "/skills"))
	line := m.styles.dim.Render("  ⎿  ")
	switch {
	case len(changes) == 0:
		m.history = append(m.history, line+i18n.T("No changes")+"\n\n")
		return nil
	default:
		if err := config.SetSkillOverrides(projectDir(&m.opts), changes); err != nil {
			m.history = append(m.history, m.errorLine(i18n.T("Not saved. ")+m.errText(err, "/skills")))
			return nil
		}
		said := i18n.N(len(changes), "Updated %d skill in this project", "Updated %d skills in this project")
		if projectDir(&m.opts) == "" {
			said = i18n.N(len(changes), "Updated %d skill for you", "Updated %d skills for you")
		}
		m.history = append(m.history, line+said+"\n\n")
	}
	if slices.ContainsFunc(s.all, func(k skills.Skill) bool { return k.Scope == skills.ScopeMCP && k.Mode != s.start[k.Name] }) {
		return tea.Batch(m.loadSkills(false), m.loadMCP(false, false))
	}
	return m.loadSkills(false) // the slash menu follows user-only/off
}

func modeLabel(mode string) string {
	switch mode {
	case skills.ModeNameOnly:
		return i18n.T("name-only")
	case skills.ModeUserOnly:
		return i18n.T("user-only")
	}
	return ""
}

// skillOrigin is the file a skill comes from, as short as it can be said.
func skillOrigin(k *skills.Skill, project string) string {
	if k.Plugin != "" {
		return i18n.F("plugin %s", k.Plugin)
	}
	if k.Scope == skills.ScopeBundled {
		return i18n.T("OnlyBash; the model is not told of it until you start it")
	}
	if k.Scope == skills.ScopeMCP {
		return i18n.F("MCP server %s", k.Source)
	}
	file := k.File
	if file == "" {
		file = filepath.Join(k.Dir, skills.FileName)
	}
	if home, err := os.UserHomeDir(); err == nil && (k.Scope == skills.ScopeUser || k.Added != "") {
		if rel, err := filepath.Rel(home, file); err == nil && filepath.IsLocal(rel) {
			return filepath.Join("~", rel)
		}
	}
	if k.Scope == skills.ScopeProject && k.Added == "" {
		if rel, err := filepath.Rel(project, file); err == nil {
			return rel
		}
	}
	return file
}

func (m *model) renderSkillsSheet(width int) string {
	s, st := m.skillsPanel, m.styles
	vis := s.visible()
	var b textBuilder
	b.WriteString(st.dim.Render(strings.Repeat("▔", max(1, width))) + "\n")
	b.WriteString("  " + st.bold.Render(i18n.T("Skills")) + "\n")
	if s.loading || s.err != "" {
		if s.loading {
			b.WriteString("  " + st.dim.Render(i18n.T("Loading…")) + "\n\n  " + st.dim.Render(i18n.T("esc to close")) + "\n")
		} else {
			b.WriteString(errorRows(st, s.err, width) + "\n  " + st.dim.Render(i18n.Look(retryHint)) + "\n")
		}
		return b.String()
	}
	count := i18n.N(len(s.all), "%d skill", "%d skills")
	if s.query != "" {
		count = i18n.F("%d of %s", len(vis), i18n.N(len(s.all)+len(s.bundled), "%d skill", "%d skills"))
	}
	if s.byTokens {
		count += i18n.T(" · sorted by tokens")
	}
	b.WriteString("  " + st.dim.Render(count) + "\n\n")
	switch {
	case s.searching:
		cur := "█"
		if m.plain {
			cur = ""
		}
		b.WriteString("  ⌕ " + s.query + cur + "\n\n")
	case s.query != "":
		b.WriteString("  ⌕ " + s.query + "\n\n")
	default:
		b.WriteString("  " + st.dim.Render(i18n.T("⌕ Search skills…")) + "\n\n")
	}
	if len(s.all) == 0 && s.query == "" {
		none := i18n.T("No skills. Add .claude/commands/<name>.md or .claude/skills/<name>/SKILL.md")
		if s.locked {
			none = i18n.T("No skills. Your administrator lets them come from plugins only · /plugin")
		}
		b.WriteString("  " + st.dim.Render(none) + "\n")
	}
	nameW := 0
	for _, k := range vis {
		if k != nil {
			nameW = max(nameW, len(k.Name))
		}
	}
	// Show a window of rows around the cursor.
	rows := max(5, m.height-14)
	first := 0
	if s.cursor >= rows {
		first = s.cursor - rows + 1
	}
	for i := first; i < len(vis) && i < first+rows; i++ {
		k := vis[i]
		on := i == s.cursor && !s.searching
		if k == nil {
			b.WriteString(st.hit(hitEnter, i, on) + s.bundledHeading(st, on) + "\n")
			continue
		}
		prefix := "    "
		name := k.Name + strings.Repeat(" ", nameW-len(k.Name))
		if on {
			prefix = "  " + st.cyan.Render("❯") + " "
			name = st.cyan.Render(name)
		}
		mark := st.green.Render("✔")
		if !k.Enabled() {
			mark = st.dim.Render("◯")
		}
		meta := []string{}
		if l := modeLabel(k.Mode); l != "" {
			meta = append(meta, l)
		}
		if meta = append(meta, cmp.Or(fromAdded(k.Added), string(k.Scope))); k.Scope != skills.ScopeBundled {
			meta = append(meta, skills.TokensLabel(k.Tokens()))
		}
		b.WriteString(st.hit(hitEnter, i, on) + prefix + mark + " " + name + "   " + st.dim.Render(strings.Join(meta, " · ")) + "\n")
	}
	if s.cursor < len(vis) && vis[s.cursor] != nil {
		b.WriteString("\n  " + st.dim.Render(truncate(i18n.F("from %s", skillOrigin(vis[s.cursor], projectDir(&m.opts))), max(10, width-4))) + "\n")
		if un := vis[s.cursor].Unused; len(un) > 0 {
			for _, l := range wrapText(i18n.T("fields without effect here: ")+strings.Join(un, ", "), max(10, width-4)) {
				b.WriteString("  " + st.yellow.Render(l) + "\n")
			}
		}
	}
	for _, p := range s.problems {
		for _, l := range strings.Split(ansi.Wrap("⚠ "+termtext.Printable(p), max(10, width-4), "/"), "\n") { // names the file: whole
			b.WriteString("  " + st.yellow.Render(l) + "\n")
		}
	}
	hint := i18n.T("↑/↓ to navigate · space to change · / to search · t to sort · esc to close")
	if s.searching {
		hint = i18n.T("↓ to navigate · esc to clear")
	}
	b.WriteString("\n  " + st.dim.Render(hint) + "\n")
	return b.String()
}
