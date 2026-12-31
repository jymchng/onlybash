package i18n

import (
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

// voiceRow is a row of the table in docs/i18n.md: a German word, what it must
// not be called, and what is fine all the same.
type voiceRow struct {
	word     string
	not, but []string
}

func voiceTable(t *testing.T) (rows []voiceRow) {
	t.Helper()
	doc, err := os.ReadFile("../../docs/i18n.md")
	if err != nil {
		t.Fatal(err)
	}
	_, part, _ := strings.Cut(strings.ReplaceAll(string(doc), "\r\n", "\n"), "### One word for one thing\n")
	_, part, _ = strings.Cut(part, "| --- |")
	quoted := func(cell string) (words []string) {
		for _, m := range regexp.MustCompile("`([^`]+)`").FindAllStringSubmatch(cell, -1) {
			words = append(words, m[1])
		}
		return words
	}
	for _, line := range strings.Split(part, "\n")[1:] {
		cells := strings.Split(line, "|")
		if len(cells) != 6 {
			break
		}
		row := voiceRow{word: strings.TrimSpace(cells[2]), not: quoted(cells[3]), but: quoted(cells[4])}
		if len(row.not) == 0 {
			t.Errorf("nothing to look for in the row %q", line)
		}
		rows = append(rows, row)
	}
	if len(rows) < 30 {
		t.Fatalf("read %d rows of docs/i18n.md", len(rows))
	}
	return rows
}

// says reports whether text has word: at the start of a word, or anywhere
// when it begins with "…".
func says(text, word string) bool {
	word, inside := strings.CutPrefix(word, "…")
	for at := 0; ; {
		i := strings.Index(text[at:], word)
		if i < 0 {
			return false
		}
		before, _ := utf8.DecodeLastRuneInString(text[:at+i])
		if inside || !unicode.IsLetter(before) {
			return true
		}
		at += i + len(word)
	}
}

func (r *voiceRow) broken(text string) string {
	for _, fine := range r.but {
		text = strings.ReplaceAll(text, fine, "")
	}
	for _, word := range r.not {
		if says(text, word) {
			return word
		}
	}
	return ""
}

// formal finds "Sie" and "Ihr" for the person: within a sentence they have a
// capital letter for nothing else.
var formal = regexp.MustCompile(`[^.:!?…\s]\s+(Sie|Ihnen|Ihr|Ihre[nmrs]?)([^\p{L}]|$)`)

func TestOneWordForOneThing(t *testing.T) {
	rows := voiceTable(t)
	texts, err := Load("de")
	if err != nil {
		t.Fatal(err)
	}
	for english, translated := range texts {
		for _, text := range append(slices.Collect(maps.Values(translated.Forms)), translated.One) {
			for _, r := range rows {
				if word := r.broken(text); word != "" {
					t.Errorf("%q says %q, and docs/i18n.md says %s: %q", english, word, r.word, text)
				}
			}
			if formal.MatchString(text) {
				t.Errorf("%q does not say du: %q", english, text)
			}
		}
	}
	// The test finds what it looks for.
	for _, r := range rows {
		for _, word := range r.not {
			if r.broken("Das "+strings.TrimPrefix(word, "…")+" hier") != word {
				t.Errorf("the row of %s does not find %q", r.word, word)
			}
		}
	}
	if !formal.MatchString("Starten Sie es neu") || formal.MatchString("Die Unterhaltung ist da. Sie geht weiter") {
		t.Error("the pattern for Sie")
	}
}
