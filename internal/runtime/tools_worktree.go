package runtime

// enter_worktree and exit_worktree, Claude Code's EnterWorktree and
// ExitWorktree: the conversation goes on in a git worktree of the project,
// and comes back.

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/lazyregexp"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/pin"
	"github.com/jymchng/onlybash/internal/sandbox"
)

// Worktrees moves a conversation into a worktree and out of it. confirm asks
// the person, whatever the rules and answers before say; an error is their no.
type Worktrees interface {
	Enter(ctx context.Context, name, path string, confirm func(question string) error) (*Moved, error)
	Exit(ctx context.Context, remove bool, confirm func(question string) error) (*Moved, error)
}

// Moved is what a run works with after it moved to another folder.
type Moved struct {
	Dir                 string
	Apart               *Apart
	Executor            sandbox.Executor
	Network, NetworkOff bool
	Sandbox             *SandboxInfo
	Hooks               HookRunner
	Note                string // for the model
}

// Apart says that a run works in a worktree: nothing it does may act on the
// main checkout.
type Apart struct {
	Top  string // of the worktree
	Main string // the main checkout
}

func (cfg *Config) move(ws *Workspace, to *Moved) {
	cfg.Workspace, ws.Root, ws.Workspace = to.Dir, to.Dir, to.Dir
	cfg.Apart, cfg.Executor, cfg.Hooks = to.Apart, to.Executor, to.Hooks
	cfg.Network, cfg.NetworkOff, cfg.Sandbox = to.Network, to.NetworkOff, to.Sandbox
}

// confirmer asks the person about what no rule and no earlier answer decides.
func (e *EngineImpl) confirmer(ctx context.Context, cfg *Config, stopped **toolResult) func(string) error {
	return func(question string) error {
		ask := permissionPrompt(cfg)
		if ask == nil || effectiveMode(cfg) == core.PermDontAsk {
			return errors.New("this needs the user's yes, and nobody can be asked here")
		}
		a, comment, err := askPermission(ctx, ask, core.Question{Kind: core.QuestionPermission, Header: "Worktree", Question: question,
			Options: []core.QuestionOption{{Label: "Yes", Scope: core.ScopeOnce}, {Label: "No, and tell OnlyBash what to do differently (esc)", Scope: core.ScopeNo}}})
		switch {
		case errors.Is(err, ErrDeclined):
			*stopped = stopResult()
		case err != nil:
			return err
		case a == "Yes":
			return nil
		default:
			*stopped = declineResult(a, comment)
		}
		return errors.New("the user said no")
	}
}

func (e *EngineImpl) worktreeTools(cfg *Config, ws *Workspace) (enter, exit tool) {
	run := func(name string, do func(ctx context.Context, raw json.RawMessage, confirm func(string) error) (*Moved, error)) func(context.Context, json.RawMessage) toolResult {
		return func(ctx context.Context, raw json.RawMessage) toolResult {
			if isSubagent(cfg) {
				return errorResult("only the main agent can change where the conversation works; stay in your folder")
			}
			switch effectiveMode(cfg) {
			case core.PermPlan:
				return errorResult("Plan mode is on: no worktree is made, entered or left yet. Present your plan with exit_plan_mode first.")
			case core.PermManual, core.PermDontAsk:
				if r := e.ask(ctx, cfg, permExternal, name, string(raw), false, ""); r != nil {
					return *r
				}
			}
			var stopped *toolResult
			to, err := do(ctx, raw, e.confirmer(ctx, cfg, &stopped))
			switch {
			case stopped != nil:
				return *stopped
			case err != nil:
				return errorResult("%v", err)
			}
			cfg.move(ws, to)
			return toolResult{Data: map[string]any{"folder": to.Dir, "message": to.Note}}
		}
	}
	enter = tool{
		schema: model.ToolSchema{
			Name: "enter_worktree",
			Description: "Make a git worktree of this project (its own folder and branch, from the current commit) and go on working there. Only when the user asks for a worktree, or their instructions do; not to switch branches or start a feature.\n" +
				"- With path you go into a worktree that exists instead. From inside a worktree only path works, for one under .onlybash/worktrees.\n" +
				"- Your commands then run there, and changes in the main checkout are refused.",
			Parameters: objectSchema(map[string]any{
				"name": stringSchema("A name for the new worktree: letters, digits, '.', '_' and '-'. Default: a random one."),
				"path": stringSchema("The folder of a worktree of this repository that exists. Not together with name."),
			}),
		},
		exec: run("enter_worktree", func(ctx context.Context, raw json.RawMessage, confirm func(string) error) (*Moved, error) {
			var args struct{ Name, Path string }
			if err := decodeArgs(raw, &args); err != nil {
				return nil, err
			}
			if args.Name != "" && args.Path != "" {
				return nil, errors.New("give name or path, not both")
			}
			if effectiveMode(cfg) == core.PermBypass {
				confirm = func(string) error { return nil }
			}
			return cfg.Worktrees.Enter(ctx, args.Name, args.Path, confirm)
		}),
	}
	exit = tool{
		schema: model.ToolSchema{
			Name: "exit_worktree",
			Description: "Leave the worktree this conversation works in and go back to the folder it came from. Only when the user asks for it.\n" +
				"- keep leaves the worktree and its branch; remove deletes both, with everything in them. The user is asked first when there are changes or commits.",
			Parameters: objectSchema(map[string]any{
				"action": enumSchema("What happens to the worktree.", "keep", "remove"),
			}, "action"),
		},
		exec: run("exit_worktree", func(ctx context.Context, raw json.RawMessage, confirm func(string) error) (*Moved, error) {
			var args struct{ Action string }
			if err := decodeArgs(raw, &args); err != nil {
				return nil, err
			}
			if args.Action != "keep" && args.Action != "remove" {
				return nil, errors.New("action: use keep or remove")
			}
			return cfg.Worktrees.Exit(ctx, args.Action == "remove", confirm)
		}),
	}
	return enter, exit
}

var gitFolder = lazyregexp.New(`\bGIT_(?:DIR|WORK_TREE)=("[^"]*"|'[^']*'|[^\s;&|]+)`)

// apart refuses what a run in a worktree would do in the main checkout: work
// in it with a command, point git at it, or change one of its files. What
// cannot be told from the text is not refused.
func (cfg *Config) apart(class permClass, detail string) *toolResult {
	if r := cfg.ship.refuse(class, detail); r != nil {
		return r
	}
	if r := cfg.outside(class, detail); r != nil {
		return r
	}
	if r := cfg.beside(class, detail); r != nil {
		return r
	}
	if cfg.Apart == nil || class != permExec && class != permEdit {
		return nil
	}
	found := ""
	look := func(from, p string) string {
		p, abs, ok := nativePath(p)
		if !ok {
			return from
		}
		if !abs {
			p = filepath.Join(from, p)
		}
		real := resolvedFar(p)
		if found == "" && within(pin.Resolved(cfg.Apart.Main), real) && !within(pin.Resolved(cfg.Apart.Top), real) {
			found = p
		}
		return p
	}
	if class == permEdit {
		look(cfg.Workspace, detail)
	} else {
		at := cfg.Workspace
		for _, c := range commandsInside(detail) {
			if len(c.words) == 0 {
				continue
			}
			word := func(i int) (string, bool) {
				if i >= len(c.words) || c.words[i].open || c.words[i].subst {
					return "", false
				}
				if c.words[i].quoted {
					return c.words[i].text, true
				}
				return expandHome(c.words[i].text), true
			}
			switch strings.TrimSuffix(strings.ToLower(filepath.Base(c.words[0].text)), ".exe") {
			case "cd", "pushd":
				if to, ok := word(1); ok && !strings.HasPrefix(to, "-") {
					at = look(at, to)
				}
			case "git":
				in := at
				for i := 1; i < len(c.words) && strings.HasPrefix(c.words[i].text, "-"); i++ {
					name, value, joined := strings.Cut(c.words[i].text, "=")
					switch name {
					case "-C", "--git-dir", "--work-tree":
						ok := joined && !c.words[i].open
						if !joined {
							i++
							value, ok = word(i)
						}
						if ok && name == "-C" {
							in = look(in, value)
						} else if ok {
							look(in, value)
						}
					case "-c", "--namespace", "--exec-path", "--super-prefix", "--config-env":
						if !joined {
							i++
						}
					}
				}
			}
		}
		for _, m := range gitFolder.FindAllStringSubmatch(detail, -1) {
			if v := strings.Trim(m[1], `"'`); !strings.Contains(v, "$") {
				look(cfg.Workspace, v)
			}
		}
	}
	if found == "" {
		return nil
	}
	r := errorResult("This conversation works in the worktree %s, so nothing was done in the main checkout (%s). Work with the files of the worktree; to go back, the user can ask you to use exit_worktree.", cfg.Apart.Top, found)
	r.refused = true
	return &r
}

// resolvedFar follows the links in p as far as p exists.
func resolvedFar(p string) string {
	rest := ""
	for at := filepath.Clean(p); ; at = filepath.Dir(at) {
		if real, err := filepath.EvalSymlinks(at); err == nil {
			return filepath.Join(real, rest)
		}
		if filepath.Dir(at) == at {
			return p
		}
		rest = filepath.Join(filepath.Base(at), rest)
	}
}
