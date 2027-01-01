package web

import (
	"context"
	"encoding/json"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/mentions"
)

func (b *browser) names(session, query string, isNew bool) (int, []string) {
	b.l.t.Helper()
	st, body := b.do("POST", "/web/sessions/"+session+"/files", map[string]any{"query": query, "new": isNew}, nil)
	var in struct{ Files []string }
	_ = json.Unmarshal([]byte(body), &in)
	return st, in.Files
}

// The names after an @: those of the conversation's folder, without what is
// ignored and what a Read rule is about. A named file goes along by the
// daemon's rules, and only one of that folder that a person named.
func TestFilesAfterAt(t *testing.T) {
	l := newLab(t, nil)
	b := l.browser()
	for name, text := range map[string]string{".gitignore": "ignored/\n", "notes/a.txt": "the first note", "notes/b.txt": "b", "ignored/c.txt": "c", "keys/d.txt": "the key",
		"../outside.txt": "from outside", ".onlybash/settings.json": `{"permissions":{"deny":["Read(./keys/**)"],"ask":["Read(./notes/b.txt)"]}}`} {
		l.write(filepath.Join(l.dir, filepath.FromSlash(name)), text)
	}
	k := l.over(l.turn("hello", core.PermManual, nil).ID)

	st, all := b.names(k.SessionID, "", false)
	if st != 200 || !slices.Contains(all, "notes/a.txt") || !slices.Contains(all, "notes/") {
		t.Fatalf("%d %q", st, all)
	}
	for _, query := range []string{"", "c.txt", "d.txt", "b.txt", "outside", "../"} {
		if _, got := b.names(k.SessionID, query, false); strings.Contains(strings.Join(got, "\n"), "c.txt") || slices.Contains(got, "keys/d.txt") || slices.Contains(got, "notes/b.txt") || strings.Contains(strings.Join(got, "\n"), "outside") {
			t.Errorf("%q: %q", query, got)
		}
	}
	if _, got := b.names(k.SessionID, "atx", false); len(got) != 1 || got[0] != "notes/a.txt" {
		t.Errorf("%q", got)
	}
	if runtime.GOOS != "windows" {
		l.write(filepath.Join(l.dir, "notes", "zebra\nplain.txt"), "x")
		l.write(filepath.Join(l.dir, "notes", "zebra.txt"), "x")
		l.until("the new file", func() bool {
			_, got := b.names(k.SessionID, "zebra", false)
			return slices.Contains(got, "notes/zebra.txt")
		})
		if _, got := b.names(k.SessionID, "zebra", false); len(got) != 1 {
			t.Errorf("a name with a line break is offered: %q", got)
		}
	}
	if st, _ := b.names(k.SessionID, strings.Repeat("a", 301), false); st != 400 {
		t.Error(st)
	}
	if st, _ := b.names(k.SessionID, "", true); st != 403 {
		t.Errorf("for a new conversation, which is off: %d", st)
	}
	l.allowNew("true")
	if st, got := b.names(k.SessionID, "a.txt", true); st != 200 || !slices.Contains(got, "notes/a.txt") {
		t.Errorf("for a new conversation: %d %q", st, got)
	}

	outside := filepath.Join(filepath.Dir(l.dir), "outside.txt")
	text := "Read @notes/a.txt, @keys/d.txt @../outside.txt @" + filepath.ToSlash(outside) + " @~/x @srv:x://y and @README and " + mentions.Written(`say "hi" .txt`)
	st, body := b.do("POST", "/web/sessions/"+k.SessionID+"/send", map[string]any{"id": "files-0001", "text": text,
		"mentions": []string{"notes/a.txt", "keys/d.txt", "../outside.txt", filepath.ToSlash(outside), "~/x", "srv:x://y", "not/in/the/text", `say "hi" .txt`}}, nil)
	var out sent
	if st != 202 || json.Unmarshal([]byte(body), &out) != nil {
		t.Fatalf("%d %s", st, body)
	}
	if got := l.over(out.TaskID).Metadata[core.MetaFileMentions]; got != "notes/a.txt\nkeys/d.txt\nsay \"hi\" .txt" {
		t.Errorf("%q", got)
	}
	var said strings.Builder
	if err := l.api.EachTranscriptEntry(context.Background(), k.SessionID, func(dec *json.Decoder) error {
		var e struct{ Role, Content string }
		err := dec.Decode(&e)
		if e.Role == "user" {
			said.WriteString(e.Content)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if s := said.String(); !strings.Contains(s, "the first note") || strings.Contains(s, "the key") || strings.Contains(s, "from outside") {
		t.Errorf("what the model got: %s", s)
	}

	free := l.over(l.turn("no checks", core.PermBypass, nil).ID)
	if st, _ := b.names(free.SessionID, "", false); st != 403 {
		t.Errorf("without permission checks: %d", st)
	}
}
