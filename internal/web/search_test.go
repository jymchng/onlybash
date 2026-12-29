package web

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
)

func (b *browser) find(words string) (out findings) {
	b.l.t.Helper()
	st, body := b.do("POST", "/web/search", map[string]string{"query": words}, nil)
	if st != 200 || json.Unmarshal([]byte(body), &out) != nil {
		b.l.t.Fatalf("%s: %d %s", words, st, body)
	}
	return out
}

func TestSearch(t *testing.T) {
	l := newLab(t, func(_ context.Context, req model.Request) model.Message {
		return say("The answer is about\nthe Lighthouse of " + strings.ToUpper("alexandria") + ".")
	})
	b := l.browser()
	first := l.over(l.turn("count the ships", core.PermManual, map[string]string{"append_system_prompt": "s3cretword"}).ID)
	named := l.over(l.turn("second", core.PermManual, nil).ID)
	if err := l.api.RenameSession(context.Background(), named.SessionID, "Harbour plans"); err != nil {
		t.Fatal(err)
	}
	put := l.over(l.turn("third", core.PermManual, nil).ID)
	if err := l.api.PutTranscript(context.Background(), put.SessionID, map[string]any{"entries": []map[string]any{
		{"role": "user", "content": "typed\n\naddedword", "shown": map[string]any{"text": "typed"}},
		{"role": "assistant", "content": "done"},
	}}); err != nil {
		t.Fatal(err)
	}

	// By what was said, in any case; the newest first.
	got := b.find("  lighthouse OF alex ")
	if len(got.Found) != 2 || got.Found[0].ID != named.SessionID || got.Found[1].ID != first.SessionID {
		t.Fatalf("%+v", got)
	}
	if f := got.Found[1]; f.Role != "assistant" || f.Text != "the Lighthouse of ALEXANDRIA." || f.Input != "count the ships" || f.At.IsZero() || strings.Contains(f.Folder, "/") {
		t.Errorf("%+v", f)
	}
	if got.Searched != 3 || got.More || got.Unread != 0 {
		t.Errorf("%+v", got)
	}
	// By the name.
	if got := b.find("harbour"); len(got.Found) != 1 || got.Found[0].Title != "Harbour plans" || got.Found[0].Text != "" {
		t.Errorf("%+v", got)
	}
	// Not by what the run added, nor by settings.
	for _, words := range []string{"addedword", "s3cretword", "nothing has this"} {
		if got := b.find(words); len(got.Found) != 0 || got.Searched != 3 {
			t.Errorf("%s: %+v", words, got)
		}
	}
	// One that is put away is found, and marked.
	if err := l.api.Archive(context.Background(), named.SessionID, true); err != nil {
		t.Fatal(err)
	}
	if got := b.find("harbour"); len(got.Found) != 1 || !got.Found[0].Archived {
		t.Errorf("%+v", got)
	}

	for _, words := range []string{"", " x ", strings.Repeat("x", 201)} {
		if st, body := b.do("POST", "/web/search", map[string]string{"query": words}, nil); st != 400 {
			t.Errorf("%d characters: %d %s", len(words), st, body)
		}
	}
	// Two at once, and one that takes too long.
	l.web.differWait = 10 * time.Millisecond
	l.web.searches <- struct{}{}
	if st, body := b.do("POST", "/web/search", map[string]string{"query": "ships"}, nil); st != 503 || !strings.Contains(body, "busy") {
		t.Errorf("%d %s", st, body)
	}
	<-l.web.searches
	l.web.searchTime = -1 // over before it begins
	if got := b.find("ships"); !got.More || got.Searched != 0 {
		t.Errorf("%+v", got)
	}
}
