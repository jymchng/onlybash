package runtime

// Turn context (PRD-044). The system prompt is the stable head of every
// request and carries a prompt-cache breakpoint, so what changes during a
// conversation — the permission mode, the task list and the remaining
// budget — is not written there. It goes in a <system-reminder> block added
// to the newest message of the request instead, after the breakpoints.
//
// A block is only added when its text differs from the last one the model
// was given, and every block given before is added again to the same
// message on later requests, so each request's prefix is byte-identical to
// the previous request's and is read back from the cache. Which message
// carried which block is kept beside the transcript in turn-context.json,
// keyed by the entry's index, role and timestamp; the transcript itself (the
// model's working memory) is never changed. A rewritten, pruned or
// compacted transcript no longer matches the old keys, so those blocks are
// dropped and the current state is given again.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/model"
)

// turnNote is one block and the transcript entry that carried it.
type turnNote struct {
	Index int       `json:"index"`
	At    time.Time `json:"at"`
	Role  string    `json:"role"`
	Text  string    `json:"text"`
}

// turnNotes is the set of blocks given in a session, in entry order.
type turnNotes struct {
	path  string
	notes []turnNote
}

// forgetTurnNotes is for when entries have moved: no turn-context block
// given before applies.
func forgetTurnNotes(tr *Transcript) {
	if p := turnNotesPath(tr); p != "" {
		_ = os.Remove(p)
	}
}

// turnNotesPath is turn-context.json beside the transcript it indexes.
func turnNotesPath(tr *Transcript) string {
	if tr == nil || tr.Path() == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(tr.Path()), "turn-context.json")
}

func loadTurnNotes(path string) *turnNotes {
	n := &turnNotes{path: path}
	if path == "" {
		return n
	}
	if data, err := disk.ReadFile(path); err == nil {
		_ = json.Unmarshal(data, &n.notes)
	}
	return n
}

func (n *turnNotes) save() {
	if n.path == "" {
		return
	}
	data, err := json.Marshal(n.notes)
	if err != nil {
		return
	}
	tmp := n.path + ".tmp"
	if os.WriteFile(tmp, data, 0o600) == nil {
		_ = disk.Rename(tmp, n.path)
	}
}

func (n *turnNotes) has(line string) bool {
	return slices.ContainsFunc(n.notes, func(t turnNote) bool { return strings.Contains(t.Text, line) })
}

// apply adds the blocks given earlier and, when text differs from the last
// of them, text itself to the newest user or tool message. It returns msgs
// (modified in place) and records a new block. An empty text adds nothing
// new.
func (n *turnNotes) apply(tr *Transcript, msgs []model.Message, text string) []model.Message {
	kept := n.notes[:0]
	changed := false
	for _, note := range n.notes {
		at, role, ok := tr.entryStamp(note.Index)
		if !ok || note.Index >= len(msgs) || !at.Equal(note.At) || role != note.Role {
			changed = true
			continue
		}
		kept = append(kept, note)
	}
	n.notes = kept
	last := len(msgs) - 1
	if text != "" && last >= 0 && (msgs[last].Role == model.RoleUser || msgs[last].Role == model.RoleTool) {
		// A retried request for the same newest entry replaces its block.
		if k := len(n.notes); k > 0 && n.notes[k-1].Index == last {
			if n.notes[k-1].Text != text {
				n.notes[k-1].Text = text
				changed = true
			}
		} else if k == 0 || n.notes[k-1].Text != text {
			at, role, ok := tr.entryStamp(last)
			if ok {
				n.notes = append(n.notes, turnNote{Index: last, At: at, Role: role, Text: text})
				changed = true
			}
		}
	}
	for _, note := range n.notes {
		msgs[note.Index].Reminder = note.Text
	}
	if changed {
		n.save()
	}
	return msgs
}
