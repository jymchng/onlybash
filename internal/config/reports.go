package config

import (
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ReportsDir has the reports of /insights.
func ReportsDir() string { return filepath.Join(Home(), "usage-data") }

// DropReports deletes the reports of /insights that were written before then.
func DropReports(before time.Time) {
	dir := ReportsDir()
	if fi, err := os.Lstat(dir); err != nil || !fi.IsDir() { // no link
		return
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if !e.Type().IsRegular() || !strings.HasPrefix(e.Name(), "report") {
			continue
		}
		if fi, err := e.Info(); err == nil && fi.ModTime().Before(before) {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}
