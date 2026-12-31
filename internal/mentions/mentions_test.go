package mentions

import (
	"slices"
	"testing"
)

// Whatever a file is called, the text that names it is read as that file.
func TestWrittenIsFound(t *testing.T) {
	for name, want := range map[string]string{
		"a/b.go":          "@a/b.go",
		"my notes.txt":    `@"my notes.txt"`,
		`a "b" c.txt`:     `@'a "b" c.txt'`,
		`it's "so".txt`:   `@'it'\''s "so".txt'`,
		`"x".txt`:         `@'"x".txt'`,
		"it's here.txt":   `@"it's here.txt"`,
		"odd.":            `@"odd."`,
		"`tick`.txt":      "@\"`tick`.txt\"",
		`three "a" 'b' c`: `@'three "a" '\''b'\'' c'`,
	} {
		got := Written(name)
		if got != want {
			t.Errorf("%q: %s, not %s", name, got, want)
		}
		if found := Find("see " + got + " and " + got + "."); !slices.Equal(found, []string{name}) {
			t.Errorf("%s is read as %q", got, found)
		}
	}
}
