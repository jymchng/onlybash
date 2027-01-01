package runtime

import (
	"fmt"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/lazyregexp"
)

// What of the used skills a summary can carry (card #541). Claude Code
// documents 5,000 tokens for each and 25,000 for all, the newest first, and
// advises to load a skill again when it is not followed after a summary: so
// one that is cut or left out is named.

const (
	// carriedLeftOut is a skill of which only the name stays.
	carriedLeftOut = "left-out"
	maxLeftOut     = 20 // names
	// minCarriedSkill is the least of a skill that is worth carrying.
	minCarriedSkill = 1000
)

// loadedNote stands in the prompt of a typed skill (userPrompt).
const loadedNote = "It is loaded, do not load it again. "

// carriedRoom is how many bytes may stay after a summary. One that a person
// asks for has all of it; any other has to make room, or the next request
// starts the next one: half of the conversation at most, a quarter when the
// provider refused it as too long, and half of what the window has beside the
// instructions and tools.
func (o *CompactOptions) carriedRoom(size int) int {
	if o.Trigger == CompactManual {
		return maxCarried
	}
	room := min(maxCarried, size/2)
	if o.Trigger == CompactOverflow {
		room = min(room, size/4)
	}
	if o.AutoCompactTokens > 0 {
		room = min(room, max(0, o.AutoCompactTokens-o.FixedTokens)*4/2)
	}
	return room
}

// fitCarried says what of the parts stays within room bytes: the plan first,
// then the skills from the newest to the oldest. The newest is cut to what
// there is; of others, the one that does not fit is only named.
func fitCarried(parts []carried, room int) (kept []carried) {
	for _, p := range parts {
		if p.kind == carriedPlan {
			p.text = plainMarks(p.text)
			if len(p.text) > maxCarriedPart {
				p.text = truncateBytes(p.text, maxCarriedPart) + "\n[cut here]"
			}
			if size := min(len(p.text), maxCarriedPart); size <= room {
				room -= size
				kept = append(kept, p)
			}
		}
	}
	var used, left []carried
	for _, p := range slices.Backward(parts) {
		if p.kind == carriedPlan {
			continue
		}
		p.text = plainMarks(p.text)
		most := maxCarriedPart
		if len(used)+len(left) == 0 {
			most = min(most, max(0, room))
		}
		size := min(len(p.text), most)
		if p.kind == carriedLeftOut || size > room || size < min(len(p.text), minCarriedSkill) {
			if p.kind, p.text = carriedLeftOut, ""; len(left) < maxLeftOut {
				left = append(left, p)
			}
			continue
		}
		room -= size
		if size < len(p.text) {
			p.text = truncateBytes(strings.Replace(p.text, loadedNote, "", 1), size) + p.cutNote()
		}
		used = append(used, p)
	}
	slices.Reverse(used)
	slices.Reverse(left)
	return append(append(kept, used...), left...)
}

const cutMark = "\n[cut here. Load "

// cutNote says how to get the rest of a skill.
func (c *carried) cutNote() string {
	note := cutMark + fmt.Sprintf("%q again with the skill tool to read the rest", c.name)
	if c.dir != "" {
		note += "; its folder is " + plainMarks(c.dir)
	}
	return note + "]"
}

func (c *carried) isCut() bool { return strings.Contains(c.text, cutMark) }

// carriedNote tells the summarizer what stays, and what does not.
func carriedNote(kept []carried) string {
	var what, cut, left []string
	for _, p := range kept {
		switch {
		case p.kind == carriedPlan:
			what = append(what, "the plan the user approved")
		case p.kind == carriedLeftOut:
			left = append(left, p.name)
		case p.isCut():
			cut = append(cut, p.name)
		}
	}
	if slices.ContainsFunc(kept, func(p carried) bool { return p.kind == carriedSkill }) {
		what = append(what, "the instructions of the skills that were used")
	}
	note := ""
	if len(what) > 0 {
		note = "\n\nAfter the summary " + strings.Join(what, " and ") + " will stand word for word; do not repeat them, but say what of them is done and what is left."
	}
	if len(cut) > 0 {
		note += " Only the beginning stays of: " + strings.Join(cut, ", ") + ". Write down which of the later steps and rules still count."
	}
	if len(left) > 0 {
		note += "\n\nThe instructions of these skills do not stay: " + strings.Join(left, ", ") + ". Write down which of their steps and rules still count."
	}
	return note
}

// skillFillsError is ErrNotSmaller where a skill that stays is the reason.
type skillFillsError struct{ skill string }

func (e *skillFillsError) Error() string {
	return "The conversation is little more than the instructions of the skill " + e.skill + ", which stay after a summary. Nothing was changed"
}

func (e *skillFillsError) Unwrap() error { return ErrNotSmaller }

// leastSummary is about the size of a summary that says anything, in bytes.
const leastSummary = 2000

// fillsConversation reports whether what stays leaves nothing to gain in a
// conversation of size bytes, so that no summary has to be paid for.
func fillsConversation(kept []carried, size int) bool {
	skills := 0
	for _, p := range kept {
		if p.kind == carriedSkill {
			skills += len(p.text)
		}
	}
	return skills > 0 && skills+leastSummary >= size
}

// notSmaller is the error of a compaction that would not help.
func notSmaller(kept []carried) error {
	for _, p := range slices.Backward(kept) {
		if p.kind == carriedSkill {
			return &skillFillsError{p.name}
		}
	}
	return errs.Errorf("compact: %w", ErrNotSmaller)
}

// leftOutLines names the skills that were left out, with a mark for each.
func leftOutLines(b *strings.Builder, kept []carried) (marks []CarriedPart) {
	for _, p := range kept {
		if p.kind != carriedLeftOut {
			continue
		}
		if marks == nil {
			b.WriteString("\n\nSkills used before the summary whose instructions are not here. Load one again with the skill tool before you go on with its work:")
		}
		line := "\n- " + p.name
		if p.dir != "" {
			line += " (folder: " + plainMarks(p.dir) + ")"
		}
		marks = append(marks, CarriedPart{Kind: p.kind, Name: p.name, Dir: p.dir, At: b.Len(), Bytes: len(line)})
		b.WriteString(line)
	}
	return marks
}

// typedIntro is what stands before a typed skill, which was perhaps cut before.
// The optional sentence is loadedNote.
var typedIntro = lazyregexp.New(`(?m)^The user invoked the "[^"]*" skill \(directory: (.*?)\)\. (?:It is loaded, do not load it again\. )?Its instructions:$`)

// typedFolder is the folder that the prompt of a typed skill names.
func typedFolder(text string) string {
	if m := typedIntro.FindStringSubmatch(text); m != nil {
		return m[1]
	}
	return ""
}
