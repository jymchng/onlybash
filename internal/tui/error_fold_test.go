package tui

import (
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

// longError is a provider failure far longer than the fold.
var longError = strings.Repeat("the upstream provider returned 503 Service Unavailable. ", 30)

// errorBlock returns the error's rows from body: the "✗ " line through the
// "(ctrl+o to expand)" hint, or through the blank line after a whole error.
func errorBlock(body string) string {
	i := strings.Index(body, "✗ ")
	if i < 0 {
		return ""
	}
	block := body[i:]
	if j := strings.Index(block, "\n\n"); j >= 0 {
		block = block[:j]
	}
	return block
}

// A long error is folded to errorFoldLines rows, ending in "…" and the
// ctrl+o hint, exactly as Claude Code draws it.
func TestLongErrorFolds(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	m.width, m.height = 120, 40
	m.history = append(m.history, m.errorLine(longError))

	block := errorBlock(stripANSI(m.conversationBody()))
	if !strings.HasPrefix(block, "✗ the upstream provider") {
		t.Fatalf("error line missing:\n%s", block)
	}
	if !strings.HasSuffix(block, "\n…\n  (ctrl+o to expand)") {
		t.Fatalf("fold tail missing:\n%s", block)
	}
	// The fold is the ten message rows, "…" and the hint.
	if n := len(strings.Split(block, "\n")); n != errorFoldLines+2 {
		t.Fatalf("folded to %d rows, want %d:\n%s", n, errorFoldLines+2, block)
	}
}

// ctrl+o expands the folded error in place (whole message, no hint) and
// folds it again on a second press.
func TestCtrlOTogglesFoldedError(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	m.width, m.height = 120, 40
	m.history = append(m.history, m.errorLine(longError))

	m = update(t, m, keyMsg("ctrl+o"))
	expanded := errorBlock(stripANSI(m.conversationBody()))
	if strings.Contains(expanded, "(ctrl+o to expand)") || strings.HasSuffix(expanded, "\n…") {
		t.Fatalf("fold tail still shown after ctrl+o:\n%s", expanded)
	}
	if n := strings.Count(expanded, "Service Unavailable"); n != 30 {
		t.Fatalf("expanded error holds %d of 12 repetitions:\n%s", n, expanded)
	}
	if n := len(strings.Split(expanded, "\n")); n <= errorFoldLines+2 {
		t.Fatalf("expanded error still %d rows:\n%s", n, expanded)
	}

	m = update(t, m, keyMsg("ctrl+o"))
	if block := errorBlock(stripANSI(m.conversationBody())); !strings.HasSuffix(block, "\n…\n  (ctrl+o to expand)") {
		t.Fatalf("second ctrl+o did not fold:\n%s", block)
	}
}

// A short failure is drawn whole with no fold hint, and ctrl+o leaves it (and
// the transcript) alone.
func TestShortErrorNotFolded(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	m.width, m.height = 120, 40
	m.history = append(m.history, m.errorLine("provider: 401 unauthorized"))

	block := errorBlock(stripANSI(m.conversationBody()))
	if block != "✗ provider: 401 unauthorized" {
		t.Fatalf("short error:\n%s", block)
	}
	if m.toggleFoldedError() {
		t.Fatal("nothing to expand")
	}
}

// The compaction rows are block openers like the turn summary: at column 0,
// not indented under a tool row.
func TestCompactionRowsAreNotIndented(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	m.width, m.height = 100, 40
	m.history = append(m.history, RenderEvent(&m.opts, &core.Event{Type: "context.compacting"}))
	m.history = append(m.history, RenderEvent(&m.opts, &core.Event{Type: "context.compacted",
		Data: map[string]any{"tokens_before": float64(10), "tokens_after": float64(79)}}))

	body := stripANSI(m.conversationBody())
	for _, want := range []string{"\n✻ Compacting conversation…\n", "\n✻ Conversation compacted · 10 → 79 tokens\n"} {
		if !strings.Contains(body, want) {
			t.Fatalf("missing %q in:\n%s", want, body)
		}
	}
	for _, wrong := range []string{"  ✻ Compacting", "  ✻ Conversation compacted"} {
		if strings.Contains(body, wrong) {
			t.Fatalf("compaction row indented (%q):\n%s", wrong, body)
		}
	}
}
