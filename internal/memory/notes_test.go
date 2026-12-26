package memory

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func putNote(t *testing.T, n Notes, x Note) *Note {
	t.Helper()
	if _, err := n.Put(t.Context(), &x); err != nil {
		t.Fatal(err)
	}
	return &x
}

func index(t *testing.T, n Notes) string {
	t.Helper()
	text, _, err := n.Read()
	if err != nil {
		t.Fatal(err)
	}
	return text
}

func TestNoteAndItsLine(t *testing.T) {
	t.Parallel()
	n := Notes{Dir: filepath.Join(t.TempDir(), "notes")}
	if _, err := n.Save(t.Context(), Version(""), "- by hand\nsee [a](a.md) and [b](b.md)"); err != nil {
		t.Fatal(err)
	}
	x := putNote(t, n, Note{Name: "feedback_testing", Kind: "feedback", About: "How \"tests\"\nrun: with -p=1", Text: "Use one\n\n---\n\nprocess"})
	read, err := n.Note("feedback_testing")
	if err != nil || read == nil || read.Version != x.Version || read.Kind != "feedback" || read.About != `How "tests" run: with -p=1` || read.Text != "Use one\n\n---\n\nprocess\n" {
		t.Fatalf("%+v %v", read, err)
	}
	if at, err := time.Parse(time.RFC3339, read.Time); err != nil || time.Since(at) > time.Hour {
		t.Errorf("time %s", read.Time)
	}
	want := "- by hand\nsee [a](a.md) and [b](b.md)\n- [feedback_testing](feedback_testing.md) — How \"tests\" run: with -p=1\n"
	if got := index(t, n); got != want {
		t.Errorf("index %q", got)
	}
	// The same again changes nothing, another text needs the version.
	if changed, err := n.Put(t.Context(), &Note{Name: x.Name, Kind: x.Kind, Text: x.Text}); changed || err != nil {
		t.Errorf("replay: %v %v", changed, err)
	}
	if _, err := n.Put(t.Context(), &Note{Name: x.Name, Text: "other"}); !errors.Is(err, ErrConflict) {
		t.Errorf("without a version: %v", err)
	}
	x = putNote(t, n, Note{Name: x.Name, Version: x.Version, About: "Shorter", Text: "---\nname: z\ntype: user\n---\nother"})
	if got := index(t, n); !strings.HasSuffix(got, ".md) — Shorter\n") || strings.Count(got, x.Name+".md") != 1 {
		t.Errorf("index %q", got)
	}
	if read, _ := n.Note(x.Name); read.Kind != "user" || read.Text != "other\n" {
		t.Errorf("%+v", read)
	}
	putNote(t, n, Note{Name: "a", Kind: "user", Text: "# First line\nmore"})
	if list := n.List(); len(list) != 2 || list[0].Name != "a" || list[0].About != "First line" {
		t.Errorf("%+v", list)
	}
	if err := n.Delete(t.Context(), x.Name, "old"); !errors.Is(err, ErrConflict) {
		t.Errorf("delete an old version: %v", err)
	}
	for _, name := range []string{x.Name, "a"} {
		now, _ := n.Note(name)
		if err := n.Delete(t.Context(), name, now.Version); err != nil {
			t.Fatal(err)
		}
	}
	if got := index(t, n); got != "- by hand\nsee [a](a.md) and [b](b.md)\n" || len(n.List()) != 0 {
		t.Errorf("index %q", got)
	}
}

func TestNotesRefused(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	n := Notes{Dir: filepath.Join(dir, "notes")}
	for _, x := range []Note{
		{Name: "a b", Kind: "user", Text: "x"}, {Name: "ü", Kind: "user", Text: "x"}, {Name: "a", Text: "x"},
		{Name: "a", Kind: "other", Text: "x"}, {Name: "a", Kind: "user", Text: strings.Repeat("x", MaxNotesBytes+1)},
		{Name: "a", Kind: "user", Text: "\xff"}, {Name: "a", Kind: "user", Text: "x", Version: "gone"},
	} {
		if _, err := n.Put(t.Context(), &x); err == nil {
			t.Errorf("%.40v was saved", x)
		}
	}
	for _, name := range []string{"", "../x", "a/b", `a\b`, "MEMORY", "memory.md", ".lock", "/etc/x", "a\n"} {
		if _, err := NoteName(name, false); err == nil {
			t.Errorf("%q is a name", name)
		}
	}
	// A link in a repository's notes leads nowhere.
	out := filepath.Join(dir, "key.md")
	if err := os.WriteFile(out, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(out, filepath.Join(n.Dir, "link.md")); err != nil {
		t.Skip(err)
	}
	if x, err := n.Note("link"); x != nil || err == nil || len(n.List()) != 0 {
		t.Errorf("%+v %v %+v", x, err, n.List())
	}
	if _, err := n.Put(t.Context(), &Note{Name: "link", Kind: "user", Text: "x"}); err == nil {
		t.Error("wrote through a link")
	}
}

func TestIndexLimits(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		text       string
		head       int
		near, over bool
	}{
		"empty":         {"\n\n", 0, false, false},
		"short":         {"a\nb\n", 3, false, false},
		"near in lines": {strings.Repeat("a\n", 190), 379, true, false},
		"all lines":     {strings.Repeat("a\n", 200), 399, true, false},
		"a line more":   {strings.Repeat("a\n", 201), 400, true, true},
		"near in bytes": {strings.Repeat(strings.Repeat("a", 999)+"\n", 21), 20999, true, false},
		"bytes":         {strings.Repeat(strings.Repeat("a", 999)+"\n", 26), 25000, true, true},
		"one long line": {"a" + strings.Repeat("é", MaxNotesBytes), MaxNotesBytes - 1, true, true},
	} {
		head, _ := Head(c.text)
		problem, over := IndexSize(c.text)
		if len(head) != c.head || !strings.HasPrefix(c.text, head) || (problem != "") != c.near || over != c.over {
			t.Errorf("%s: %d bytes, %q, %v", name, len(head), problem, over)
		}
	}
	// Where nobody would read the end of the index a new line goes to its start.
	n := Notes{Dir: t.TempDir()}
	if err := os.WriteFile(n.File().Path(), []byte(strings.Repeat("a\xff\n", 200)), 0o600); err != nil {
		t.Fatal(err)
	}
	putNote(t, n, Note{Name: "a", Kind: "user", Text: "x"})
	raw, _ := os.ReadFile(n.File().Path())
	if got := string(raw); !strings.HasPrefix(got, "- [a](a.md)") || strings.Count(got, "a\xff\n") != 200 {
		t.Errorf("%.60q", got)
	}
}
