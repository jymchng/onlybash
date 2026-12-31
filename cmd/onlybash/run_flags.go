package main

import (
	"context"
	"errors"
	"flag"
	"io"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/rulecheck"
	"github.com/jymchng/onlybash/internal/tui"
)

// runFlags are Claude Code's flags that only change what a run is sent with
// (card P18).
type runFlags struct {
	_ [0]func()

	fs            *flag.FlagSet
	safe          bool
	restricted    bool
	betas         string
	prompts       string
	subagents     string
	subagentsFile string
	apart         bool

	init, initOnly, maintenance bool
	hookEvents, forward         bool
}

func (r *runFlags) define(fs *flag.FlagSet) {
	r.fs = fs
	fs.BoolVar(&r.safe, "safe-mode", false, "start without your own additions, to find what breaks a session: no instruction files, skills, plugins, hooks, MCP servers, agents, output style, key bindings, status line or auto memory; permissions, provider and model stay")
	fs.BoolVar(&r.restricted, "restricted", false, "a conversation that starts no commands and stays in the working folders, for test harnesses: no bash and no web tools unless --tools names them, only the managed settings and --settings, no skills, plugins, instruction files or messages, no bypassPermissions. The hooks of --settings and the servers of --mcp-config still run")
	fs.StringVar(&r.betas, "betas", "", "with --print: beta features for the anthropic-beta header, separated by commas")
	fs.StringVar(&r.prompts, "permission-prompts", "host", "with --print: who answers permission prompts: host (--permission-prompt-tool or, when you give it with stream-json input, the program that writes there), or none, which refuses what would ask")
	fs.StringVar(&r.subagents, "append-subagent-system-prompt", "", "with --print: add text to the end of every subagent's system prompt")
	fs.StringVar(&r.subagentsFile, "append-subagent-system-prompt-file", "", "the same, with the text from a file")
	fs.BoolVar(&r.apart, "exclude-dynamic-system-prompt-sections", false, "put what belongs to you, the folder and the computer into the first message instead of the system prompt, so that runs of many people share one; not with --system-prompt")
	fs.BoolVar(&r.init, "init", false, "with --print: run the Setup hooks (matcher init) first")
	fs.BoolVar(&r.initOnly, "init-only", false, "run the Setup hooks (matcher init) and the SessionStart hooks, then exit")
	fs.BoolVar(&r.maintenance, "maintenance", false, "with --print: run the Setup hooks (matcher maintenance) first")
	fs.BoolVar(&r.hookEvents, "include-hook-events", false, "with --output-format stream-json: a line for each hook that starts and ends")
	fs.BoolVar(&r.forward, "forward-subagent-text", false, "with --output-format stream-json: also the messages of subagents, with parent_tool_use_id")
}

// check says what cannot be used and reads the file.
func (r *runFlags) check(printing bool, format string) (err error) {
	const appending = "append-subagent-system-prompt"
	switch {
	case r.prompts != "host" && r.prompts != "none":
		return errors.New("--permission-prompts must be host or none")
	case !printing && r.prompts == "none":
		return errors.New("--permission-prompts requires --print")
	case !printing && r.betas != "":
		return errors.New("--betas requires --print")
	case !printing && r.subagents+r.subagentsFile != "":
		return errs.Errorf("--%s requires --print", appending)
	case !printing && (r.init || r.maintenance):
		return errors.New("--init and --maintenance require --print; --init-only runs the hooks alone")
	case r.init && r.maintenance:
		return errors.New("--init and --maintenance cannot be used together")
	case r.initOnly && (r.maintenance || format != "text"):
		return errors.New("--init-only starts no conversation: use it without --maintenance and --output-format")
	case r.hookEvents && format != "stream-json":
		return errors.New("--include-hook-events requires --print and --output-format=stream-json")
	case r.forward && format != "stream-json":
		return errors.New("--forward-subagent-text requires --print and --output-format=stream-json")
	case r.subagents != "" && r.subagentsFile != "":
		return errs.Errorf("--%s and --%[1]s-file cannot be used together", appending)
	}
	names := strings.FieldsFunc(r.betas, func(c rune) bool { return c == ',' || c == ' ' })
	for _, n := range names {
		if strings.ContainsFunc(n, func(c rune) bool { return c <= ' ' || c > '~' }) {
			return errs.Errorf("--betas: %q is not the name of a beta feature", n)
		}
	}
	r.betas = strings.Join(names, ",")
	r.subagents, err = withFile(appending, r.subagentsFile, r.subagents)
	return err
}

// options puts them on a run.
func (r *runFlags) options(o *tui.Options) {
	o.SafeMode, o.Betas, o.AppendSubagentPrompt = r.safe, r.betas, r.subagents
	o.ExcludeDynamicSections, o.Restricted = r.apart, r.restricted
	if r.prompts == "none" { // the tool is not asked either
		o.RefusePrompts, o.PermissionPromptTool = true, ""
	}
	if r.fs != nil { // attach and agents define none of these flags
		r.fs.Visit(func(f *flag.Flag) { // a program that does not know of the questions would leave them open
			if f.Name == "permission-prompts" && r.prompts == "host" && o.InputFormat == "stream-json" && o.PermissionPromptTool == "" {
				o.HostAnswers = true
			}
		})
	}
	o.HookEvents = r.hookEvents
	o.ForwardSubagents = r.forward || o.OutputFormat == "stream-json" && envvar.Truthy(envvar.ForwardSubagents)
	switch {
	case r.init, r.initOnly:
		o.Setup = "init"
	case r.maintenance:
		o.Setup = "maintenance"
	}
	if r.initOnly {
		o.SetupOnly, o.NoPersistence, o.Out = true, true, io.Discard
	}
}

var safeModeNote = i18n.Mark("Safe mode: your instruction files, skills, plugins, hooks, MCP servers, agents, output style, key bindings, status line and auto memory are off. Start without --safe-mode to have them again.")

var restrictedNote = i18n.Mark("Restricted: the agent starts no commands and its file tools stay in the working folders. What --mcp-config and the hooks of --settings start is not held back.")

// restrictedMode is the permission mode of a --restricted conversation: the one
// that was given, else that of --settings or of the administrator. The person's
// own settings do not count.
func restrictedMode(mode core.PermissionMode, given bool, flag *config.Settings) (core.PermissionMode, error) {
	if !given {
		mode = core.PermAuto
		for _, s := range []*config.Settings{flag, config.ManagedOnly()} {
			if s != nil && s.Permissions != nil && s.Permissions.DefaultMode != "" {
				if m, ok := core.ParsePermissionMode(s.Permissions.DefaultMode); ok {
					mode = m
					break
				}
			}
		}
	}
	if mode == core.PermBypass {
		return mode, errors.New("bypassPermissions not supported in restricted mode")
	}
	return mode, nil
}

// managedStatusLine is the status line of the managed settings, which safe
// mode keeps.
func managedStatusLine() config.StatusLine {
	s := config.ManagedOnly()
	if s.StatusLine == nil || s.StatusLine.Type != "" && s.StatusLine.Type != "command" {
		return config.StatusLine{}
	}
	return *s.StatusLine
}

// toolNote names the words of --tools that are no tool: they are left out, and
// a list of only such words leaves no tool at all.
func toolNote(spec string) []string {
	if spec == "none" {
		return nil
	}
	none := rulecheck.NoTool(strings.FieldsFunc(spec, func(c rune) bool { return c == ',' || c == ' ' || c == '\n' }))
	if len(none) == 0 {
		return nil
	}
	return []string{i18n.F("--tools: OnlyBash has no tool named %s", strings.Join(none, ", "))}
}

// hookMayBegin reports whether an approved SessionStart hook could supply the
// first message of a print-mode run that got no prompt.
func hookMayBegin(dir, settingSources string, pluginDirs []string, flag *config.Settings) bool {
	set := hooks.Load(dir, strings.FieldsFunc(settingSources, func(r rune) bool { return r == ',' || r == ' ' }), flag)
	if len(pluginDirs) > 0 {
		list, _ := config.DirPlugins(context.Background(), pluginDirs, dir)
		set.AddPluginDirs(list)
	}
	return slices.ContainsFunc(set.Sources, func(s hooks.Source) bool {
		return s.Status == hooks.StatusApproved && slices.ContainsFunc(s.Handlers, func(h hooks.Handler) bool { return h.Event == hooks.SessionStart })
	})
}
