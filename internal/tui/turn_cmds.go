package tui

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/rulecheck"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/atotto/clipboard"
	tea "github.com/charmbracelet/bubbletea"
)

// addDirCommand runs /add-dir <path>: the file tools may use the folder
// from the next turn on (as --add-dir does).
func (m *model) addDirCommand(args string) tea.Cmd {
	command := strings.TrimSpace("/add-dir " + args)
	if strings.TrimSpace(args) == "" {
		m.sessionReply(command, "Usage: /add-dir <path>", true)
		return nil
	}
	had := append([]string{m.projectFolder()}, m.opts.AddDirs...)
	abs, added, err := m.addDir(args)
	switch {
	case err != nil:
		m.sessionReply(command, err.Error(), true)
	case !added:
		m.sessionReply(command, i18n.F("%s is already a working directory.", abs), false)
	default:
		m.sessionReply(command, i18n.F("Added %s as a working directory for this session.", abs), false)
		return tea.Batch(m.folderHook(abs, had), m.loadSkills(false)) // it may have some
	}
	return nil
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
			err = errors.New(i18n.F("%s is not a folder", dir))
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
			m.sessionReply(command, i18n.T("Usage: /copy [n] — n counts back from the latest response"), true)
			return nil
		}
		n = v
	}
	if n > len(m.answers) {
		if len(m.answers) == 0 {
			m.sessionReply(command, i18n.T("No response to copy yet."), true)
		} else {
			m.sessionReply(command, i18n.N(len(m.answers), "There is no response %[2]d: this conversation has %[1]d response.",
				"There is no response %[2]d: this conversation has %[1]d responses.", n), true)
		}
		return nil
	}
	text := m.answers[len(m.answers)-n]
	if !m.openCopy(text) {
		m.copyText(command, text)
	}
	return nil
}

// windowsClipboard writes to the clipboard of Windows. Tests replace it.
var windowsClipboard = clipboard.WriteAll

// copyToClipboard writes text with the first system clipboard tool found,
// and always with OSC 52. It names the tool used, if any.
func copyToClipboard(text string) string {
	via := ""
	if goruntime.GOOS == "windows" && windowsClipboard(text) == nil {
		osc52(text)
		return " (Windows)"
	}
	for _, tool := range [][]string{{"pbcopy"}, {"wl-copy"}, {"xclip", "-selection", "clipboard"}, {"xsel", "--clipboard", "--input"}, {"clip.exe"}} {
		if _, err := exec.LookPath(tool[0]); err != nil {
			continue
		}
		cmd := exec.Command(tool[0], tool[1:]...)
		cmd.Stdin = strings.NewReader(text)
		if tool[0] == "clip.exe" { // in WSL; it takes UTF-8 for the old code page
			cmd.Stdin = bytes.NewReader(utf16Text(text))
		}
		if cmd.Run() == nil {
			via = " (" + tool[0] + ")"
			break
		}
	}
	osc52(text)
	return via
}

// utf16Text is text as clip.exe guesses it best: a mark in front would be
// copied too. It takes a lone ü for something else.
func utf16Text(text string) []byte {
	b := make([]byte, 0, 2*len(text))
	for _, u := range utf16.Encode([]rune(text)) {
		b = binary.LittleEndian.AppendUint16(b, u)
	}
	return b
}

// osc52 asks the terminal to set its clipboard. It writes to the
// terminal itself, so it reaches the user's machine over SSH and tmux
// passes it on when set-clipboard is on.
// In tmux the text goes to tmux too, whose set-clipboard may be off.
var osc52 = func(text string) {
	if os.Getenv("TMUX") != "" {
		cmd := exec.Command("tmux", "load-buffer", "-w", "-")
		cmd.Stdin = strings.NewReader(text)
		if cmd.Run() == nil {
			return
		}
	}
	name := "/dev/tty"
	if goruntime.GOOS == "windows" {
		name = "CONOUT$"
	}
	tty, err := os.OpenFile(name, os.O_WRONLY, 0)
	if err != nil {
		return
	}
	defer tty.Close()
	fmt.Fprintf(tty, "\x1b]52;c;%s\a", base64.StdEncoding.EncodeToString([]byte(text)))
}

// contextParts are /context's categories, in the order they fill the grid.
var contextParts = []struct{ key, label string }{
	{"system_prompt", i18n.Mark("System prompt")},
	{"tools", i18n.Mark("System tools")},
	{"mcp_tools", i18n.Mark("MCP tools")},
	{"messages", i18n.Mark("Messages")},
}

// contextCommand runs /context: a grid of the context in use against the
// autocompact threshold, split by category as Claude Code's is. The split
// is estimated from sizes; the total is the provider's count. args "all" lists
// the single parts too.
func (m *model) contextCommand(args string) tea.Cmd {
	args = strings.TrimSpace(args)
	command := strings.TrimSpace("/context " + args)
	if args != "" && args != "all" {
		m.sessionReply(command, i18n.T("Usage: /context [all]"), true)
		return nil
	}
	if m.ctxUsed == 0 {
		m.sessionReply(command, i18n.T("Context usage: nothing yet. It is measured from the first model call."), false)
		return nil
	}
	limit := m.ctxLimit
	if limit <= 0 {
		limit = config.AutoCompactWindow(m.opts.Model)
	}
	if limit <= 0 {
		limit = config.DefaultAutoCompactTokens
	}
	const rows, cols = 10, 20
	cells := rows * cols
	pct := func(n int) string {
		p := float64(n) * 100 / float64(limit)
		if p > 0 && p < 0.1 {
			return "<" + i18n.Number(0.1, 1) + "%"
		}
		return i18n.Number(p, 1) + "%"
	}
	styleOf := []style{m.styles.dim, m.styles.cyan, m.styles.green, m.styles.accent}
	// Each category gets cells in proportion, at least one if it is used.
	var glyphs []string
	side := []string{
		firstNonEmptyStr(m.opts.Model, "model"),
		i18n.F("%s/%s tokens (%d%%)", humanTokens(int64(m.ctxUsed)), windowLabel(limit), m.ctxUsed*100/limit),
	}
	if size := int(m.status.last["context_window"]); size > 0 {
		side = append(side, i18n.F("The model takes %s tokens", windowLabel(size)))
	}
	side = append(side, "", i18n.T("Estimated tokens by category"))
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
		side = append(side, styleOf[i].Render("⛁")+fmt.Sprintf(" %s: %s (%s)", i18n.Look(p.label), humanTokens(int64(n)), pct(n)))
	}
	free := max(0, limit-m.ctxUsed)
	side = append(side, "⛶"+i18n.F(" Free space: %s (%s)", humanTokens(int64(free)), pct(free)))
	var b textBuilder
	b.WriteString(i18n.T("Context usage"))
	for r := 0; r < max(rows, len(side)); r++ {
		b.WriteString("\n")
		// The texts stand beside the picture, or under it in a narrow window.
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
		}
		b.WriteString(sideMark)
		if r < len(side) {
			b.WriteString(side[r])
		}
	}
	if len(m.imports) > 0 {
		b.WriteString("\n\n" + i18n.T("Imported by instruction files"))
		for _, r := range m.imports {
			what := i18n.F("%s tokens", humanTokens(int64(r.tokens)))
			if r.why != "" {
				what = i18n.T("not loaded: ") + r.why
			}
			b.WriteString("\n" + i18n.F("@%s in %s", r.named, filepath.Base(r.from)) + " · " + what)
		}
		b.WriteString("\n")
	}
	b.WriteString("\n" + i18n.F("Auto-compact at %s tokens · /autocompact to change", windowLabel(limit)))
	return m.contextDetails(command, b.String(), limit, args == "all")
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
	if !p.ManagedRulesOnly {
		allow = append(append([]string{}, allow...), m.opts.AllowedTools...)
	}
	deny = append(append([]string{}, deny...), m.opts.DisallowedTools...)
	list := func(rules []string) string {
		if len(rules) == 0 {
			return i18n.T("none")
		}
		var out []string
		for _, r := range rules {
			out = append(out, config.RuleText(r))
		}
		return strings.Join(out, ", ")
	}
	mode, _ := permLabel(m.opts.Permission)
	mode = strings.TrimSpace(strings.TrimLeft(mode, "⏵⏸ "))
	// Name the modes shift+tab reaches, bypass included when allowed.
	var modes []string
	first := core.PermAuto
	if m.opts.NoAuto {
		first = core.PermManual
	}
	for p := first; ; {
		w, _ := permLabel(p)
		modes = append(modes, strings.TrimSuffix(strings.TrimSpace(strings.TrimLeft(w, "⏵⏸ ")), " on"))
		if p = nextPerm(p, m.opts.AllowBypass, m.opts.NoAuto); p == first {
			break
		}
	}
	mode += i18n.F(" (shift+tab to cycle: %s)", strings.Join(modes, " → "))
	text := i18n.F("Mode: %s\nAllow (runs without asking): %s\nAsk (always asks): %s\nDeny (refused): %s\nChange: /permissions (dialog) · /permissions allow|ask|deny <rule> [--user] · /permissions remove <rule> [--user]",
		mode, list(allow), list(ask), list(deny))
	for _, l := range DeadRuleLines(m.deadRules("")) {
		text += "\n⚠ " + l
	}
	if unread != nil {
		text += "\n" + i18n.T("Rules are missing here, and no turn runs until this is corrected (onlybash config check): ") + unread.Error()
	}
	for _, d := range config.UnknownSettings(dir) {
		text += "\n" + d.String()
	}
	if len(m.opts.AddDirs) > 0 {
		text += "\n" + i18n.T("Working directories added: ") + strings.Join(m.opts.AddDirs, ", ")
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
		m.sessionReply(command, i18n.T("Usage: /permissions allow|ask|deny <rule> [--user] · /permissions remove <rule> [--user] · e.g. /permissions allow Bash(git status)"), true)
		return
	}
	path, where := config.SettingsPath(), i18n.T("user settings")
	if !user {
		dir, _ := os.Getwd()
		path, where = config.LocalProjectSettingsPath(dir), ".onlybash/settings.local.json"
	}
	changed, err := config.EditPermissionRule(path, verb, rule, verb != "remove")
	switch {
	case err != nil:
		m.sessionReply(command, i18n.T("Not saved. ")+m.errText(err, command), true)
	case verb == "remove" && !changed:
		m.sessionReply(command, i18n.F("%s is not in %s.", rule, where), true)
	case verb == "remove":
		m.sessionReply(command, i18n.F("Removed %s from %s.", rule, where), false)
	case !changed:
		m.sessionReply(command, i18n.F("%s is already a %s rule in %s.", rule, verb, where), false)
	default:
		text := i18n.F("Added %s rule %s to %s. It applies from the next turn.", verb, rule, where)
		if why := rulecheck.Explain(verb, rule); why != "" {
			text = i18n.F("Added %s rule %s to %s, but it %s", verb, rule, where, why)
		}
		m.sessionReply(command, text, false)
	}
}
