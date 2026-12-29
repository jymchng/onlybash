package tui

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/termtext"
)

// waitCeiling is how long a print-mode run waits for subagents and workflows
// after its latest answer.
const waitCeiling = "ONLYBASH_PRINT_BG_WAIT_CEILING_MS"

func printWait() time.Duration {
	if d, ok := envvar.Millis(waitCeiling); ok && d >= 0 {
		return d
	}
	return 10 * time.Minute
}

// waitingNote says on stderr what a print-mode run that has answered still
// waits for, with Claude Code's words. Only a person at a terminal needs it.
type waitingNote struct {
	ids, names []string // of the subagents that run
}

func (w *waitingNote) see(o *Options, ev *core.Event) {
	str := func(k string) string { s, _ := ev.Data[k].(string); return s }
	switch ev.Type {
	case "subagent.started":
		name := liveName(str("description"))
		if name == "" {
			name = liveName(str("agent_name"))
		}
		if name == "" {
			name = "a subagent"
		}
		w.ids, w.names = append(w.ids, str("child_task_id")), append(w.names, name)
	case "subagent.finished":
		if i := slices.Index(w.ids, str("child_task_id")); i >= 0 {
			w.ids, w.names = slices.Delete(w.ids, i, i+1), slices.Delete(w.names, i, i+1)
		}
	case "hook.missed":
		out := errOut(o)
		fmt.Fprintln(out, termtext.Fold(out, fmt.Sprintf("Warning: your administrator's %s hook %q %s. The run goes on without it.", str("event"), str("name"), str("why"))))
	case "run.waited":
		names, ms := anyStrings(ev.Data["stopped"]), int64(0)
		if f, ok := ev.Data["after_ms"].(float64); ok {
			ms = int64(f)
		}
		for i := range names {
			names[i] = cmp.Or(liveName(names[i]), "a subagent")
		}
		out := errOut(o)
		fmt.Fprintln(out, termtext.Fold(out, fmt.Sprintf("Background tasks still running after %s, stopped: %s. %s changes how long onlybash -p waits (in ms, 0: no limit).",
			time.Duration(ms)*time.Millisecond, strings.Join(names, ", "), waitCeiling)))
	case "run.waiting":
		out := errOut(o)
		if !isTTY(out) || o.OutputFormat != "text" && o.OutputFormat != "" && isTTY(o.Out) {
			return // the lines a script reads never carry it
		}
		n, _ := ev.Data["count"].(float64)
		fmt.Fprintln(out, termtext.Fold(out, w.text(int(n))))
	}
}

// text names the work: the subagents, and how many of all count are none, such
// as a workflow.
func (w *waitingNote) text(count int) string {
	names := slices.Clone(w.names)
	if more := count - len(names); more > 0 {
		names = append(names, plural(more, "task", "tasks"))
	}
	return "Waiting for background work to finish: " + strings.Join(names, ", ")
}
