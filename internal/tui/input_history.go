package tui

// Input history, as Claude Code's: ↑ in the input steps back
// through what was typed before in this project (prompts, slash commands,
// "!" shell lines), across sessions; ↓ steps forward and, past the newest,
// brings back the draft. Entries live in ~/.onlybash/history.jsonl, one
// JSON object per line, newest last.

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/envvar"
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

// loadInputHistory returns the project's newest entries, oldest first,
// without consecutive repeats. It reads the file from the end and stops
// once it has historyLimit of them, so its cost does not grow with the
// file (PRD-051).
func loadInputHistory(path, project string) []string {
	entries := readHistoryBackward(path, project, historyLimit+historyLimit/10)
	var out []string
	for i := len(entries) - 1; i >= 0; i-- {
		d := entries[i].Display
		if n := len(out); n > 0 && out[n-1] == d {
			continue
		}
		out = append(out, d)
	}
	if len(out) > historyLimit {
		out = out[len(out)-historyLimit:]
	}
	return out
}

// readHistoryBackward returns up to limit entries, newest first, of one
// project ("" for every project). It reads 256 KiB blocks from the end and
// decodes only lines that can belong to the project.
func readHistoryBackward(path, project string, limit int) []historyEntry {
	if path == "" || limit <= 0 {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil
	}
	var needle []byte
	if project != "" {
		q, _ := json.Marshal(project)
		needle = q
	}
	const block = 256 * 1024
	var (
		out      []historyEntry
		rest     []byte // the start of a line cut by the block boundary
		complete []byte
		pos      = st.Size()
	)
	take := func(line []byte) bool {
		if len(line) == 0 || (needle != nil && !bytes.Contains(line, needle)) {
			return false
		}
		var e historyEntry
		if json.Unmarshal(line, &e) != nil || e.Display == "" || (project != "" && e.Project != project) {
			return false
		}
		out = append(out, e)
		return len(out) >= limit
	}
	for pos > 0 {
		n := int64(block)
		if pos < n {
			n = pos
		}
		pos -= n
		// The block, then the cut line carried from the block after it.
		buf := make([]byte, n, int(n)+len(rest))
		if _, err := f.ReadAt(buf, pos); err != nil {
			return out
		}
		buf = append(buf, rest...)
		// Above the first newline is a line the next block completes,
		// unless this block starts the file.
		complete, rest = buf, nil
		if pos > 0 {
			i := bytes.IndexByte(buf, '\n')
			if i < 0 {
				rest = buf
				if len(rest) > 4*1024*1024 {
					return out // one absurd line: give up
				}
				continue
			}
			rest, complete = buf[:i], buf[i+1:]
		}
		if needle != nil {
			// bytes.Index is fast; collect the lines naming the project
			// front to back, then take them newest first.
			var lines [][]byte
			for off := 0; ; {
				j := bytes.Index(complete[off:], needle)
				if j < 0 {
					break
				}
				j += off
				start := bytes.LastIndexByte(complete[:j], '\n') + 1
				end := bytes.IndexByte(complete[j:], '\n')
				if end < 0 {
					end = len(complete)
				} else {
					end += j
				}
				lines = append(lines, complete[start:end])
				off = end
				if off >= len(complete) {
					break
				}
			}
			for i := len(lines) - 1; i >= 0; i-- {
				if take(bytes.TrimRight(lines[i], "\r")) {
					return out
				}
			}
			continue
		}
		for len(complete) > 0 {
			i := bytes.LastIndexByte(complete, '\n')
			line := complete[i+1:]
			complete = complete[:max(0, i)]
			if take(bytes.TrimRight(line, "\r")) {
				return out
			}
		}
	}
	return out
}

// historyMaxBytes is the size past which the history file is compacted
// (ONLYBASH_HISTORY_MAX_BYTES, default 4 MiB).
func historyMaxBytes() int64 {
	if n, ok := envvar.Int("ONLYBASH_HISTORY_MAX_BYTES"); ok && n > 0 {
		return int64(n)
	}
	return 4 << 20
}

// Compaction keeps the newest entries of each project and overall.
const (
	historyKeepPerProject = 1000
	historyKeepTotal      = 10000
)

// compactHistory rewrites the file with the newest historyKeepPerProject
// entries of each project, at most historyKeepTotal in all, through a
// temporary file and a rename. A lock file keeps two TUIs from compacting
// at once; lines another TUI appends while it runs are carried over.
func compactHistory(path string) error {
	lock := path + ".lock"
	lf, err := os.OpenFile(lock, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		if fi, serr := os.Stat(lock); serr == nil && time.Since(fi.ModTime()) > time.Minute {
			_ = os.Remove(lock) // left by a crash
		}
		return err
	}
	_ = lf.Close()
	defer os.Remove(lock)
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	read := int64(len(data))
	lines := bytes.Split(bytes.TrimRight(data, "\n"), []byte("\n"))
	perProject := map[string]int{}
	var keep [][]byte
	for i := len(lines) - 1; i >= 0 && len(keep) < historyKeepTotal; i-- {
		var e historyEntry
		if json.Unmarshal(lines[i], &e) != nil || e.Display == "" {
			continue
		}
		if perProject[e.Project] >= historyKeepPerProject {
			continue
		}
		perProject[e.Project]++
		keep = append(keep, lines[i])
	}
	var b bytes.Buffer
	for i := len(keep) - 1; i >= 0; i-- {
		b.Write(keep[i])
		b.WriteByte('\n')
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".history-*.jsonl")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(b.Bytes()); err != nil {
		_ = tmp.Close()
		return err
	}
	// Lines appended since the read go after the kept ones.
	if f, err := os.Open(path); err == nil {
		if _, err := f.Seek(read, io.SeekStart); err == nil {
			_, _ = io.Copy(tmp, f)
		}
		_ = f.Close()
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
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
	_, _ = f.Write(append(b, '\n'))
	fi, err := f.Stat()
	_ = f.Close()
	if err == nil && fi.Size() > historyMaxBytes() {
		go func() { _ = compactHistory(path) }()
	}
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
	// The file outlives the pictures: in another session the token would mean
	// another picture.
	for _, id := range m.picturesIn(text) {
		text = strings.ReplaceAll(text, imageToken(id), "")
	}
	if strings.TrimSpace(text) != "" {
		appendInputHistory(m.opts.HistoryFile, m.historyProject(), text)
	}
}

func (m *model) historyProject() string {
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
