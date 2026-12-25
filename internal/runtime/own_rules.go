package runtime

import (
	"fmt"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/calls"
	"github.com/jymchng/onlybash/internal/core"
)

// In auto mode the agent reads what the person does not allow, so that it does
// not find out by being refused. It is information: the rules are checked as
// before. The list is in the turn context (turn_context.go), once, and again
// when it changes or a compaction dropped it.

const (
	ownRulesHead = "Rules for auto mode, from the settings. What they name is refused, however it is written. An earlier list no longer counts."
	noOwnRules   = ownRulesHead + "\nThere are none now.\n"

	maxOwnRules = 6 << 10 // bytes; past it the agent hears how many are missing
	maxOwnRule  = 300     // characters of one
)

// ownRules is that list, "" without any.
func ownRules(cfg *Config) string {
	var b calls.Builder
	b.WriteString(ownRulesHead + "\n")
	head, left := b.Len(), 0
	add := func(line string) {
		if left > 0 || b.Len()+len(line) > maxOwnRules {
			left++
			return
		}
		b.WriteString("- " + strings.ReplaceAll(line, "</", "< /") + "\n") // no text ends the block
	}
	if j := cfg.Judge; j != nil {
		words := func(list []string, what string) {
			for _, e := range list {
				if e = strings.Join(strings.Fields(e), " "); e != "" && e != core.AutoModeDefaults {
					add(what + truncateRunes(e, maxOwnRule))
				}
			}
		}
		words(j.Rules.HardDeny, "Always blocked: ")
		words(j.Rules.SoftDeny, "Blocked unless the user asks for exactly this: ")
	}
	if r := cfg.Rules; r != nil {
		var done []string
		for _, rule := range r.Deny {
			if slices.Contains(done, rule) {
				continue
			}
			done = append(done, rule)
			from := r.source(rule)
			if r.Project[rule] {
				from += ", a file of the project that others may have written"
			}
			add(fmt.Sprintf("Denied: %q (%s)", truncateRunes(rule, maxOwnRule), from))
		}
	}
	if b.Len() == head {
		return ""
	}
	if left > 0 {
		fmt.Fprintf(&b, "%d more are not shown.\n", left)
	}
	return b.String()
}

// rulesToSay is ownRules when the conversation's last list is another one.
// newest is the message that the next block goes to: what it has is replaced.
func (n *turnNotes) rulesToSay(rules string, newest int) string {
	for _, note := range slices.Backward(n.notes) {
		if note.Index >= newest || !strings.Contains(note.Text, ownRulesHead) {
			continue
		}
		switch {
		case rules != "" && strings.Contains(note.Text, rules), rules == "" && strings.Contains(note.Text, noOwnRules):
			return ""
		case rules == "":
			return noOwnRules
		}
		break
	}
	return rules
}
