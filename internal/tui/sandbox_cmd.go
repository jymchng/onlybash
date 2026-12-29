package tui

// /sandbox, after Claude Code's documentation: a panel to choose whether the
// commands of this project run in the command sandbox. The choice is kept
// for the project, in the user's folder (config.SetSandboxChoice), and the
// daemon reads it at each turn. It never loosens what a settings file,
// --settings or a folder the conversation comes from asks for.

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/sandbox"
	"github.com/jymchng/onlybash/internal/termtext"
)

// sandboxChoices are the panel's rows, and what may be typed after /sandbox.
var sandboxChoices = []struct {
	choice       config.Choice
	label, words string
}{
	{config.SandboxAuto, i18n.Mark("Sandbox commands, with auto-allow"), "auto-allow"},
	{config.SandboxAsk, i18n.Mark("Sandbox commands, with regular permissions"), "regular on"},
	{"", i18n.Mark("No sandbox"), "off"},
}

var sandboxUsage = i18n.Mark("Usage: /sandbox [auto-allow|regular|off]")

// sandboxView is the open panel.
type sandboxView struct {
	sel     int
	current int
	dirs    []string // the folders whose choices count for this conversation
	missing string   // that there is no sandbox here, or that it did not start
	closed  string   // the setting that closes all but the listed hosts
	outside []string // sandbox.excludedCommands, where the sandbox is on
}

// sandboxReadyMsg opens the panel, or with pick makes a typed choice.
type sandboxReadyMsg struct {
	dirs    []string
	missing string
	pick    int // -1: ask
}

func (m *model) sandboxCommand(args string) tea.Cmd {
	command := strings.TrimSpace("/sandbox " + args)
	pick := -1
	if word := strings.ToLower(strings.TrimSpace(args)); word != "" {
		pick = slices.IndexFunc(sandboxChoices, func(c struct {
			choice       config.Choice
			label, words string
		}) bool {
			return slices.Contains(strings.Fields(c.words), word)
		})
		if pick < 0 {
			m.sessionReply(command, i18n.Look(sandboxUsage), true)
			return nil
		}
	}
	dir, here := m.styleDir()
	if !here {
		m.sessionReply(command, i18n.T("The sandbox is set on the computer the session runs on."), true)
		return nil
	}
	st, err := config.LoadSettings()
	if err != nil {
		m.sessionReply(command, m.errText(err, command), true)
		return nil
	}
	switch st.Executor {
	case "docker":
		m.sessionReply(command, i18n.T("Commands run in a Docker container here (executor), so there is no sandbox to choose."), false)
		return nil
	case "none":
		m.sessionReply(command, i18n.T("No commands run here (executor is none), so there is no sandbox to choose."), false)
		return nil
	}
	c, sid, try := m.opts.Client, m.sessionID, m.opts.TrySandbox
	if e := m.viewedEntry(); e != nil {
		sid = e.SessionID
	}
	return func() tea.Msg {
		msg := sandboxReadyMsg{dirs: []string{dir}, pick: pick}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if c != nil && sid != "" {
			tasks, _ := c.ListTasks(ctx, map[string]string{"session_id": sid}) // the daemon looks itself; this is what the panel says
			for _, t := range tasks {
				for _, d := range append(strings.Split(t.Metadata["sandbox_dirs"], "\n"), t.Metadata["settings_dir"], t.Metadata["project_dir"]) {
					if d != "" && !slices.Contains(msg.dirs, d) {
						msg.dirs = append(msg.dirs, d)
					}
				}
			}
		}
		if try != nil {
			if err := try(ctx); err != nil {
				msg.missing = i18n.T("the sandbox did not start just now: ") + err.Error()
				if errors.Is(err, sandbox.ErrMissing) {
					msg.missing = i18n.T("there is no sandbox on this computer: ") + sandbox.Reason(err)
				}
			}
		}
		return msg
	}
}

func (m *model) applySandboxReady(msg sandboxReadyMsg) {
	v := &sandboxView{dirs: msg.dirs, missing: msg.missing, closed: config.HostsClosedBy(msg.dirs)}
	if msg.pick >= 0 {
		m.chooseSandbox(v, msg.pick)
		return
	}
	now, err := config.SandboxSettingIn(v.dirs)
	if err != nil {
		m.sessionReply("/sandbox", i18n.T("No command runs until this is corrected: ")+m.errText(err, "/sandbox"), true)
		return
	}
	switch {
	case !now.On():
		v.current = 2
	case !now.AutoAllowed():
		v.current = 1
	}
	if now.On() {
		v.outside = now.ExcludedCommands
	}
	v.sel = v.current
	m.info = &infoSheet{tabs: []string{"Sandbox"}, sandbox: v}
	m.menuOpen, m.mentionOpen = false, false
}

// chooseSandbox saves a choice and says what is in force with it.
func (m *model) chooseSandbox(v *sandboxView, pick int) {
	c := sandboxChoices[pick]
	command := "/sandbox " + strings.Fields(c.words)[0]
	if c.choice != "" && v.missing != "" {
		m.sessionReply(command, i18n.T("Not changed: ")+termtext.Printable(v.missing), true)
		return
	}
	if err := config.SetSandboxChoice(v.dirs[0], c.choice); err != nil {
		m.sessionReply(command, i18n.T("Not saved. ")+m.errText(err, command), true)
		return
	}
	now, err := config.SandboxSettingIn(v.dirs)
	if err != nil {
		m.sessionReply(command, i18n.T("No command runs until this is corrected: ")+m.errText(err, command), true)
		return
	}
	by := strings.Join(config.SandboxedBy(v.dirs[0], v.dirs), ", ")
	var text string
	switch {
	case !now.On():
		text = i18n.T("Sandbox off for this project: commands run with your own rights.")
	case c.choice == "":
		text = i18n.F("The sandbox stays on (%s): %s asks for it. /sandbox off is kept for this project.", now.ModeName(), by)
	case now.AutoAllowed():
		text = i18n.T("✓ Sandbox enabled with auto-allow: commands in it run without a question.")
	default:
		text = i18n.T("✓ Sandbox enabled with regular bash permissions")
		if c.choice == config.SandboxAuto {
			text += i18n.T(": your settings turn auto-allow off.")
		}
	}
	if now.On() && v.closed != "" {
		text += "\n" + closedHosts(v.closed)
	}
	if !now.On() || c.choice != "" {
		text += "\n" + i18n.T("It counts from the next turn, in every conversation in this project.")
	}
	m.sessionReply(command, text, false)
}

// closedHosts says why no host is offered after a turn.
func closedHosts(by string) string {
	return i18n.F("Commands in it reach listed hosts only, and no other can be allowed from here: %s.", termtext.Printable(by))
}

func (m *model) handleSandboxKey(msg tea.KeyMsg) {
	v := m.info.sandbox
	switch key := msg.String(); key {
	case "esc", "q", "ctrl+c":
		m.info = nil
	case "up", "k":
		v.sel = max(0, v.sel-1)
	case "down", "j", "tab":
		v.sel = min(len(sandboxChoices)-1, v.sel+1)
	case "1", "2", "3", "enter":
		if key != "enter" {
			v.sel = int(key[0] - '1')
		}
		m.info = nil
		m.chooseSandbox(v, v.sel)
	}
}

func (m *model) sandboxTab() []string {
	v, st := m.info.sandbox, m.styles
	out := []string{i18n.T("Commands in the sandbox can write in the project folder only, and have no network unless sandboxNetwork is on."), ""}
	if v.closed != "" {
		out = []string{i18n.T("Commands in the sandbox can write in the project folder only. ") + closedHosts(v.closed), ""}
	}
	if v.missing != "" {
		out = append(out, st.yellow.Render(capitalize(termtext.Printable(v.missing))), "")
	}
	for i, c := range sandboxChoices {
		row := "  " + string(rune('1'+i)) + ". " + i18n.Look(c.label)
		if i == v.sel {
			row = "❯" + row[1:]
		}
		if i == v.current {
			row += " ✓"
		}
		if i == v.sel {
			row = st.bold.Render(row)
		}
		out = append(out, st.hit(hitEnter, i, i == v.sel)+row)
	}
	if len(v.outside) > 0 {
		out = append(out, "", i18n.F("Not in the sandbox, by excludedCommands: %s", termtext.Printable(strings.Join(v.outside, ", "))))
	}
	if by := config.SandboxedBy(v.dirs[0], v.dirs); len(by) > 0 {
		out = append(out, "", i18n.F("Always on here, asked for by %s. What you choose can only add to it.", strings.Join(by, ", ")))
	}
	return append(out, "", st.dim.Render(i18n.T("Kept for this project, in your OnlyBash folder")))
}
