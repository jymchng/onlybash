package tui

import (
	"encoding/base64"
	"fmt"
	"github.com/charmbracelet/lipgloss"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/rulecheck"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// effortLevels are the --effort levels, lowest first, with what each is for.
var effortLevels = []struct{ name, about string }{
	{"low", "quick answers and simple edits; fewest tokens"},
	{"medium", "most everyday tasks"},
	{"high", "careful work on harder problems"},
	{"xhigh", "long, difficult coding and agent work"},
	{"max", "the hardest problems, when cost matters least"},
}

// effortCommand runs /effort [level]: it sets the reasoning effort of the
// next turns (as --effort does), or says the current one.
func (m *model) effortCommand(args string) {
	level := strings.ToLower(strings.TrimSpace(args))
	command := strings.TrimSpace("/effort " + args)
	var names []string
	for _, l := range effortLevels {
		names = append(names, l.name)
		if l.name == level {
			m.opts.Effort = level
			m.sessionReply(command, fmt.Sprintf("Set effort level to %s for this session: %s", level, l.about), false)
			return
		}
	}
	switch level {
	case "":
		current := m.opts.Effort
		if current == "" {
			current = "the provider's default"
		}
		m.sessionReply(command, fmt.Sprintf("Effort level: %s. Usage: /effort %s", current, strings.Join(names, "|")), false)
	case "auto", "default", "reset":
		m.opts.Effort = ""
		m.sessionReply(command, "Effort level reset to the provider's default.", false)
	default:
		m.sessionReply(command, fmt.Sprintf("Unknown effort level %q. Use one of: %s", level, strings.Join(names, ", ")), true)
	}
}

// addDirCommand runs /add-dir <path>: the file tools may use the folder
// from the next turn on (as --add-dir does).
func (m *model) addDirCommand(args string) {
	command := strings.TrimSpace("/add-dir " + args)
	if strings.TrimSpace(args) == "" {
		m.sessionReply(command, "Usage: /add-dir <path>", true)
		return
	}
	abs, added, err := m.addDir(args)
	switch {
	case err != nil:
		m.sessionReply(command, err.Error(), true)
	case !added:
		m.sessionReply(command, abs+" is already a working directory.", false)
	default:
		m.sessionReply(command, "Added "+abs+" as a working directory for this session.", false)
	}
}

// addDir adds a working directory for this session (/add-dir, and
// /permissions → Workspace → Add directory…). added is false when it
// already was one.
func (m *model) addDir(dir string) (abs string, added bool, err error) {
	dir = strings.TrimSpace(dir)
	if rest, ok := strings.CutPrefix(dir, "~/"); ok {
		if home, err := os.UserHomeDir(); err == nil {
			dir = filepath.Join(home, rest)
		}
	}
	abs, err = filepath.Abs(dir)
	if err == nil {
		if fi, serr := os.Stat(abs); serr != nil || !fi.IsDir() {
			err = fmt.Errorf("%s is not a folder", dir)
		}
	}
	if err != nil {
		return "", false, err
	}
	for _, d := range m.opts.AddDirs {
		if d == abs {
			return abs, false, nil
		}
	}
	m.opts.AddDirs = append(m.opts.AddDirs, abs)
	m.repos = workspaceRepos(m.opts.Workspace, m.opts.AddDirs, 20)
	return abs, true, nil
}

// copyCommand runs /copy [n]: the nth latest answer goes to the clipboard,
// through the system's clipboard tool when there is one and the terminal's
// OSC 52 sequence (which also works over SSH).
func (m *model) copyCommand(args string) tea.Cmd {
	command := strings.TrimSpace("/copy " + args)
	n := 1
	if a := strings.TrimSpace(args); a != "" {
		v, err := strconv.Atoi(a)
		if err != nil || v < 1 {
			m.sessionReply(command, "Usage: /copy [n] — n counts back from the latest response", true)
			return nil
		}
		n = v
	}
	if n > len(m.answers) {
		if len(m.answers) == 0 {
			m.sessionReply(command, "No response to copy yet.", true)
		} else {
			noun := "responses"
			if len(m.answers) == 1 {
				noun = "response"
			}
			m.sessionReply(command, fmt.Sprintf("There is no response %d: this conversation has %d %s.", n, len(m.answers), noun), true)
		}
		return nil
	}
	text := m.answers[len(m.answers)-n]
	via := copyToClipboard(text)
	m.sessionReply(command, fmt.Sprintf("Copied %d characters to the clipboard%s.", len([]rune(text)), via), false)
	return nil
}

// copyToClipboard writes text with the first system clipboard tool found,
// and always with OSC 52. It names the tool used, if any.
func copyToClipboard(text string) string {
	via := ""
	for _, tool := range [][]string{{"pbcopy"}, {"wl-copy"}, {"xclip", "-selection", "clipboard"}, {"xsel", "--clipboard", "--input"}, {"clip.exe"}} {
		if _, err := exec.LookPath(tool[0]); err != nil {
			continue
		}
		cmd := exec.Command(tool[0], tool[1:]...)
		cmd.Stdin = strings.NewReader(text)
		if cmd.Run() == nil {
			via = " (" + tool[0] + ")"
			break
		}
	}
	osc52(text)
	return via
}

// osc52 asks the terminal to set its clipboard. It writes to the
// terminal itself, so it reaches the user's machine over SSH and tmux
// passes it on when set-clipboard is on.
var osc52 = func(text string) {
	tty, err := os.OpenFile("/dev/tty", os.O_WRONLY, 0)
	if err != nil {
		return
	}
	defer tty.Close()
	fmt.Fprintf(tty, "\x1b]52;c;%s\a", base64.StdEncoding.EncodeToString([]byte(text)))
}

// contextParts are /context's categories, in the order they fill the grid.
var contextParts = []struct{ key, label string }{
	{"system_prompt", "System prompt"},
	{"tools", "System tools"},
	{"mcp_tools", "MCP tools"},
	{"messages", "Messages"},
}

// contextCommand runs /context: a grid of the context in use against the
// autocompact threshold, split by category as Claude Code's is. The split
// is estimated from sizes; the total is the provider's count.
func (m *model) contextCommand() {
	if m.ctxUsed == 0 {
		m.sessionReply("/context", "Context usage: nothing yet. It is measured from the first model call.", false)
		return
	}
	limit := m.ctxLimit
	if limit <= 0 {
		limit = config.AutoCompactThreshold()
	}
	if limit <= 0 {
		limit = config.DefaultAutoCompactTokens
	}
	const rows, cols = 10, 20
	cells := rows * cols
	pct := func(n int) string {
		p := float64(n) * 100 / float64(limit)
		if p > 0 && p < 0.1 {
			return "<0.1%"
		}
		return fmt.Sprintf("%.1f%%", p)
	}
	styleOf := []lipgloss.Style{m.styles.dim, m.styles.cyan, m.styles.green, m.styles.accent}
	// Each category gets cells in proportion, at least one if it is used.
	var glyphs []string
	side := []string{
		firstNonEmptyStr(m.opts.Model, "model"),
		fmt.Sprintf("%s/%s tokens (%d%%)", humanTokens(int64(m.ctxUsed)), windowLabel(limit), m.ctxUsed*100/limit),
		"",
		"Estimated tokens by category",
	}
	known := 0
	for _, p := range contextParts {
		known += m.ctxParts[p.key]
	}
	for i, p := range contextParts {
		n := m.ctxParts[p.key]
		if known > 0 {
			n = n * m.ctxUsed / known // scale the estimates to the real total
		}
		if n == 0 && known > 0 {
			continue
		}
		if known == 0 {
			if p.key != "messages" {
				continue
			}
			n = m.ctxUsed
		}
		k := max(1, (n*cells+limit/2)/limit)
		for c := 0; c < k && len(glyphs) < cells; c++ {
			glyphs = append(glyphs, styleOf[i].Render("⛁"))
		}
		side = append(side, styleOf[i].Render("⛁")+fmt.Sprintf(" %s: %s (%s)", p.label, humanTokens(int64(n)), pct(n)))
	}
	free := max(0, limit-m.ctxUsed)
	side = append(side, "⛶"+fmt.Sprintf(" Free space: %s (%s)", humanTokens(int64(free)), pct(free)))
	var b strings.Builder
	b.WriteString("Context usage")
	for r := 0; r < max(rows, len(side)); r++ {
		b.WriteString("\n")
		if r < rows {
			for c := 0; c < cols; c++ {
				if c > 0 {
					b.WriteString(" ")
				}
				if i := r*cols + c; i < len(glyphs) {
					b.WriteString(glyphs[i])
				} else {
					b.WriteString("⛶")
				}
			}
		} else {
			b.WriteString(strings.Repeat(" ", cols*2-1))
		}
		if r < len(side) && side[r] != "" {
			b.WriteString("   " + side[r])
		}
	}
	if len(m.imports) > 0 {
		b.WriteString("\n\nImported by instruction files")
		for _, r := range m.imports {
			what := humanTokens(int64(r.tokens)) + " tokens"
			if r.why != "" {
				what = "not loaded: " + r.why
			}
			b.WriteString("\n@" + r.named + " in " + filepath.Base(r.from) + " · " + what)
		}
		b.WriteString("\n")
	}
	b.WriteString("\nAuto-compact at " + windowLabel(limit) + " tokens · /autocompact to change")
	m.sessionReply("/context", b.String(), false)
}

// permissionsCommand runs /permissions: the allow, ask and deny rules in
// effect, from the settings files and this conversation's flags
// (--allowed-tools, --disallowed-tools, --settings), as Claude Code's
// /permissions lists them.
func (m *model) permissionsCommand(args string) tea.Cmd {
	switch strings.TrimSpace(args) {
	case "":
		// The dialog, as Claude Code's /permissions.
		return m.openPermissions()
	case "list":
		// The text summary below, with the mode cycle.
	default:
		m.editPermission(args)
		return nil
	}
	// The rules the daemon will apply to this project's tasks.
	dir, _ := os.Getwd()
	sources := m.ruleSources()
	p, unread := config.ReadTaskPermissions(dir, sources)
	allow, ask, deny := p.Allow, p.Ask, p.Deny
	allow = append(append([]string{}, allow...), m.opts.AllowedTools...)
	deny = append(append([]string{}, deny...), m.opts.DisallowedTools...)
	list := func(rules []string) string {
		if len(rules) == 0 {
			return "none"
		}
		return strings.Join(rules, ", ")
	}
	mode, _ := permLabel(m.opts.Permission)
	mode = strings.TrimSpace(strings.TrimLeft(mode, "⏵⏸ "))
	// Name the modes shift+tab reaches, bypass included when allowed.
	var modes []string
	for p := core.PermAuto; ; {
		w, _ := permLabel(p)
		modes = append(modes, strings.TrimSuffix(strings.TrimSpace(strings.TrimLeft(w, "⏵⏸ ")), " on"))
		if p = nextPerm(p, m.opts.AllowBypass); p == core.PermAuto {
			break
		}
	}
	mode += " (shift+tab to cycle: " + strings.Join(modes, " → ") + ")"
	text := fmt.Sprintf("Mode: %s\nAllow (runs without asking): %s\nAsk (always asks): %s\nDeny (refused): %s\nChange: /permissions (dialog) · /permissions allow|ask|deny <rule> [--user] · /permissions remove <rule> [--user]",
		mode, list(allow), list(ask), list(deny))
	for _, l := range DeadRuleLines(m.deadRules("")) {
		text += "\n⚠ " + l
	}
	if unread != nil {
		text += "\nRules are missing here, and no turn runs until this is corrected (onlybash config check): " + unread.Error()
	}
	for _, d := range config.UnknownSettings(dir) {
		text += "\n" + d.String()
	}
	if len(m.opts.AddDirs) > 0 {
		text += "\nWorking directories added: " + strings.Join(m.opts.AddDirs, ", ")
	}
	m.sessionReply("/permissions", text, false)
	return nil
}

// editPermission runs /permissions allow|ask|deny|remove <rule> [--user]:
// the rule is saved in the project's .onlybash/settings.local.json (with
// --user, in the user settings) and applies from the next turn.
func (m *model) editPermission(args string) {
	command := strings.TrimSpace("/permissions " + args)
	verb, rule, _ := strings.Cut(strings.TrimSpace(args), " ")
	rule = strings.TrimSpace(rule)
	user := false
	if r, ok := strings.CutSuffix(rule, "--user"); ok {
		rule, user = strings.TrimSpace(r), true
	}
	verb = strings.ToLower(verb)
	if rule == "" || (verb != "allow" && verb != "ask" && verb != "deny" && verb != "remove") {
		m.sessionReply(command, "Usage: /permissions allow|ask|deny <rule> [--user] · /permissions remove <rule> [--user] · e.g. /permissions allow Bash(git status)", true)
		return
	}
	path, where := config.SettingsPath(), "user settings"
	if !user {
		dir, _ := os.Getwd()
		path, where = config.LocalProjectSettingsPath(dir), ".onlybash/settings.local.json"
	}
	changed, err := config.EditPermissionRule(path, verb, rule, verb != "remove")
	switch {
	case err != nil:
		m.sessionReply(command, err.Error(), true)
	case verb == "remove" && !changed:
		m.sessionReply(command, fmt.Sprintf("%s is not in %s.", rule, where), true)
	case verb == "remove":
		m.sessionReply(command, fmt.Sprintf("Removed %s from %s.", rule, where), false)
	case !changed:
		m.sessionReply(command, fmt.Sprintf("%s is already a %s rule in %s.", rule, verb, where), false)
	default:
		text := fmt.Sprintf("Added %s rule %s to %s. It applies from the next turn.", verb, rule, where)
		if why := rulecheck.Check(verb, rule); why != "" {
			text = fmt.Sprintf("Added %s rule %s to %s, but it %s", verb, rule, where, why)
		}
		m.sessionReply(command, text, false)
	}
}
