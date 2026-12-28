package export

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/skills"
)

var when = time.Date(2026, 1, 2, 3, 4, 0, 0, time.UTC)

func server(t *testing.T, body string) *client.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if body == "" {
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":{"code":"not_found","message":"transcript"}}`)
			return
		}
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return client.New(srv.URL)
}

const talk = `{"version":1,"entries":[
{"role":"system","content":"hidden"},
{"role":"user","content":"fix\nit \u001b]52;c;eA==\u0007\u001b[31mred\u001b[0m\u202e"},
{"role":"assistant","content":"On it.","reasoning":{"text":"secret"},"tool_calls":[
 {"id":"a","name":"bash","arguments":"{\"command\":\"ls\"}"},{"id":"b","name":"bash","arguments":"{\"command\":\"pwd\\nid\"}"}]},
{"role":"tool","tool_call_id":"b","name":"bash","content":"{\"exit_code\":0,\"stdout\":\"/w\\n\",\"stderr\":\"\"}"},
{"role":"tool","tool_call_id":"a","name":"bash","content":"a ` + "```" + ` b"},
{"role":"assistant","content":7},
{"role":"assistant","content":"","tool_calls":[{"id":"c","name":"read","arguments":""}]},
{"role":"assistant","content":"Done."}],"later":{"x":[1]}}`

func TestConversation(t *testing.T) {
	c := server(t, talk)
	for _, tc := range []struct {
		name string
		md   bool
		want string
	}{
		{"plain", false, `My talk
Session ses_1, exported from OnlyBash on 2026-01-02 03:04 UTC.

❯ fix
  it red

● On it.

● Tool: bash
    command: ls
  ⎿ a ''' b

● Tool: bash
    command:
      pwd
      id
  ⎿ exit_code: 0
    stdout: /w

● [An entry that cannot be read]

● Tool: read
  ⎿ (no result)

● Done.

`},
		{"markdown", true, `# My talk

Session 'ses_1', exported from OnlyBash on 2026-01-02 03:04 UTC.

## User

fix
it red

## Assistant

On it.

**Tool: bash**

'''text
command: ls
'''

Result:

''''text
a ''' b
''''

**Tool: bash**

'''text
command:
  pwd
  id
'''

Result:

'''text
exit_code: 0
stdout: /w
'''

[An entry that cannot be read]

**Tool: read**

Result:

'''text
(no result)
'''

Done.

`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var b strings.Builder
			if err := Conversation(context.Background(), c, &b, Options{Title: "My\n talk\x1b[2J", Session: "ses_1", Time: when, Markdown: tc.md}); err != nil {
				t.Fatal(err)
			}
			if got := strings.ReplaceAll(b.String(), "`", "'"); got != tc.want {
				t.Errorf("got\n%s\nwant\n%s", got, tc.want)
			}
		})
	}
}

func TestLongResults(t *testing.T) {
	long := strings.Repeat("line\n", 100)
	wide := strings.Repeat("é", 3000)
	for _, tc := range []struct {
		name, in, end string
		all           bool
	}{
		{"lines", long, "line\n    [… 299 bytes more; export with --all for all of it]\n\n", false},
		{"bytes", wide, "é\n    [… 2.0 KB more; export with --all for all of it]\n\n", false},
		{"all", long, "line\n\n", true},
		{"forty lines are whole", strings.Repeat("line\n", 40), "line\n\n", false},
	} {
		var b strings.Builder
		w := New(&b, Options{All: tc.all})
		_ = w.Add(Entry{Role: "tool", Name: "x", Content: tc.in})
		if _, err := w.Close(); err != nil || !strings.HasSuffix(b.String(), tc.end) || strings.Contains(b.String(), "\uFFFD") {
			t.Errorf("%s: %v %q", tc.name, err, b.String()[max(0, b.Len()-90):])
		}
		if tc.all && strings.Count(b.String(), "line") != 100 {
			t.Errorf("%s: not whole", tc.name)
		}
	}
}

func TestEmptyAndBroken(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.txt")
	for name, tc := range map[string]struct{ body, want string }{
		"no transcript": {"", "is empty"},
		"no entries":    {`{"entries":[]}`, "is empty"},
		"null":          {`{"entries":null}`, "is empty"},
		"cut in entry":  {`{"entries":[{"role":"user","content":"hi"},{"ro`, "stopped in the middle"},
		"cut between":   {`{"entries":[{"role":"user","content":"hi"}`, "stopped in the middle"},
		"cut at end":    {`{"entries":[{"role":"user","content":"hi"}]`, "stopped in the middle"},
		"not a list":    {`{"entries":3}`, "not a list"},
	} {
		c := server(t, tc.body)
		_, err := Save(path, false, func(w io.Writer) error { return Conversation(context.Background(), c, w, Options{}) })
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v", name, err)
		}
		if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s: a file was left", name)
		}
	}
}

func TestSave(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "x.txt")
	text := func(s string) func(io.Writer) error {
		return func(w io.Writer) error { _, err := io.WriteString(w, s); return err }
	}
	content := func(want string) {
		t.Helper()
		if b, _ := os.ReadFile(path); string(b) != want {
			t.Fatalf("file: %q, want %q", b, want)
		}
		if l, _ := os.ReadDir(dir); len(l) != 1 {
			t.Fatalf("left behind: %v", l)
		}
	}
	if n, err := Save(path, false, text("one")); n != 3 || err != nil {
		t.Fatal(n, err)
	}
	if fi, _ := os.Stat(path); runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", fi.Mode())
	}
	if _, err := Save(path, false, text("two")); !errors.Is(err, ErrExists) {
		t.Errorf("replaced without asking: %v", err)
	}
	content("one")
	full := func(w io.Writer) error {
		_, _ = io.WriteString(w, "half")
		return &fs.PathError{Op: "write", Path: "tmp", Err: syscall.ENOSPC}
	}
	if _, err := Save(path, true, full); err == nil || err.Error() != "the disk with "+dir+" is full; nothing was saved" {
		t.Errorf("full disk: %v", err)
	}
	content("one") // the old file stays whole
	if _, err := Save(path, true, text("two")); err != nil {
		t.Fatal(err)
	}
	content("two")
	if _, err := Save(filepath.Join(dir, "no", "x.txt"), false, text("x")); err == nil || !strings.Contains(err.Error(), "there is no folder "+filepath.Join(dir, "no")) {
		t.Errorf("missing folder: %v", err)
	}
	if _, err := Save(dir, true, text("x")); err == nil || !strings.Contains(err.Error(), "is not a file") {
		t.Errorf("folder: %v", err)
	}
	content("two")
}

// A replaced file stays the same file for its other names (card #224).
func TestSaveKeepsHardLinks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("internal/disk tests the ways of each system")
	}
	dir := t.TempDir()
	path, other := filepath.Join(dir, "x.txt"), filepath.Join(dir, "other.txt")
	if err := os.WriteFile(path, []byte("one"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(path, other); err != nil {
		t.Skip(err)
	}
	if _, err := Save(path, true, func(w io.Writer) error { _, err := io.WriteString(w, "two"); return err }); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(other)
	fi, _ := os.Stat(path)
	if l, _ := os.ReadDir(dir); string(b) != "two" || fi.Mode().Perm() != 0o600 || len(l) != 2 {
		t.Errorf("the other name has %q, mode %v, %d files", b, fi.Mode(), len(l))
	}
}

// 10,000 entries of 4 KB: what stays in memory half way is far less than one
// copy of the 40 MB, on the server's side of this test as well.
func TestMemoryStaysSmall(t *testing.T) {
	const n = 10_000
	entry, _ := json.Marshal(map[string]string{"role": "assistant", "content": strings.Repeat("word ", 800)})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"entries":[`)
		for i := range n {
			if i > 0 {
				_, _ = io.WriteString(w, ",")
			}
			_, _ = w.Write(entry)
		}
		_, _ = io.WriteString(w, "]}")
	}))
	defer srv.Close()
	live := func() uint64 {
		var m runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&m)
		return m.HeapAlloc
	}
	before, during, size := live(), uint64(0), 0
	err := Conversation(context.Background(), client.New(srv.URL), writerFunc(func(p []byte) (int, error) {
		if size < n*2000 && size+len(p) >= n*2000 {
			during = live()
		}
		size += len(p)
		return len(p), nil
	}), Options{})
	if err != nil || size < n*4000 {
		t.Fatal(size, err)
	}
	grown := int64(during) - int64(before)
	t.Logf("%s written, %s held half way", Size(int64(size)), Size(max(0, grown)))
	if during == 0 || grown > 4_000_000 {
		t.Errorf("%d bytes held", grown)
	}
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

func TestKinds(t *testing.T) {
	var b bytes.Buffer
	w := New(&b, Options{Markdown: true})
	for _, s := range []string{"This session is being continued from a previous conversation that ran out of context. The summary below covers the earlier portion of the conversation.\n\nSummary:\nx", "<task-notification>\nx", "hello"} {
		_ = w.Add(Entry{Role: "user", Content: s})
	}
	if n, err := w.Close(); n != 3 || err != nil {
		t.Fatal(n, err)
	}
	for i, h := range []string{"## Summary of earlier messages\n", "## Notice\n", "## User\n"} {
		if !strings.Contains(b.String(), h) {
			t.Error(i, h)
		}
	}
	if fmt.Sprint(Size(1), Size(999), Size(4200)) != "1 byte999 bytes4.2 KB" {
		t.Error("sizes")
	}
}

// The line of a mentioned file is written only where the daemon added it.
func TestMentionedFiles(t *testing.T) {
	block := skills.MentionsOpen + "Read a.txt (1 line)\n\nalpha" + skills.MentionsClose
	for want, n := range map[string]int{"why?\n\n  Read a.txt (1 line)": len(block), "alpha": 0} {
		var b bytes.Buffer
		w := New(&b, Options{})
		if err := w.Add(Entry{Role: "user", Content: "why?" + block, MentionBytes: &n}); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Close(); err != nil || !strings.Contains(b.String(), want) || strings.Contains(b.String(), "alpha") != (n == 0) {
			t.Errorf("%d: %v %q", n, err, b.String())
		}
	}
}

// Of a prompt with notes for the model, what was typed; a turn that nobody
// typed is written whole, as a notice.
func TestShownPrompt(t *testing.T) {
	var b bytes.Buffer
	w := New(&b, Options{})
	for _, e := range []Entry{
		{Role: "user", Content: "<system-reminder>\nHIDDEN\n</system-reminder>\n\nwhy?", Shown: &core.Shown{Text: "why?", Files: []string{"Read a.txt (1 line)"}, Notices: []core.Notice{{Text: "make completed"}}}},
		{Role: "user", Content: "<task-notification>\nthe whole answer\n</task-notification>", Shown: &core.Shown{Notices: []core.Notice{{Text: "short"}}}},
		{Role: "user", Content: "(a wake with no news)", Shown: &core.Shown{}},
	} {
		if err := w.Add(e); err != nil {
			t.Fatal(err)
		}
	}
	n, err := w.Close()
	got := b.String()
	if n != 4 || err != nil || strings.Contains(got, "HIDDEN") || !strings.Contains(got, "❯ why?\n\n  Read a.txt (1 line)") || !strings.Contains(got, "make completed") || !strings.Contains(got, "the whole answer") || !strings.Contains(got, "※ Notice\n  (a wake") {
		t.Errorf("%d %v\n%s", n, err, got)
	}
}

// A stopped turn says so, after the results that were still held back.
func TestStoppedTurn(t *testing.T) {
	var b bytes.Buffer
	w := New(&b, Options{})
	for _, e := range []Entry{
		{Role: "assistant", ToolCalls: []Call{{ID: "c1", Name: "bash"}}},
		{Role: "tool", ToolCallID: "c1", Content: `{"stdout":"one"}`, Stopped: true},
		{Role: "user", Content: "next"},
	} {
		if err := w.Add(e); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := w.Close(); err != nil || !strings.Contains(b.String(), "stdout: one\n\n■ Interrupted\n\n❯ next") {
		t.Errorf("%v\n%s", err, b.String())
	}
}

// Card #464: an answer that broke off does not look whole in the file, and a
// model that took over is named, as in the conversation.
func TestNoticeOfAnAnswer(t *testing.T) {
	for _, md := range []bool{false, true} {
		var out bytes.Buffer
		w := New(&out, Options{Markdown: md, Time: when})
		for _, e := range []Entry{{Role: "user", Content: "why?"}, {Role: "assistant", Content: "Because of", Notice: "This answer broke off\x1b[31m."}} {
			if err := w.Add(e); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := w.Close(); err != nil {
			t.Fatal(err)
		}
		notice, answer := strings.Index(out.String(), "This answer broke off."), strings.Index(out.String(), "Because of")
		if notice < 0 || answer < notice || !strings.Contains(out.String(), "Notice") {
			t.Errorf("markdown %v:\n%s", md, out.String())
		}
	}
}
