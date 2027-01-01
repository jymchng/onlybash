package tui

import (
	"context"
	"fmt"
	"time"
	"unicode/utf8"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/termtext"
)

// /goal as the prompt of a print-mode run, as in Claude Code: the run goes on
// until a check says that the goal is met (runtime, goal_run.go). There is
// one answer and one result, at the end.

const goalUsage = "No goal set. Usage: /goal <condition>"

// maxGoal is the longest condition, in characters, as in the terminal.
const maxGoal = 8000

// printMessage is what print mode knows of the message it is answering.
type printMessage struct {
	raw  map[string]any // its line of stream-json input
	goal string         // the condition of its /goal
}

func (o *Options) message() printMessage {
	if o.sent == nil {
		return printMessage{}
	}
	return *o.sent
}

// printGoal makes the run's prompt a goal, or says what a /goal without a
// condition did.
func printGoal(ctx context.Context, o *Options, args string, prompt *string) (said string, ours bool, err error) {
	switch {
	case args == "":
		return goalUsage, true, nil
	case goalClears(args):
		if o.SessionID == "" || o.NewSession {
			return "No goal set", true, nil
		}
		s, err := o.Client.GetSession(ctx, o.SessionID)
		if err != nil {
			return "", true, err
		}
		if s.Goal == nil {
			return "No goal set", true, nil
		}
		return "Goal cleared: " + s.Goal.Condition, true, o.Client.ClearSessionGoal(ctx, o.SessionID)
	case utf8.RuneCountInString(args) > maxGoal:
		return "", true, errs.Errorf("a goal has at most %d characters, this one has %d", maxGoal, utf8.RuneCountInString(args))
	}
	o.sent, *prompt = &printMessage{raw: o.message().raw, goal: args}, goalPrompt(args)
	return "", false, nil
}

// goalFeedback is the line of stream-json for a check that found something
// missing, nil for one that ended the goal.
func goalFeedback(sessionID string, ev *core.Event) map[string]any {
	goal, reason, ended := goalVerdict(ev)
	if ended {
		return nil
	}
	return messageLine(sessionID, "user", "", map[string]any{"type": "text", "text": "Stop hook feedback:\n[" + goal + "]: " + reason})
}

func goalVerdict(ev *core.Event) (goal, reason string, ended bool) {
	goal, _ = ev.Data["goal"].(string)
	reason, _ = ev.Data["reason"].(string)
	return goal, reason, ev.Data["met"] == true || ev.Data["impossible"] == true || ev.Data["idle"] == true
}

// sayGoal tells on stderr how a check went. A goal that was not reached is
// always said, the rest to a person at a terminal or with --verbose.
func sayGoal(o *Options, ev *core.Event) {
	if ev.Type != "goal.checked" {
		return
	}
	out := errOut(o)
	_, reason, ended := goalVerdict(ev)
	turns, _ := ev.Data["turns"].(float64)
	ms, _ := ev.Data["elapsed_ms"].(float64)
	spent := " (" + shortDuration(time.Duration(ms)*time.Millisecond) + " · " + i18n.N(int(turns), "%d turn", "%d turns") + ")"
	line := ""
	switch {
	case ev.Data["impossible"] == true:
		line = "✘" + i18n.T(" Goal cannot be met ") + spent[1:] + ": " + reason
	case ev.Data["limit"] == true && ended:
		line = "◎" + i18n.T(" Goal ended by its own stop rule ") + spent[1:] + ": " + reason
	case ev.Data["idle"] == true:
		line = "◎" + i18n.T(" Goal not met: no tool was used in the last answers ") + spent[1:] + ": " + reason
	case !o.Verbose && !isTTY(out):
		return
	case ended:
		line = "✔" + i18n.T(" Goal achieved ") + spent[1:]
	default:
		line = "◎ " + i18n.T("Goal not met yet: ") + reason
	}
	fmt.Fprintln(out, termtext.Fold(out, termtext.Printable(line)))
}
