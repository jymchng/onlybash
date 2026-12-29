package tui

import (
	"strings"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/termtext"
)

// styleDir is the folder of the conversation on screen. here is false when
// it runs on another computer, whose settings are not these.
func (m *model) styleDir() (dir string, here bool) {
	if e := m.viewedEntry(); e != nil && e.Directory != "" {
		return e.Directory, !strings.Contains(e.TaskID, ":") // host:task
	}
	return projectDir(&m.opts), !m.opts.RemoteServer
}

func styleElsewhere() string { return i18n.T("set on the computer the session runs on") }

// styleRow is "Output style" in /status and /config.
func (m *model) styleRow() [2]string {
	text := styleElsewhere()
	if name, problem, here := m.activeStyle(); here {
		text = strings.TrimSpace(name + " " + termtext.Printable(problem))
	}
	return [2]string{i18n.T("Output style"), text}
}

func (m *model) activeStyle() (name, problem string, here bool) {
	dir, here := m.styleDir()
	if !here {
		return "", "", false
	}
	sources := strings.Split(m.opts.SettingSources, ",")
	if m.opts.Bare || m.opts.SafeMode {
		sources = []string{"none"}
	} else if m.opts.SettingSources == "" {
		sources = nil
	}
	s, problem := config.ActiveOutputStyle(dir, sources)
	return s.Name, problem, true
}

// outputStyleCommand is /output-style [name] (docs/output-styles.md).
func (m *model) outputStyleCommand(args string) {
	command := strings.TrimSpace("/output-style " + args)
	dir, here := m.styleDir()
	if !here {
		m.sessionReply(command, i18n.F("The output style is %s.", styleElsewhere()), true)
		return
	}
	text, err := config.OutputStyleCommand(dir, strings.TrimSpace(args))
	if err != nil {
		text = m.errText(err, command)
	} else if args != "" { // this choice is newer than --settings
		if flag, err := config.DropFlagStyle(); err == nil {
			m.opts.Settings = flag
		}
	}
	m.sessionReply(command, text, err != nil)
}
