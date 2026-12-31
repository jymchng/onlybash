package main

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/i18n"
)

const root = "../../.."

// TestTexts: every text of the code is in every file, every one in a file is
// in the code, and its placeholders are those of the English one.
func TestTexts(t *testing.T) {
	used, err := inCode(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(used) == 0 {
		t.Fatal("no texts found")
	}
	const help = "run `go run ./internal/i18n/texts -fix`, and fill in the translation if you can (docs/i18n.md)"
	for _, l := range i18n.Languages {
		if l.Code == "en" {
			continue
		}
		have, err := i18n.Load(l.Code)
		if err != nil {
			t.Fatal(err)
		}
		for key, e := range used {
			tr, ok := have[key]
			if !ok || (tr.Forms != nil) != (e.one != "") {
				t.Errorf("%s: %s.json lacks %q: %s", e.where, l.Code, key, help)
				continue
			}
			if e.one != "" && placeholders(e.one) != placeholders(key) {
				t.Errorf("%s: %q and %q take different arguments", e.where, e.one, key)
			}
			texts := map[string]string{"": tr.One}
			if tr.Forms != nil {
				texts = tr.Forms
			}
			for form, text := range texts {
				if form != "" && !slices.Contains(l.Forms, form) {
					t.Errorf("%s.json: %q has the form %q, which the language does not", l.Code, key, form)
				}
				if text == "" {
					continue // shows in English
				}
				if a, b := placeholders(key), placeholders(text); a != b {
					t.Errorf("%s.json: %q takes %s, its translation %q takes %s", l.Code, key, a, text, b)
				}
				if a, b := edges(key), edges(text); a != b {
					t.Errorf("%s.json: %q and %q do not start and end with the same spaces", l.Code, key, text)
				}
			}
		}
		for key := range have {
			if _, ok := used[key]; !ok {
				t.Errorf("%s.json: nothing uses %q: %s", l.Code, key, help)
			}
		}
		b, err := os.ReadFile(filepath.Join(root, "internal/i18n", l.Code+".json"))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(b, encode(have)) {
			t.Errorf("%s.json is not in order: %s", l.Code, help)
		}
	}
}

// beforeTheInterface are the files of the command that speak to a person at a
// terminal before the interface, or in its first lines.
var beforeTheInterface = []string{"cli_chat.go", "cli_errors.go", "cli_login.go", "run_flags.go",
	"start_words.go", "trust_words.go", "trust_words_test.go", "windows_shell.go"}

// TestOnlyTheTerminalTranslates: what the daemon says goes to models, to the
// browser, to hooks and to programs, and stays English.
func TestOnlyTheTerminalTranslates(t *testing.T) {
	for _, dir := range []string{"cmd", "internal"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, _ fs.DirEntry, err error) error {
			if err != nil || !strings.HasSuffix(path, ".go") {
				return err
			}
			src, err := os.ReadFile(path)
			rel, _ := filepath.Rel(root, path)
			rel = filepath.ToSlash(rel)
			if err == nil && bytes.Contains(src, []byte(`onlybash/internal/i18n"`)) &&
				!strings.HasPrefix(rel, "internal/tui/") && !strings.HasPrefix(rel, "internal/i18n/") &&
				!slices.Contains(beforeTheInterface, strings.TrimPrefix(rel, "cmd/onlybash/")) {
				t.Errorf("%s imports internal/i18n", rel)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestPlaceholders(t *testing.T) {
	for _, c := range [][2]string{
		{"%s of %d", "%[2]d von %[1]s"}, {"100%% %5.1f", "%f %%"}, {"%-*d", "%*d"},
	} {
		if a, b := placeholders(c[0]), placeholders(c[1]); a != b {
			t.Errorf("%q: %s, %q: %s", c[0], a, c[1], b)
		}
	}
	if placeholders("%s %d") == placeholders("%d %s") {
		t.Error("another order without numbers is not the same")
	}
}

// placeholders are the arguments that a format takes, each with its verb.
func placeholders(format string) string {
	var out []string
	next := 1
	for i := 0; i < len(format); i++ {
		if format[i] != '%' {
			continue
		}
		for i++; i < len(format); i++ {
			switch c := format[i]; {
			case strings.IndexByte("+-# 0123456789.", c) >= 0:
				continue
			case c == '*':
				out = append(out, fmt.Sprintf("%d*", next))
				next++
				continue
			case c == '[':
				_, _ = fmt.Sscanf(format[i:], "[%d]", &next)
				i += strings.IndexByte(format[i:], ']')
				continue
			case c != '%':
				out = append(out, fmt.Sprintf("%d%c", next, c))
				next++
			}
			break
		}
	}
	slices.Sort(out)
	return "[" + strings.Join(slices.Compact(out), " ") + "]"
}

// edges are the spaces and line breaks around a text, which hold its place.
func edges(s string) string {
	in := strings.TrimSpace(s)
	before, after, _ := strings.Cut(s, in)
	return before + "|" + after
}
