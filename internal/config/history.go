package config

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"time"
)

// HistoryPath is the file of the prompts a person typed, one JSON object per
// line, newest last.
func HistoryPath() string { return filepath.Join(Home(), "history.jsonl") }

// RewriteHistory replaces the lines of the prompt history with those pick
// returns, through a temporary file and a rename. A lock file keeps two
// programs from doing it at once; lines appended meanwhile are carried over.
func RewriteHistory(path string, pick func(lines [][]byte) [][]byte) error {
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
	var b bytes.Buffer
	for _, l := range pick(bytes.Split(bytes.TrimRight(data, "\n"), []byte("\n"))) {
		b.Write(l)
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

// OldPrompts counts the prompts typed before the date, and with remove takes
// them out of the history. A line without a readable date stays.
func OldPrompts(before time.Time, remove bool) (int, error) {
	n := 0
	old := func(line []byte) bool {
		var e struct {
			Timestamp int64 `json:"timestamp"`
		}
		return json.Unmarshal(line, &e) == nil && e.Timestamp > 0 && e.Timestamp < before.UnixMilli()
	}
	data, err := os.ReadFile(HistoryPath())
	if os.IsNotExist(err) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	for line := range bytes.Lines(data) {
		if old(line) {
			n++
		}
	}
	if n == 0 || !remove {
		return n, nil
	}
	return n, RewriteHistory(HistoryPath(), func(lines [][]byte) [][]byte {
		var keep [][]byte
		for _, l := range lines {
			if !old(l) {
				keep = append(keep, l)
			}
		}
		return keep
	})
}
