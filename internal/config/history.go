package config

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/jymchng/onlybash/internal/disk"
)

// HistoryPath is the file of the prompts a person typed, one JSON object per
// line, newest last.
func HistoryPath() string { return filepath.Join(Home(), "history.jsonl") }

// RewriteHistory replaces the lines of the prompt history with those pick
// returns, or leaves it as it is for nil, through a temporary file and a rename. A lock file keeps two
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
	data, err := disk.ReadFile(path)
	if err != nil {
		return err
	}
	read := int64(len(data))
	keep := pick(bytes.Split(bytes.TrimRight(data, "\n"), []byte("\n")))
	if keep == nil {
		return nil
	}
	var b bytes.Buffer
	for _, l := range keep {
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
	return disk.Rename(tmp.Name(), path)
}

// OldPrompts counts the prompts typed before the date, and with remove takes
// them out of the history. A line without a readable date stays.
func OldPrompts(before time.Time, remove bool) (n int, err error) {
	err = RewriteHistory(HistoryPath(), func(lines [][]byte) [][]byte {
		keep := [][]byte{}
		for _, l := range lines {
			var e struct {
				Timestamp int64 `json:"timestamp"`
			}
			if json.Unmarshal(l, &e) == nil && e.Timestamp > 0 && e.Timestamp < before.UnixMilli() {
				n++
			} else {
				keep = append(keep, l)
			}
		}
		if n == 0 || !remove {
			return nil
		}
		return keep
	})
	if os.IsNotExist(err) {
		err = nil
	}
	return n, err
}
