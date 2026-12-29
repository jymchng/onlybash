package tui

// Settings of the screen with Claude Code's names: the working line, times,
// and the terminal's own progress indicator.

import (
	"io"
	"math/rand"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/termtext"
)

// screen is what the settings say about the screen.
func (o *Options) screen() *config.Settings {
	if o.Screen == nil {
		return &config.Settings{}
	}
	return o.Screen
}

func turnedOff(b *bool) bool { return b != nil && !*b }

// randomVerb is a word for the working line.
func (o *Options) randomVerb() string {
	list, own := WorkingVerbs, len(WorkingVerbs)
	if v := o.screen().SpinnerVerbs; v != nil && len(v.Verbs) > 0 {
		if v.Mode == "replace" {
			list, own = nil, 0
		}
		list = append(list[:len(list):len(list)], v.Verbs...)
	}
	i := rand.Intn(len(list))
	if i < own {
		return i18n.Look(list[i])
	}
	return termtext.Printable(list[i])
}

// strftime has the directives of timeFormat, as layouts of the time package.
var strftime = strings.NewReplacer("%%", "%", "%H", "15", "%I", "03", "%l", "3", "%M", "04", "%S", "05", "%p", "PM", "%P", "pm",
	"%Y", "2006", "%y", "06", "%m", "01", "%d", "02", "%e", "_2", "%j", "002", "%b", "Jan", "%B", "January", "%a", "Mon", "%A", "Monday",
	"%F", "2006-01-02", "%T", "15:04:05", "%R", "15:04", "%D", "01/02/06", "%z", "-0700", "%Z", "MST")

// clock writes a time as timeFormat and timeZone say, with the date on another
// day than today unless the format is the person's own.
func (o *Options) clock(at time.Time) string {
	s := o.screen()
	at = at.Local()
	if s.TimeZone != "" {
		if zone, err := time.LoadLocation(s.TimeZone); err == nil {
			at = at.In(zone)
		}
	}
	layout := "15:04"
	switch s.TimeFormat {
	case "12-hour":
		layout = "3:04 PM"
	case "24-hour-utc":
		at, layout = at.UTC(), "15:04Z"
	default:
		if strings.Contains(s.TimeFormat, "%") {
			return termtext.Printable(formatTime(at, s.TimeFormat))
		}
	}
	if at.Format(time.DateOnly) != time.Now().In(at.Location()).Format(time.DateOnly) {
		layout = "2 Jan " + layout
	}
	return at.Format(layout)
}

// formatTime writes at by a strftime pattern. Only the directives are
// layouts: the text between them stays as it is.
func formatTime(at time.Time, pattern string) string {
	var b textBuilder
	for pattern != "" {
		i := strings.IndexByte(pattern, '%')
		if i < 0 || i+1 >= len(pattern) {
			b.WriteString(pattern)
			break
		}
		b.WriteString(pattern[:i])
		directive := pattern[i : i+2]
		if layout := strftime.Replace(directive); layout != directive && layout != "%" {
			directive = at.Format(layout)
		} else {
			directive = layout
		}
		b.WriteString(directive)
		pattern = pattern[i+2:]
	}
	return b.String()
}

// progressTerminal reports whether the terminal shows a program's progress on
// its tab or in the taskbar: ConEmu, Ghostty 1.2 and iTerm2 3.6.6 or later.
func progressTerminal(getenv func(string) string) bool {
	if getenv("TMUX") != "" || getenv("STY") != "" {
		return false
	}
	if getenv("ConEmuANSI") == "ON" {
		return true
	}
	need := map[string][3]int{"ghostty": {1, 2, 0}, "iTerm.app": {3, 6, 6}}[getenv("TERM_PROGRAM")]
	if need[0] == 0 {
		return false
	}
	var have [3]int
	for i, part := range strings.SplitN(getenv("TERM_PROGRAM_VERSION"), ".", 3) {
		for _, r := range part {
			if r < '0' || r > '9' {
				break
			}
			have[i] = have[i]*10 + int(r-'0')
		}
	}
	for i := range need {
		if have[i] != need[i] {
			return have[i] > need[i]
		}
	}
	return true
}

const progressOff = "\x1b]9;4;0\x07"

// showProgress tells the terminal when the session starts or stops working.
func (m *model) showProgress() tea.Cmd {
	if !m.progressBar || m.atWork() == m.progressOn {
		return nil
	}
	m.progressOn = !m.progressOn
	seq, out := progressOff, m.opts.Out
	if m.progressOn {
		seq = "\x1b]9;4;3\x07"
	}
	return func() tea.Msg {
		_, _ = io.WriteString(out, seq)
		return nil
	}
}
