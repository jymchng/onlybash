package tui

import (
	"fmt"
	"strings"
	"testing"
)

func userEntries(from, to int) []map[string]any {
	var es []map[string]any
	for i := from; i < to; i++ {
		es = append(es, map[string]any{"role": "user", "content": fmt.Sprintf("message number %d", i)})
	}
	return es
}

// PRD-049 S49-3/S49-4: a tail-first resume draws the newest entries and a
// row for the rest; once the whole transcript arrives the body equals a
// full render.
func TestTailFirstResume(t *testing.T) {
	o := plainOpts()
	o.SessionID = "ses_x"
	o.History, o.HistoryEarlier = userEntries(4800, 5000), 4800
	m := newModel(o)
	body := stripANSI(m.conversationBody())
	if !strings.Contains(body, "message number 4999") || !strings.Contains(body, "4800 earlier messages (loading)") || strings.Contains(body, "message number 4799") {
		t.Fatalf("tail render wrong:\n%.400s", body)
	}
	m.applyEarlier(earlierLoadedMsg{session: "ses_x", entries: userEntries(0, 5000)})
	got := stripANSI(m.conversationBody())
	full := o
	full.History, full.HistoryEarlier = userEntries(0, 5000), 0
	want := stripANSI(newModel(full).conversationBody())
	if got != want {
		t.Fatal("body after loading differs from a full render")
	}
	if m.earlierAt != 0 {
		t.Fatal("row index kept")
	}
}

// S49-6: an older server sends everything: no row, nothing to load.
func TestResumeWithoutEarlier(t *testing.T) {
	o := plainOpts()
	o.History = userEntries(0, 10)
	m := newModel(o)
	if m.earlierAt != 0 || m.loadEarlier() != nil || strings.Contains(stripANSI(m.conversationBody()), "earlier messages") {
		t.Fatal("row without earlier entries")
	}
}

// S49-5: redraws of a saved agent transcript with no new entries render it
// once; a new width or new entries render again.
func TestAgentTranscriptRenderCached(t *testing.T) {
	v := &agentView{entries: userEntries(0, 300)}
	o, st := plainOpts(), newStyles(true)
	first := v.transcriptBody(o, st, 80)
	for i := 0; i < 100; i++ {
		if v.transcriptBody(o, st, 80) != first {
			t.Fatal("render changed")
		}
	}
	if v.renders != 1 {
		t.Fatalf("rendered %d times", v.renders)
	}
	v.transcriptBody(o, st, 60)
	v.entries = userEntries(0, 301)
	v.transcriptBody(o, st, 60)
	if v.renders != 3 {
		t.Fatalf("rendered %d times, want 3", v.renders)
	}
}
