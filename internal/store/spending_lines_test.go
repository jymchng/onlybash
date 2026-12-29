package store

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

// A daemon that runs for months does not add a line for each reply for good.
func TestSpendingFileIsBounded(t *testing.T) {
	dir := t.TempDir()
	m, err := OpenMemoryFile(filepath.Join(dir, "state.json"))
	must(t, err)
	for range 3000 {
		must(t, m.AddSpending(t.Context(), core.Spending{Day: "2026-12-28", Project: "p", Model: "m", Provider: "x", InputTokens: 1}))
	}
	b, err := os.ReadFile(filepath.Join(dir, SpendingFile))
	must(t, err)
	if n := bytes.Count(b, []byte{'\n'}); n > 1100 {
		t.Errorf("%d lines", n)
	}
	list, err := m.ListSpending(t.Context(), "")
	if err != nil || len(list) != 1 || list[0].InputTokens != 3000 {
		t.Errorf("%+v %v", list, err)
	}
}
