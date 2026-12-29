package runtime

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func searchText(t *testing.T, phrase, file string) (*TranscriptMatch, int64, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "transcript.json")
	if err := os.WriteFile(path, []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}
	s := NewTranscriptSearch(phrase)
	m, err := s.File(context.Background(), path)
	return m, s.Bytes, err
}

func TestTranscriptSearch(t *testing.T) {
	t.Parallel()
	tr := NewTranscript(filepath.Join(t.TempDir(), "transcript.json"))
	for _, e := range []TranscriptEntry{
		{Role: "system", Content: "systemword"},
		{Role: "user", Content: "first line\nWhy does the Gateway time out?\nlast"},
		{Role: "tool", Content: "toolword"},
		{Role: "assistant", Content: "Because a < b && \"quoted\" C:\\temp"},
		{Role: "assistant", Content: "日本語のメモ über alles İstanbul"},
		{Role: "user", Content: "ПРИВЕТ, мир\nȺ changes its length"},
		{Role: "user", Content: strings.Repeat("x", 5000) + " needle " + strings.Repeat("y", 5000)},
	} {
		tr.Append(e)
	}
	if err := tr.Save(); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(tr.Path())
	for _, c := range []struct{ phrase, role, text string }{
		{"gateway TIME", "user", "Why does the Gateway time out?"},
		{" gateway ", "user", "Why does the Gateway time out?"},
		{`a < b && "quoted" c:\temp`, "assistant", `Because a < b && "quoted" C:\temp`},
		{"語の", "assistant", "日本語のメモ über alles İstanbul"},
		{"ÜBER", "assistant", "日本語のメモ über alles İstanbul"},
		{"İstanbul", "assistant", "日本語のメモ über alles İstanbul"},
		{"привет", "user", "ПРИВЕТ, мир"},
		{"ⱥ", "user", "Ⱥ changes its length"},
		{"toolword", "", ""},
		{"systemword", "", ""},
		{"line why", "", ""},
		{"timestamp", "", ""}, // only in the JSON
	} {
		m, _, err := searchText(t, c.phrase, string(data))
		if err != nil {
			t.Errorf("%q: %v", c.phrase, err)
		} else if m == nil && c.text != "" || m != nil && (m.Role != c.role || m.Text != c.text) {
			t.Errorf("%q: %+v", c.phrase, m)
		}
	}
	m, _, err := searchText(t, "needle", string(data))
	if err != nil || m == nil || !strings.Contains(m.Text, "needle") || len(m.Text) > matchContext {
		t.Errorf("long line: %+v %v", m, err)
	}
}

// A search for what a person sees finds nothing that a run added to a prompt.
func TestTranscriptSearchSeen(t *testing.T) {
	t.Parallel()
	const file = `{"entries":[
		{"role":"user","content":"<system-reminder>oldhidden</system-reminder>"},
		{"role":"user","content":"typed old\n\n<mentioned-files>\na.txt\n\nmentionhidden\n</mentioned-files>"},
		{"role":"user","content":"typed new\n\nnewhidden","shown":{"text":"typed new"}},
		{"role":"user","content":"noticehidden","shown":{}},
		{"role":"assistant","content":"answered"}]}`
	path := filepath.Join(t.TempDir(), "transcript.json")
	if err := os.WriteFile(path, []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}
	for phrase, want := range map[string]string{"oldhidden": "", "mentionhidden": "", "newhidden": "", "noticehidden": "", "typed old": "typed old", "typed new": "typed new", "answered": "answered"} {
		s := NewTranscriptSearch(phrase)
		s.Seen = true
		m, err := s.File(context.Background(), path)
		if err != nil || (m == nil) != (want == "") || m != nil && m.Text != want {
			t.Errorf("%s: %+v %v", phrase, m, err)
		}
		if m, _, _ := searchText(t, phrase, file); m == nil {
			t.Errorf("%s: a terminal's search does not find it any more", phrase)
		}
	}
}

func TestTranscriptSearchEscapes(t *testing.T) {
	t.Parallel()
	for _, file := range []string{
		`[{"role":"user","content":"\u7e1e\u99ac"}]`,
		`[{"role":"user","content":"\u003c \u2028 \u7E1E\u99AC"}]`,
		`[{"role":"user","content":"` + strings.Repeat("x", searchBlock-31) + `\u7e1e\u99ac"}]`,
	} {
		if m, _, err := searchText(t, "縞馬", file); m == nil || err != nil {
			t.Errorf("%.60s: %+v %v", file, m, err)
		}
	}
	if m, _, err := searchText(t, "über", `[{"role":"user","content":"\u00dcBER"}]`); m == nil || err != nil {
		t.Errorf("%+v %v", m, err)
	}
	file := `[{"role":"user","content":"\u003c \u001b \u2028"}]`
	if _, n, _ := searchText(t, "縞馬", file); n != int64(len(file)) {
		t.Errorf("decoded a file of our own: read %d of %d bytes", n, len(file))
	}
}

func TestTranscriptSearchForms(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		file       string
		found, bad bool
	}{
		"bare array":       {`[{"role":"user","content":"the phrase"}]`, true, false},
		"escaped by hand":  {`{"entries":[{"role":"user","content":"\u00fc the phrase"}]}`, true, false},
		"other keys":       {`{"content":"x","n":{"a":[1]},"entries":[{"role":"user","content":"the phrase"}]}`, true, false},
		"no entries":       {`{"content":"the phrase","entries":null}`, false, false},
		"cut off":          {`{"entries":[{"role":"tool","content":"the phrase"},{"ro`, false, true},
		"not a transcript": {`the phrase`, false, true},
		"empty":            {``, false, false},
	} {
		m, _, err := searchText(t, "The Phrase", c.file)
		if (m != nil) != c.found || (err != nil) != c.bad {
			t.Errorf("%s: %+v %v", name, m, err)
		}
	}
}

// A phrase that lies across two blocks is found, a file without it is read
// once and not decoded, and a search that is over reads no further.
func TestTranscriptSearchReads(t *testing.T) {
	t.Parallel()
	head := `[{"role":"user","content":"`
	for _, word := range []string{"word", "Привет", "縞馬"} {
		for off := -len(word); off <= 1; off++ {
			file := head + strings.Repeat("x", searchBlock-len(head)+off) + word + `"}]`
			if m, _, err := searchText(t, word, file); m == nil || err != nil {
				t.Errorf("%s at %d: %+v %v", word, off, m, err)
			}
		}
	}
	file := head + strings.Repeat("x", 3*searchBlock) + `"}]`
	if _, n, _ := searchText(t, "word", file); n != int64(len(file)) {
		t.Errorf("read %d bytes of %d", n, len(file))
	}
	path := filepath.Join(t.TempDir(), "t.json")
	if err := os.WriteFile(path, []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	s := NewTranscriptSearch("word")
	if _, err := s.File(ctx, path); !errors.Is(err, context.Canceled) || s.Bytes != 0 {
		t.Errorf("stopped: %v after %d bytes", err, s.Bytes)
	}
}
