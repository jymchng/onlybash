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
	"github.com/jymchng/onlybash/internal/sandbox"
	"github.com/jymchng/onlybash/internal/termtext"
)

// sandboxChoices are the panel's rows, and what may be typed after /sandbox.
var sandboxChoices = []struct {
	choice       config.Choice
	label, words string
}{
	{config.SandboxAuto, "Sandbox commands, with auto-allow", "auto-allow"},
	{config.SandboxAsk, "Sandbox commands, with regular permissions", "regular on"},
	{"", "No sandbox", "off"},
}

const sandboxUsage = "Usage: /sandbox [auto-allow|regular|off]"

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
			m.sessionReply(command, sandboxUsage, true)
			return nil
		}
	}
	dir, here := m.styleDir()
	if !here {
		m.sessionReply(command, "The sandbox is set on the computer the session runs on.", true)
		return nil
	}
	st, err := config.LoadSettings()
	if err != nil {
		m.sessionReply(command, m.errText(err, command), true)
		return nil
	}
	switch st.Executor {
	case "docker":
		m.sessionReply(command, "Commands run in a Docker container here (executor), so there is no sandbox to choose.", false)
		return nil
	case "none":
		m.sessionReply(command, "No commands run here (executor is none), so there is no sandbox to choose.", false)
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
				msg.missing = "the sandbox did not start just now: " + err.Error()
				if errors.Is(err, sandbox.ErrMissing) {
					msg.missing = "there is no sandbox on this computer: " + sandbox.Reason(err)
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
		m.sessionReply("/sandbox", "No command runs until this is corrected: "+m.errText(err, "/sandbox"), true)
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
		m.sessionReply(command, "Not changed: "+termtext.Printable(v.missing), true)
		return
	}
	if err := config.SetSandboxChoice(v.dirs[0], c.choice); err != nil {
		m.sessionReply(command, "Not saved. "+m.errText(err, command), true)
		return
	}
	now, err := config.SandboxSettingIn(v.dirs)
	if err != nil {
		m.sessionReply(command, "No command runs until this is corrected: "+m.errText(err, command), true)
		return
	}
	by := strings.Join(config.SandboxedBy(v.dirs[0], v.dirs), ", ")
	var text string
	switch {
	case !now.On():
		text = "Sandbox off for this project: commands run with your own rights."
	case c.choice == "":
		text = "The sandbox stays on (" + now.ModeName() + "): " + by + " asks for it. /sandbox off is kept for this project."
	case now.AutoAllowed():
		text = "✓ Sandbox enabled with auto-allow: commands in it run without a question."
	default:
		text = "✓ Sandbox enabled with regular bash permissions"
		if c.choice == config.SandboxAuto {
			text += ": your settings turn auto-allow off."
		}
	}
	if now.On() && v.closed != "" {
		text += "\n" + closedHosts(v.closed)
	}
	if !now.On() || c.choice != "" {
		text += "\nIt counts from the next turn, in every conversation in this project."
	}
	m.sessionReply(command, text, false)
}

// closedHosts says why no host is offered after a turn.
func closedHosts(by string) string {
	return "Commands in it reach listed hosts only, and no other can be allowed from here: " + termtext.Printable(by) + "."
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
	out := []string{"Commands in the sandbox can write in the project folder only, and have no network unless sandboxNetwork is on.", ""}
	if v.closed != "" {
		out = []string{"Commands in the sandbox can write in the project folder only. " + closedHosts(v.closed), ""}
	}
	if v.missing != "" {
		out = append(out, st.yellow.Render("T"+termtext.Printable(v.missing[1:])), "")
	}
	for i, c := range sandboxChoices {
		row := "  " + string(rune('1'+i)) + ". " + c.label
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
		out = append(out, "", "Not in the sandbox, by excludedCommands: "+termtext.Printable(strings.Join(v.outside, ", ")))
	}
	if by := config.SandboxedBy(v.dirs[0], v.dirs); len(by) > 0 {
		out = append(out, "", "Always on here, asked for by "+strings.Join(by, ", ")+". What you choose can only add to it.")
	}
	return append(out, "", st.dim.Render("Kept for this project, in your OnlyBash folder"))
}
