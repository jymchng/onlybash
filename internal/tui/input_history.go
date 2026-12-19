package tui

// Input history, as Claude Code's: ↑ in the input steps back
// through what was typed before in this project (prompts, slash commands,
// "!" shell lines), across sessions; ↓ steps forward and, past the newest,
// brings back the draft. Entries live in ~/.onlybash/history.jsonl, one
// JSON object per line, newest last.

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/config"
)

// historyLimit bounds the entries loaded per project.
const historyLimit = 500

type historyEntry struct {
	Display   string `json:"display"`
	Project   string `json:"project"`
	Timestamp int64  `json:"timestamp"`
}

// HistoryPath is the input history file the CLI hands the TUI.
func HistoryPath() string { return filepath.Join(config.Home(), "history.jsonl") }

// loadInputHistory returns the project's entries, oldest first, without
// consecutive repeats.
func loadInputHistory(path, project string) []string {
	if path == "" {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for sc.Scan() {
		var e historyEntry
		if json.Unmarshal(sc.Bytes(), &e) != nil || e.Display == "" || e.Project != project {
			continue
		}
		if n := len(out); n > 0 && out[n-1] == e.Display {
			continue
		}
		out = append(out, e.Display)
	}
	if len(out) > historyLimit {
		out = out[len(out)-historyLimit:]
	}
	return out
}

// appendInputHistory saves one entry; errors are ignored (history is a
// convenience).
func appendInputHistory(path, project, text string) {
	if path == "" {
		return
	}
	b, err := json.Marshal(historyEntry{Display: text, Project: project, Timestamp: time.Now().UnixMilli()})
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.Write(append(b, '\n'))
}

// recordInput adds what was just submitted to the history.
func (m *model) recordInput(text string) {
	text = strings.TrimRight(text, "\n")
	if strings.TrimSpace(text) == "" {
		return
	}
	m.histPos, m.histDraft = -1, ""
	if n := len(m.inputHistory); n > 0 && m.inputHistory[n-1] == text {
		return
	}
	m.inputHistory = append(m.inputHistory, text)
	appendInputHistory(m.opts.HistoryFile, m.historyProject(), text)
}

func (m model) historyProject() string {
	if m.opts.Workspace != "" {
		return m.opts.Workspace
	}
	wd, _ := os.Getwd()
	return wd
}

// historyUp shows the entry before the one shown (the newest first time),
// keeping the draft. It reports false when there is no history.
func (m *model) historyUp() bool {
	if len(m.inputHistory) == 0 {
		return false
	}
	switch {
	case m.histPos < 0:
		m.histDraft = strings.Join(m.inputLines(), "\n") // every line of the draft
		m.histPos = len(m.inputHistory) - 1
	case m.histPos > 0:
		m.histPos--
	default:
		return true // at the oldest: stay
	}
	m.showHistory(m.inputHistory[m.histPos])
	return true
}

// historyDown steps toward the newest entry, then back to the draft.
func (m *model) historyDown() bool {
	if m.histPos < 0 {
		return false
	}
	if m.histPos < len(m.inputHistory)-1 {
		m.histPos++
		m.showHistory(m.inputHistory[m.histPos])
		return true
	}
	m.histPos = -1
	m.showHistory(m.histDraft)
	m.histDraft = ""
	return true
}

func (m *model) showHistory(text string) {
	m.setComposed(text)
	m.input.CursorEnd()
}
