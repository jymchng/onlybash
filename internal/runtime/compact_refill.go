package runtime

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/jymchng/onlybash/internal/model"
)

// Automatic compaction that does not help: something as large as the window is
// read again right after each summary, and every round is paid for. As Claude
// Code does, the turn ends after the third time in a row.

const (
	maxRefills = 3
	// refillTurns is how soon after a summary the context is full again
	// "right after" it, in requests.
	refillTurns = 2
)

// refilledError ends a turn. errRefilled is what errors.Is finds.
type refilledError struct{ text string }

func (e *refilledError) Error() string { return e.text }
func (e *refilledError) Unwrap() error { return errRefilled }

var errRefilled = errors.New("the context was full again right after each summary")

// refilled counts summaries that did not last, before another one is made. It
// is an error when there were too many in a row.
func (st *runState) refilled(trigger CompactTrigger) error {
	if trigger == CompactManual {
		return nil
	}
	if st.compactedAt == 0 || st.turn-st.compactedAt > refillTurns {
		st.refills = 0
		return nil
	}
	if st.refills++; st.refills < maxRefills {
		return nil
	}
	return &refilledError{st.refillAdvice()}
}

// refillAdvice says what takes the room and what to do.
func (st *runState) refillAdvice() string {
	entries := st.tr.Entries()
	call, size := "", 0
	names := map[string]string{}
	for i := range entries {
		e := &entries[i]
		for _, c := range e.ToolCalls {
			names[c.ID] = c.Name
			var args bashArgs
			if json.Unmarshal([]byte(c.Arguments), &args) == nil && args.Command != "" {
				names[c.ID] = args.Command
			}
		}
		if n := len(e.Content) + imageBytes(entries[i:i+1]); e.Role == model.RoleTool && n > size {
			call, size = names[e.ToolCallID], n
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "The conversation was summarised %d times in a row and was full again right after each time, so the turn was stopped.", maxRefills)
	all := st.tr.Size() + st.tr.ImageBytes()
	if start := st.contextTokens - EstimateTokens(all); start > EstimateTokens(all) {
		fmt.Fprintf(&b, " What loads at the start (instructions, tools) takes the most, about %d tokens: /context lists it, and CLAUDE.md and MCP servers can be made smaller.", start)
	} else {
		if size > 0 && call != "" {
			fmt.Fprintf(&b, " The largest part is the output of %q, about %d tokens.", firstLine(call, 60), EstimateTokens(size))
		}
		b.WriteString(" Ask for large files in parts (some lines, a search), or for a subagent to read them.")
	}
	b.WriteString(" /compact with what to keep makes room, /clear begins anew, and /autocompact sets a higher limit.")
	return b.String()
}
