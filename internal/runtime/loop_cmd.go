package runtime

// /loop and the tool reminder (card P13): prompts that come back to the
// conversation that is open. The daemon's scheduler keeps them.

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/jymchng/onlybash/internal/lazyregexp"
	"github.com/jymchng/onlybash/internal/memory"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/skills"
)

// Reminder is one call of the tool reminder.
type Reminder struct {
	Action       string `json:"action"`
	Prompt       string `json:"prompt"`
	InSeconds    int64  `json:"in_seconds"`
	At           string `json:"at"`
	EverySeconds int64  `json:"every_seconds"`
	Daily        string `json:"daily"`
	Weekly       string `json:"weekly"`
	ID           string `json:"id"`
	Reason       string `json:"reason"`

	// Watch is the prompt of a watch of /ship or /steward that next goes on
	// with, or that stop is about. The model cannot give it.
	Watch string `json:"-"`
}

const reminderText = `Prompts that you send yourself later in this conversation. They come while it is open and idle; repeating ones end after 30 days.
- create: prompt, and one of in_seconds, at ("2006-01-02 15:04"), every_seconds (at least 60), daily ("09:00"), weekly ("mon,wed 09:00")
- list; delete with id
- next: in a /loop without an interval, and in /ship and /steward, goes on with the same prompt after in_seconds (60 to 3600); give the reason. stop: ends that loop`

func (e *EngineImpl) reminderTool(cfg *Config, ws *Workspace) tool {
	num := func() map[string]any { return map[string]any{"type": "integer"} }
	return tool{
		schema: model.ToolSchema{Name: "reminder", Description: reminderText, Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"action":     map[string]any{"type": "string", "enum": []string{"create", "list", "delete", "next", "stop"}},
				"prompt":     stringSchema("What to do then."),
				"in_seconds": num(), "every_seconds": num(),
				"at": stringSchema(""), "daily": stringSchema(""), "weekly": stringSchema(""), "id": stringSchema(""), "reason": stringSchema(""),
			},
			"required": []string{"action"},
		}},
		exec: func(ctx context.Context, raw json.RawMessage) toolResult {
			var r Reminder
			err := decodeArgs(raw, &r)
			if err == nil {
				err = e.remindShip(ctx, cfg, ws.Workspace, &r)
			}
			if err == nil {
				var out map[string]any
				if out, err = cfg.Remind(ctx, &r); err == nil {
					return toolResult{Data: out}
				}
			}
			return errorResult("%v", err)
		},
	}
}

const (
	maxLoopFile = 25_000
	loopOnce    = "now" // /loop now: the default prompt once, for a fixed interval

	loopDefault = `Look after this conversation's work, in this order: go on with what is unfinished; then the pull request of the current branch, if there is one: review comments, failed checks, conflicts; when nothing of that is left, one small cleanup, such as a hunt for bugs or something to simplify in what was changed here. Start nothing new. Push or delete only what the conversation already allows.`
)

var loopInterval = lazyregexp.New(`^\d+\s*[smhd]$`)

// loopPrompt is what "/loop args" asks of the model.
func loopPrompt(cfg *Config, dir, args string) string {
	args = strings.TrimSpace(args)
	what, again := args, "the prompt without the interval"
	if args == "" || args == loopOnce || loopInterval.MatchString(args) {
		what, again = defaultLoop(cfg, dir), `"/loop `+loopOnce+`"`
		if args == loopOnce {
			return what
		}
		if args != "" {
			what = args + "\n" + what
		}
	}
	return `The person wants a prompt to repeat in this conversation.
If it starts with an interval (5m, 2h) or ends with one ("every 2 hours"), in s, m, h or d: call reminder with action create, every_seconds (whole minutes, at least 60) and as prompt ` + again + `. Say how often it runs, when next and its id. Then do the prompt once now.
Without an interval: do the prompt now. As your last step call reminder: action next with in_seconds, short while something is about to change and long when it is quiet, and the reason, and tell both; or action stop when nothing is left to do.

The prompt:
` + what
}

// defaultLoop is the project's loop.md, if the repository is trusted, else the
// person's own, else the built-in prompt.
func defaultLoop(cfg *Config, dir string) string {
	dirs := make([]string, 0, 2)
	if cfg.ProjectTrusted {
		dirs = append(dirs, dir)
	}
	if home, err := os.UserHomeDir(); err == nil {
		dirs = append(dirs, home)
	}
	for _, d := range dirs {
		root, err := os.OpenRoot(filepath.Join(d, ".claude"))
		if err != nil {
			continue
		}
		text, _, err := memory.ReadRegular(root, "loop.md", maxLoopFile)
		root.Close()
		if err == nil && strings.TrimSpace(text) != "" {
			return text
		}
	}
	return loopDefault
}

// invokedLoop reports whether the prompt is /loop, with the name it was typed
// by and its arguments.
func invokedLoop(cfg *Config) (name, args string, ok bool) {
	list, args := cfg.typedSkills()
	if len(list) == 0 || list[0].Scope != skills.ScopeBundled || list[0].Name != skills.Loop && list[0].Name != skills.Proactive {
		return "", "", false
	}
	return list[0].Name, args, true
}
