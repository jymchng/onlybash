package core

import (
	"fmt"
	"strings"
)

// Shown is what a person sees of a user entry whose content has more in it,
// which the daemon added for the model: a note about the mode, a skill's
// instructions, a hook's text, files, notices.
type Shown struct {
	// Text is what the person typed; "" when nobody typed anything.
	Text string `json:"text,omitempty"`
	// Files are the lines for the files mentioned in the prompt.
	Files []string `json:"files,omitempty"`
	// Notices are the rows above the prompt.
	Notices []Notice `json:"notices,omitempty"`
}

// Notice is a row about background work.
type Notice struct {
	_    [0]func()
	Text string `json:"text"`
	// State is "completed", "failed", "stopped" or "" for any other news.
	State string `json:"state,omitempty"`
	// Detail is the text under the row, at most 500 characters.
	Detail string `json:"detail,omitempty"`
	// Channel marks a message that no client knows of before a turn takes it.
	Channel bool `json:"-"`
}

// Label names the entry in a list: what was typed, else the first notice.
func (s *Shown) Label() string {
	if s.Text == "" && len(s.Notices) > 0 {
		return s.Notices[0].Text
	}
	return s.Text
}

// ShellNotice is the row for an ended background command. exit is nil for one
// that did not run.
func ShellNotice(title string, killed bool, exit *int) Notice {
	switch {
	case killed:
		return Notice{Text: fmt.Sprintf("Task %q was stopped by the user", title), State: "stopped"}
	case exit == nil:
		return Notice{Text: fmt.Sprintf("Background command %q failed to run", title), State: "failed"}
	case *exit == 0:
		return Notice{Text: fmt.Sprintf("Background command %q completed (exit code 0)", title), State: "completed"}
	}
	return Notice{Text: fmt.Sprintf("Background command %q failed (exit code %d)", title, *exit), State: "failed"}
}

// MonitorNotice is the row for the end of a plugin's monitor.
func MonitorNotice(title string, killed bool, exit *int) Notice {
	switch name := fmt.Sprintf("Monitor %q", title); {
	case killed:
		return Notice{Text: name + " was stopped by the user", State: "stopped"}
	case exit == nil:
		return Notice{Text: name + " failed to run", State: "failed"}
	default:
		return Notice{Text: fmt.Sprintf("%s ended (exit code %d)", name, *exit)}
	}
}

// CallNotice is the row for the end of a call to an MCP server that went to
// the background; exit is 0 unless it failed.
func CallNotice(title string, killed bool, exit *int) Notice {
	name := fmt.Sprintf("MCP call %q", title)
	switch {
	case killed:
		return Notice{Text: name + " was stopped by the user", State: "stopped"}
	case exit == nil || *exit != 0:
		return Notice{Text: name + " failed", State: "failed"}
	}
	return Notice{Text: name + " completed", State: "completed"}
}

// SessionNotice is the row for news from another session: a message (kind is
// "message"), else the end of its turn. An asyncRewake hook's news (kind is
// "hook", name its event) goes the same way, and so do two subagents that only
// answered each other ("agents").
func SessionNotice(kind, name, outcome, detail string) Notice {
	if kind == NoticeSeveral {
		return Notice{Text: fmt.Sprintf("Session %q goes on by itself: %s", name, outcome), Detail: clipNotice(detail)}
	}
	if kind == "message" {
		return Notice{Text: fmt.Sprintf("Message from session %q", name), Detail: clipNotice(detail)}
	}
	if kind == "agents" { // name says which two
		return Notice{Text: name + " were stopped from writing to each other", State: "stopped", Detail: clipNotice(detail)}
	}
	if name == "DirectoryAdded" && kind == "hook" {
		return Notice{Text: "The hooks for the added folder ran", Detail: clipNotice(detail)}
	}
	if kind == "hook" {
		return Notice{Text: "A background " + name + " hook reports a problem", State: "failed", Detail: clipNotice(detail)}
	}
	return Notice{Text: fmt.Sprintf("Session %q finished: %s", name, outcome), Detail: clipNotice(detail)}
}

// ChannelNotice is the row for a message that came through a channel.
func ChannelNotice(server string, meta map[string]string, text string) Notice {
	from := server
	for _, k := range []string{"user", "sender", "from"} {
		if meta[k] != "" {
			from += " · " + clipNotice(meta[k])
			break
		}
	}
	return Notice{Text: "← " + from + ": " + clipNotice(text), Channel: true}
}

// NoticeSeveral is the kind of a notice that several were put together in; its
// outcome counts them.
const NoticeSeveral = "several"

// NoticeFrom is the row for a notice that is only text: its first line, and
// the rest under it.
func NoticeFrom(text string) Notice {
	head, rest, _ := strings.Cut(strings.TrimSpace(text), "\n")
	return Notice{Text: clipNotice(head), Detail: clipNotice(rest)}
}

// clipNotice keeps a row small: the whole text is in the entry's content.
func clipNotice(s string) string {
	const most = 500
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > most {
		return string(r[:most]) + "…"
	}
	return s
}
