package tui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/errs"
	llm "github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/skills"
	"github.com/jymchng/onlybash/internal/termtext"
)

// /model, /effort, /rename, /mcp and /config key=value as the prompt of a
// print-mode run, as in Claude Code: done here, without a request to a model.

// printCommands are done on this side (printCommand).
var printCommands = []string{"/model", "/effort", "/rename", "/mcp", "/config", "/init", "/goal"}

// daemonCommands are the terminal's commands that the daemon answers, too.
var daemonCommands = []string{"/compact", "/output-style", "/skill-doctor", "/import"}

// configInPrint are the settings that /config saves with -p: how the terminal
// looks, and how the model answers. The others decide what may run, where data
// goes or what starts by itself, or are asked about in the terminal.
var configInPrint = []string{
	"alwaysThinkingEnabled", "autoCompact", "autoCompactTokens", "autoScrollEnabled", "awaySummaryEnabled", "axScreenReader", "compactKeepTokens", "compactMethod",
	"copyFullResponse", "copyOnSelect", "editorMode", "effortLevel", "emojiCompletionEnabled", "interfaceLanguage", "language", "maxProseWidth", "model", "outputStyle",
	"preferredNotifChannel", "prefersReducedMotion", "promptSuggestionEnabled", "respectGitignore", "showTurnDuration", "spinnerTipsEnabled",
	"syntaxHighlightingDisabled", "terminalProgressBarEnabled", "terminalTitleFromRename", "theme", "timeFormat", "timeZone", "verbose", "viewMode",
	"vimInsertModeRemaps",
}

// printCommand does what text says when it is a command for this side. It
// returns what to print; with an error nothing was changed, or not all. /init
// and /goal are prompts of their own, which take the place of the text.
func printCommand(ctx context.Context, o *Options, prompt *string) (said string, ours bool, err error) {
	text := *prompt
	word, ok := skills.CommandName(text)
	if !ok || o.DisableSlashCommands || o.PipedInput {
		return "", false, nil
	}
	_, args := skills.CutCommand(text)
	name := fullCommandName("/" + word)
	if !hasCommand(slashCommands, name) || slices.Contains(daemonCommands, name) {
		return "", false, nil
	}
	// A skill of that name goes first.
	if list, lerr := o.Client.ListSkills(ctx, projectDir(o), o.SessionID, o.folders()); lerr == nil {
		if sk, found := skills.Find(list.Skills, word); found && sk.UserInvocable && sk.Enabled() {
			return "", false, nil
		}
	}
	switch name {
	case "/model":
		said, err = printModel(ctx, o, args)
	case "/effort":
		said, err = printEffort(o, args)
	case "/rename":
		said, err = printRename(ctx, o, args)
	case "/mcp":
		said, err = printMCP(ctx, o, args)
	case "/config":
		said, err = printConfig(o, args)
	case "/goal":
		return printGoal(ctx, o, args, prompt)
	case "/init":
		*prompt = initPrompt
		return "", false, nil
	default:
		err = errs.Errorf("%s is a command of the terminal: it does nothing with -p. These work there: /model, /effort, /rename, /mcp, /config key=value, /init, /goal, %s and skills",
			name, strings.Join(daemonCommands, ", "))
	}
	return said, true, err
}

// printSession is the conversation that a command changes: the one that goes
// on, or a new one that --resume opens.
func printSession(ctx context.Context, o *Options) (hint string, err error) {
	switch {
	case o.NoPersistence:
		return "", errors.New("there is no conversation to change: --no-session-persistence keeps none")
	case o.NewSession:
		return "", errors.New("there is no conversation yet: send a message first, or start it with --model or --name")
	case o.SessionID != "":
		return "", nil
	}
	s, err := o.Client.CreateProjectSession(ctx, o.AgentID, o.Workspace)
	if err != nil {
		return "", err
	}
	o.SessionID = s.ID
	if o.InputFormat == "stream-json" {
		return "", nil
	}
	return " Go on with it: onlybash --resume " + s.ID, nil
}

func printModel(ctx context.Context, o *Options, args string) (string, error) {
	if args == "" {
		return "Model: " + o.Model + " (" + o.Provider + "). /model NAME changes it for this conversation.", nil
	}
	provider, id, err := namedInCatalog(ctx, o, args)
	if err != nil {
		return "", err
	}
	if !o.RemoteServer {
		st, err := config.ModelSettings(projectDir(o))
		if err != nil {
			return "", err
		}
		if llm.AliasFamily(id, false) == "" && !strings.EqualFold(id, "default") && len(st.AllowedModels([]string{id})) == 0 {
			return "", errs.Errorf("the settings do not allow the model %s (availableModels, deniedModels)", id)
		}
	}
	hint, err := printSession(ctx, o)
	if err != nil {
		return "", err
	}
	said, err := o.Client.SwitchModel(ctx, o.SessionID, map[string]any{"model": id, "provider": provider, "source": "command"})
	if err != nil {
		return "", err
	}
	o.Model, o.Provider = id, provider
	return strings.Join(append([]string{"Model set to " + id + " (" + provider + ") for this conversation." + hint}, said...), "\n"), nil
}

// namedInCatalog finds a model by its name, or by PROVIDER/NAME: with the
// provider in use first. An alias (opus, default) is for each run to resolve.
func namedInCatalog(ctx context.Context, o *Options, name string) (provider, id string, err error) {
	if strings.EqualFold(name, "default") || llm.AliasFamily(name, false) != "" {
		return o.Provider, strings.ToLower(name), nil
	}
	cat, err := o.Client.ListModels(ctx)
	if err != nil {
		return "", "", err
	}
	in := func(p *client.ProviderModels, name string) string {
		i := slices.IndexFunc(p.Models, func(m string) bool { return strings.EqualFold(m, name) })
		if i < 0 {
			return ""
		}
		return p.Models[i]
	}
	var others []string
	listed := false
	for i := range cat.Providers {
		p := &cat.Providers[i]
		if p.Name == o.Provider {
			listed = p.Source != "" // else only the model it starts with
			if id := in(p, name); id != "" {
				return p.Name, id, nil
			}
		}
		if rest, ok := strings.CutPrefix(name, p.Name+"/"); ok && p.Configured {
			if id := in(p, rest); id != "" {
				return p.Name, id, nil
			}
		}
		if id := in(p, name); id != "" && p.Configured {
			others = append(others, p.Name+"/"+id)
		}
	}
	switch {
	case len(others) == 1:
		provider, id, _ = strings.Cut(others[0], "/")
		return provider, id, nil
	case len(others) > 1:
		return "", "", errs.Errorf("several providers have a model %s: name one of %s", name, strings.Join(others, ", "))
	case !listed: // a provider that tells of no models: the first request shows it
		return o.Provider, name, nil
	}
	return "", "", errs.Errorf("%s has no model %s, nor has another provider that is set up. /model in the terminal lists them", o.Provider, name)
}

func printEffort(o *Options, args string) (string, error) {
	level, session := parseEffort(args)
	word, _, _ := strings.Cut(level, " ")
	if o.InputFormat != "stream-json" && (session || level == "max" || word == ultracode) {
		return "", errors.New("this holds for one run only, and this run ends here: start the run it is for with --effort " + firstNonEmptyStr(word, "LEVEL"))
	}
	if word == ultracode {
		on := !strings.HasSuffix(level, " off")
		if rest := strings.TrimSpace(strings.TrimPrefix(level, ultracode)); rest != "" && rest != "on" && rest != "off" {
			return "", errors.New("usage: /effort ultracode [on|off]")
		}
		o.Ultracode = &on
		return "Ultracode is " + map[bool]string{true: "on", false: "off"}[on] + " for this run.", nil
	}
	m := &model{opts: *o, provider: o.Provider}
	said, failed := m.effortText(o.Provider, o.Model, args)
	if failed {
		return "", errors.New(said)
	}
	o.Effort, o.EffortPicked, o.SavedEffort = m.opts.Effort, m.opts.EffortPicked, m.opts.SavedEffort
	return said, nil
}

func printRename(ctx context.Context, o *Options, args string) (string, error) {
	name := cleanTitle(args)
	for _, e := range o.History {
		text, _ := e["content"].(string)
		if name == "" && e["role"] == "user" && !strings.HasPrefix(text, "/") {
			name = titleFromPrompt(text)
		}
	}
	if name == "" {
		return "", errors.New("couldn't generate a name: no conversation yet. Usage: /rename <name>")
	}
	hint, err := printSession(ctx, o)
	if err != nil {
		return "", err
	}
	if err := o.Client.RenameSession(ctx, o.SessionID, name); err != nil {
		return "", err
	}
	return "Session renamed to: " + name + "." + hint, nil
}

func printMCP(ctx context.Context, o *Options, args string) (string, error) {
	if args != "" {
		return "", errors.New("/mcp takes no argument with -p: it lists the servers. onlybash mcp approves, adds and removes them")
	}
	plugged := o.PluginDirs
	if o.StrictMCPConfig {
		plugged = nil
	}
	list, err := o.Client.ListMCP(ctx, projectDir(o), plugged...)
	if err != nil {
		return "", err
	}
	if len(list.Servers) == 0 {
		return "No MCP servers configured.", nil
	}
	lines := make([]string, 0, len(list.Servers))
	for i := range list.Servers {
		s := &list.Servers[i]
		line := termtext.OneLine(s.Name) + ": " + s.State
		if n := len(s.Tools); n > 0 {
			line += ", " + plural(n, "tool", "tools")
		}
		if s.Error != "" {
			line += " (" + termtext.OneLine(s.Error) + ")"
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n"), nil
}

func printConfig(o *Options, args string) (string, error) {
	switch {
	case args == "--help" || args == "-h" || args == "help":
		return configSetUsage + "\nKeys with -p: " + strings.Join(configInPrint, ", "), nil
	case args == "":
		return "", errors.New("/config takes key=value with -p. " + configSetUsage)
	case o.RemoteServer:
		return "", errors.New("this session's server has settings of its own: change them there")
	}
	pairs, bad := configPairs(args)
	if bad != "" {
		return "", errs.Errorf("not a key=value pair: %s. %s", bad, configSetUsage)
	}
	for _, p := range pairs { // all or none
		if top, _, _ := strings.Cut(p.key, "."); !slices.Contains(configInPrint, top) {
			return "", errs.Errorf("%s is not set with -p, and nothing was saved. Use /config in the terminal, or onlybash config set", termtext.Printable(p.key))
		}
	}
	var said []string
	for _, p := range pairs {
		if err := config.SetSetting(p.key, p.value); err != nil {
			return "", errs.Errorf("%s is not saved: %w", termtext.Printable(p.key), err)
		}
		text, _ := savedText(p)
		said = append(said, text)
	}
	return strings.Join(said, "\n"), nil
}

// printSaid writes a command's answer in the format of the run.
func printSaid(ctx context.Context, o *Options, said string, failure error) error {
	out := termtext.Terminal(o.Out)
	if o.OutputFormat != "json" && o.OutputFormat != "stream-json" {
		if failure == nil {
			_, failure = fmt.Fprintln(out, said)
		}
		return failure
	}
	line := resultLine("success", said, o.SessionID, nil)
	line["terminal_reason"] = "completed"
	if failure != nil {
		line = failedLine("error_during_execution", failure.Error(), o.SessionID)
	}
	if o.OutputFormat == "stream-json" {
		if err := o.lineOut().write(ctx, initLine(o, o.SessionID, nil)); err != nil {
			return err
		}
		if raw := o.message().raw; raw != nil {
			again := map[string]any{"session_id": o.SessionID, "parent_tool_use_id": nil, "isReplay": true, "uuid": lineUUID()}
			for k, v := range raw {
				again[k] = v
			}
			if err := o.lineOut().write(ctx, again); err != nil {
				return err
			}
		}
	}
	if err := o.lineOut().write(ctx, line); err != nil {
		return err
	}
	if failure != nil {
		return ErrPrintFailed
	}
	return nil
}
