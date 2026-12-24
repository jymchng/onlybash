package skills

import (
	"slices"
	"testing"
)

func TestCutMentions(t *testing.T) {
	block := MentionsOpen + "Read a.txt (1 line)\nNot read b.txt (3B, not text)\n\nThe contents:\n\nx" + MentionsClose
	files := []string{"Read a.txt (1 line)", "Not read b.txt (3B, not text)"}
	n := func(i int) *int { return &i }
	for name, c := range map[string]struct {
		content string
		added   *int
		typed   string
		files   []string
	}{
		"added by the daemon":               {"see @a.txt" + block, n(len(block)), "see @a.txt", files},
		"pasted":                            {"see" + block, n(0), "see" + block, nil},
		"pasted, and one added":             {"see" + block + block, n(len(block)), "see" + block, files},
		"from before the number":            {"see @a.txt" + block, nil, "see @a.txt", files},
		"no mark":                           {"see @a.txt", nil, "see @a.txt", nil},
		"a number that does not fit":        {"see" + block, n(len(block) - 3), "see" + block, nil},
		"a number that is too large":        {"see" + block, n(9999), "see" + block, nil},
		"a negative number":                 {"see" + block, n(-1), "see" + block, nil},
		"the text was cut since it was set": {("see" + block)[:40], n(len(block)), ("see" + block)[:40], nil},
	} {
		if typed, got := CutMentions(c.content, c.added); typed != c.typed || !slices.Equal(got, c.files) {
			t.Errorf("%s: %q %q", name, typed, got)
		}
	}
}
