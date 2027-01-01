package runtime

import (
	"testing"

	"github.com/jymchng/onlybash/internal/skills"
)

// typedIntro has the text of loadedNote written out, as patterns must be
// literals: it has to match the prompt of a typed skill, whole and cut.
func TestTypedFolderReadsThePrompt(t *testing.T) {
	t.Parallel()
	sk := skills.Skill{Name: "board", Dir: "/my skills/board (new)"}
	for _, note := range []string{loadedNote, ""} {
		text := skillPrompt(sk, "The user invoked the %q skill (directory: %s). "+note+"Its instructions:\n\n", "Do it.")
		if got := typedFolder(text); got != sk.Dir {
			t.Errorf("%q: folder %q", text, got)
		}
	}
}
