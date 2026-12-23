package tui

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	goruntime "runtime"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/shell"
)

// statusLineMsg carries the statusLine command's output.
type statusLineMsg struct{ text string }

// refreshStatusLine runs the statusLine command, as Claude Code does: the
// session as JSON on stdin, the first line of stdout (colours kept) shown
// under the footer. It is given two seconds.
func (m *model) refreshStatusLine() tea.Cmd {
	command := m.opts.StatusLineCommand
	if command == "" {
		return nil
	}
	cwd, _ := os.Getwd()
	session := map[string]any{
		"session_id": m.sessionID,
		"cwd":        cwd,
		"model":      map[string]any{"id": m.opts.Model, "display_name": m.opts.Model},
		"workspace":  map[string]any{"current_dir": cwd, "project_dir": cwd},
		"version":    m.opts.Version,
		"cost":       map[string]any{"total_cost_usd": m.sessCost},
		"context_window": map[string]any{
			"used_tokens": m.ctxUsed, "autocompact_tokens": m.ctxLimit, "used_percentage": m.ctxPercent,
		},
		"permission_mode": string(m.opts.Permission),
	}
	if m.vim != nil {
		session["vim"] = map[string]any{"mode": m.vim.mode.String()}
	}
	input, _ := json.Marshal(session)
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		cmd := shell.Command(ctx, statusShell(), command)
		cmd.Stdin = bytes.NewReader(input)
		out, err := cmd.Output()
		if err != nil && len(out) == 0 {
			return statusLineMsg{}
		}
		line, _, _ := strings.Cut(strings.TrimRight(string(out), "\n"), "\n")
		return statusLineMsg{text: strings.TrimRight(line, "\r")}
	}
}

// statusLineCommand runs /statusline [command|off]: it shows the status
// line command, or sets it (saved as statusLine in the user settings).
func (m *model) statusLineCommand(args string) tea.Cmd {
	arg := strings.TrimSpace(args)
	command := strings.TrimSpace("/statusline " + args)
	switch arg {
	case "":
		if m.opts.StatusLineCommand == "" {
			m.sessionReply(command, `No status line. Set one with /statusline <shell command>; it gets the session as JSON on stdin (model, cwd, cost, context_window …) and its first line of output shows under the footer. E.g. /statusline echo "$(basename "$PWD") · $(git branch --show-current 2>/dev/null)"`, false)
		} else {
			m.sessionReply(command, "Status line command: "+m.opts.StatusLineCommand+" · /statusline off to remove", false)
		}
		return nil
	case "off", "none", "remove":
		m.opts.StatusLineCommand, m.statusText = "", ""
		if err := saveStatusLine(""); err != nil {
			m.sessionReply(command, "Status line off for now, but not saved. "+m.errText(err, command), true)
		} else {
			m.sessionReply(command, "Status line removed.", false)
		}
		return nil
	}
	m.opts.StatusLineCommand = arg
	text := "Status line set. It runs after each turn."
	if err := saveStatusLine(arg); err != nil {
		text += " Not saved. " + m.errText(err, "/statusline …")
	}
	m.sessionReply(command, text, false)
	return m.refreshStatusLine()
}

// saveStatusLine writes the statusLine setting (empty removes it).
var saveStatusLine = func(command string) error {
	if command == "" {
		return config.SetSetting("statusLine", "")
	}
	line := config.StatusLine{Type: "command", Command: command}
	if st, err := config.LoadSettings(); err == nil && st.StatusLine != nil {
		line.HideVimModeIndicator = st.StatusLine.HideVimModeIndicator
	}
	b, _ := json.Marshal(line)
	return config.SetSetting("statusLine", string(b))
}

// statusShell runs the status line: sh, or on Windows the bash tool's shell.
func statusShell() string {
	if goruntime.GOOS == "windows" {
		return shell.Path()
	}
	return "sh"
}
