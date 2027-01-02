package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/importing"
	"github.com/jymchng/onlybash/internal/lazyregexp"
	"github.com/jymchng/onlybash/internal/mcp"
	"github.com/jymchng/onlybash/internal/pin"
	"github.com/jymchng/onlybash/internal/pullrequest"
	"io"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/charmbracelet/x/term"

	"github.com/jymchng/onlybash/internal/api"
	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/sandbox"
	"github.com/jymchng/onlybash/internal/server"
	"github.com/jymchng/onlybash/internal/store"
	"github.com/jymchng/onlybash/internal/termtext"
	"github.com/jymchng/onlybash/internal/tui"
)

func init() {
	subcommands["chat"] = runChat
	subcommands["attach"] = func(args []string, out, stderr io.Writer) int { return launchChat("attach", args, out, stderr) }
	subcommands["agents"] = func(args []string, out, stderr io.Writer) int { return launchChat("agents", args, out, stderr) }
}

// runChat implements `onlybash chat`: it starts the Claude-Code-styled terminal
// client against the configured OnlyBash server.
func runChat(args []string, stdout, stderr io.Writer) int {
	return launchChat("chat", args, stdout, stderr)
}

// newOptions gives launchChat options outside its frame: each of its 240 calls
// carries a pointer map of all of that (PRD-036).
//
//go:noinline
func newOptions() *tui.Options { return new(tui.Options) }

func launchChat(command string, args []string, stdout, stderr io.Writer) int {
	return withMoves(command, args, stdout, stderr)
}

// openChat is one start of the client. mv says where /cd came from, and gets
// where it goes next.
func openChat(command string, args []string, stdout, stderr io.Writer, mv *chatMove) int {
	startDir, _ := os.Getwd()
	visiting := command == "attach" && mv.from != nil && mv.from.Open // opened from the hub or /tasks
	fs := flag.NewFlagSet("onlybash "+command, flag.ContinueOnError)
	var all bool
	var cwd string
	if command == "agents" {
		fs.BoolVar(&all, "all", false, "include completed sessions in JSON")
		fs.StringVar(&cwd, "cwd", "", "list sessions under this path")
	}
	var latest, resume, background bool
	var fromPR string
	var name string
	var printResult, allowBypass, verbose bool
	outputFormat, inputFormat := "text", "text"
	var systemPromptFile, appendSystemPromptFile, agentsArg, autocompact string
	given := runFlags{prompts: "host"} // agents and attach define no such flag
	var systemPrompt, appendSystemPrompt, fallbackModel, jsonSchema, newSessionID, effort string
	var maxTurns int
	var allowedTools, disallowedTools toolRuleList
	var channels channelList
	var addDirs dirList
	var pluginDirs pluginList
	var pluginURLs urlList
	var toolsFlag optionalString
	var partialMessages, replayUser, suggestions, noPersistence, forkSession, noSlash, strictMCP, bare, requireHooks bool
	var mcpConfigs stringList
	var worktree optionalValue
	var settingsArg, debugFile, promptTool, settingSources string
	var debugFlag optionalValue
	var maxCost float64
	var axFlag bool
	var goalFlags goalFlowFlags
	if command != "agents" && command != "attach" {
		goalFlags.register(fs)
		fs.BoolVar(&background, "bg", false, "start the session in the background")
		fs.BoolVar(&background, "background", false, "start the session in the background")
		fs.StringVar(&name, "n", "", "session display name")
		fs.StringVar(&name, "name", "", "session display name")
		fs.BoolVar(&printResult, "p", false, "print the response and exit")
		fs.BoolVar(&printResult, "print", false, "print the response and exit")
		fs.StringVar(&outputFormat, "output-format", "text", "with --print: text, json (one result object) or stream-json (one JSON event per line; needs --verbose)")
		fs.StringVar(&inputFormat, "input-format", "text", "with --print: text, or stream-json (one user message per stdin line; needs --output-format=stream-json)")
		fs.BoolVar(&verbose, "verbose", false, "show the tool calls and their output unfolded; with --print: running commands' new output lines on stderr (text), or every event (stream-json)")
		fs.StringVar(&systemPrompt, "system-prompt", "", "replace OnlyBash's system prompt for this conversation")
		fs.StringVar(&appendSystemPrompt, "append-system-prompt", "", "add text to the end of the system prompt")
		fs.StringVar(&systemPromptFile, "system-prompt-file", "", "the same from a file; with --system-prompt both count, the file first")
		fs.StringVar(&appendSystemPromptFile, "append-system-prompt-file", "", "the same from a file; with --append-system-prompt both count, the file first")
		fs.StringVar(&agentsArg, "agents", "", "subagents for this conversation, as JSON: {\"NAME\": {\"description\": …, \"prompt\": …}}; with --print also a file")
		fs.StringVar(&autocompact, "autocompact", "", "compact this conversation at so many tokens (200000, 200k, 1m), or auto; nothing is saved")
		fs.IntVar(&maxTurns, "max-turns", 0, "with --print: the most model turns")
		fs.StringVar(&jsonSchema, "json-schema", "", "with --print: a JSON Schema (an object) the result must match")
		fs.StringVar(&fallbackModel, "fallback-model", "", "models to go on with, in order, when the model is overloaded or not available (comma separated; setting fallbackModel)")
		fs.StringVar(&newSessionID, "session-id", "", "use this UUID as the new conversation's session id")
		fs.BoolVar(&partialMessages, "include-partial-messages", false, "with --print --output-format=stream-json: also print text as it arrives")
		fs.BoolVar(&replayUser, "replay-user-messages", false, "with stream-json input and output: echo each user message back")
		fs.BoolVar(&suggestions, "prompt-suggestions", false, "with --print --output-format=stream-json: after a turn, also print the prompt you are likely to send next (one more request to the model)")
		fs.BoolVar(&noPersistence, "no-session-persistence", false, "with --print: keep nothing to resume")
		fs.BoolVar(&forkSession, "fork-session", false, "with --resume or --continue: continue in a new session, leaving the original as it was")
		fs.StringVar(&fromPR, "from-pr", "", "choose among the conversations that opened or worked on this pull request: a number or an address")
		fs.Var(&debugFlag, "debug", "write API calls and events to ~/.onlybash/debug/; --debug=api,events or --debug='!events' filters")
		fs.Var(&debugFlag, "d", "short for --debug")
		fs.StringVar(&debugFile, "debug-file", "", "write the debug log to this file (turns --debug on)")
		given.define(fs)
		fs.StringVar(&promptTool, "permission-prompt-tool", "", "with --print: an MCP tool (mcp__server__tool) that answers permission prompts")
		fs.StringVar(&settingSources, "setting-sources", "", "where settings, skills, commands, agents and workflows are read from: user, project, local, with commas (managed ones always apply)")
		fs.StringVar(&settingsArg, "settings", "", "a settings file or JSON string for this conversation, over the settings files")
		fs.Var(&worktree, "worktree", "work in a new git worktree (.onlybash/worktrees/NAME, branch worktree-NAME); NAME is optional; '#123' or an address takes a pull request")
		fs.Var(&worktree, "w", "short for --worktree")
		fs.Var(&mcpConfigs, "mcp-config", "MCP servers for this conversation: a JSON string or file with {\"mcpServers\": …} (repeatable)")
		fs.BoolVar(&strictMCP, "strict-mcp-config", false, "use only the --mcp-config servers, ignoring every other MCP configuration")
		fs.BoolVar(&bare, "bare", false, "minimal mode: no skills, project instruction files, auto-memory, configured MCP servers, permission rules except managed ones, or web tools unless --tools names them")
		fs.BoolVar(&requireHooks, "require-hooks", false, "fail before the first model call if a configured hook would not run (not approved, changed, denied or invalid)")
		fs.BoolVar(&noSlash, "disable-slash-commands", false, "turn off slash commands and skills: text starting with / goes to the model")
		fs.StringVar(&effort, "effort", "", "reasoning effort for the conversation: low, medium, high, xhigh, max, a level of your provider's own, or ultracode (xhigh, and workflows without being asked)")
		fs.Var(&toolsFlag, "tools", `built-in tools to offer: "" for none, "default" for all, or names (e.g. "Bash,Edit,Read")`)
		fs.Var(&pluginDirs, "plugin-dir", "load a plugin from this folder or .zip archive, or those in a folder of plugins, for this conversation, without installing it (repeatable; for plugin development)")
		fs.Var(&pluginURLs, "plugin-url", "fetch a plugin's .zip archive from an https address for this conversation; you are shown what is in it and asked first (repeatable; #sha256=DIGEST after it answers for you)")
		fs.Var(&channels, "channels", "MCP servers that may send messages into this conversation: plugin:NAME@MARKETPLACE or server:NAME, several with spaces (repeatable; research preview in Claude Code)")
		fs.Var(&addDirs, "add-dir", "another folder the file tools may use (repeatable)")
		for _, n := range []string{"allowed-tools", "allowedTools"} {
			fs.Var(&allowedTools, n, "permission rules allowed without asking, e.g. \"Bash(git *) Edit\"")
		}
		for _, n := range []string{"disallowed-tools", "disallowedTools"} {
			fs.Var(&disallowedTools, n, "permission rules refused; a bare tool name removes the tool, e.g. \"WebSearch\"")
		}
		fs.BoolVar(&allowBypass, "allow-dangerously-skip-permissions", false, "offer bypass mode without selecting it (now the default; kept for Claude Code compatibility)")
		fs.Float64Var(&maxCost, "max-budget-usd", 0, "maximum cost of a print-mode task")
		fs.BoolVar(&latest, "continue", false, "continue the most recent conversation; give flags such as --disallowed-tools again, only one in the background keeps its own")
		fs.BoolVar(&latest, "c", false, "continue the most recent conversation")
		fs.BoolVar(&resume, "resume", false, "resume a conversation")
		fs.BoolVar(&resume, "r", false, "resume a conversation")
	}
	fs.BoolVar(&axFlag, "ax-screen-reader", false, "plain, labelled lines of text for a screen reader instead of the full-screen view")
	var cf commonFlags
	addCommon(fs, &cf)
	agent := fs.String("agent", "", "run the conversation as an agent file (or as a server's agent, by id or name); wins over the setting agent")
	model := fs.String("model", "", "model identifier")
	provider := fs.String("provider", "", "model provider")
	workspace := fs.String("workspace", "", "workspace path shown in the header")
	var defMode, defPerm, notifChannel, editorMode string
	var noBypass, noAuto, axSetting, reduceMotion, noLocal bool
	var suggestPrompts, recap bool
	var vimRemaps map[string]string
	var announcements []string
	var ignoredFiles bool
	var suggestFiles *config.StatusLine
	var statusLine config.StatusLine
	var screen *config.Settings
	// The settings files say these; --settings says them again, on top.
	fromSettings := func() {
		defMode, defPerm, noBypass, noAuto = string(core.ModeAutonomous), "auto", false, false
		if cfg := loadedConfig(); cfg != nil && cfg.Mode != "" {
			defMode = cfg.Mode
		}
		st, err := config.LoadSettings()
		if err != nil {
			return
		}
		screen = st
		if st.Theme != "" {
			tui.SetTheme(st.Theme)
		}
		notifChannel = st.PreferredNotifChannel
		noLocal = st.LocalModelDetection != nil && !*st.LocalModelDetection
		axSetting = st.AxScreenReader != nil && *st.AxScreenReader
		suggestPrompts, recap = config.PromptSuggestions(st), config.SessionRecap(st)
		reduceMotion = st.PrefersReducedMotion != nil && *st.PrefersReducedMotion
		if st.StatusLine != nil && (st.StatusLine.Type == "" || st.StatusLine.Type == "command") {
			statusLine = *st.StatusLine
		}
		suggestFiles = st.FileSuggestion
		announcements, ignoredFiles = st.CompanyAnnouncements, st.RespectGitignore != nil && !*st.RespectGitignore
		editorMode, vimRemaps = st.EditorMode, st.VimInsertModeRemaps
		if st.Permissions != nil {
			// permissions.defaultMode and disableBypassPermissionsMode, as Claude Code.
			if m, ok := core.ParsePermissionMode(st.Permissions.DefaultMode); ok && m != "" {
				defPerm = string(m)
			}
			noBypass = st.Permissions.DisableBypassPermissionsMode == "disable"
			noAuto = st.Permissions.DisableAutoMode == "disable"
		}
	}
	fromSettings()
	mode := fs.String("mode", defMode, "initial autonomy mode: guided|adaptive|autonomous")
	permMode := fs.String("permission-mode", defPerm, "initial permission mode: auto|manual (or default)|acceptEdits|plan|dontAsk|bypassPermissions")
	skipPerms := fs.Bool("dangerously-skip-permissions", false, "start in bypass-permissions mode and allow it in the shift+tab cycle: nothing asks before running, except what an ask rule names and removing the home folder, the disk or the working folder")

	var prompt, resumeID string
	if command != "agents" && command != "attach" {
		args, prompt, resumeID = conversationArgs(fs, joinWorktreeValue(args))
	}
	code, ok, rest := parseFlags(fs, args, stderr)
	if !ok {
		return code
	}
	if command == "attach" {
		if len(rest) != 1 || strings.TrimSpace(rest[0]) == "" {
			return usageError(stderr, "usage: onlybash attach <id|name>")
		}
		resume = true
		resumeID = rest[0]
	} else if (latest && resume) || len(rest) > 0 {
		return usageError(stderr, "chat: unexpected arguments: %v", rest)
	}
	var pr *pullrequest.Ref
	if fromPR != "" {
		ref, ok := pullrequest.Parse(fromPR)
		switch {
		case !ok:
			return usageError(stderr, "--from-pr takes the number or the address of a pull request, not %q", fromPR)
		case latest || resume:
			return usageError(stderr, "--from-pr chooses the conversation: use it without --resume and --continue")
		case printResult:
			return usageError(stderr, "--from-pr opens a list to choose from: it cannot be used with --print")
		}
		pr, resume = &ref, true
	}
	if background && printResult {
		return fail(stderr, errs.Errorf("--bg and --print conflict: pass the task as a positional prompt"))
	}
	goalStart, gerr := goalFlags.start(prompt)
	if gerr != nil {
		return usageError(stderr, "%v", gerr)
	}
	fmt.Fprint(stderr, goalFlags.notice)
	if command == "root" && !cf.json && !background {
		out, ok := termtext.File(stdout)
		printResult = printResult || !ok || !terminalFile(out)
	}
	if given.initOnly {
		if background || goalFlags.set() || prompt != "" || resume || latest {
			return usageError(stderr, "--init-only starts no conversation: use it without a prompt, --bg, --goal-max, --resume and --continue")
		}
		printResult, prompt = true, "Setup"
	}
	var problem error
	if systemPrompt, problem = withFile("system-prompt", systemPromptFile, systemPrompt); problem != nil {
		return fail(stderr, problem)
	}
	if appendSystemPrompt, problem = withFile("append-system-prompt", appendSystemPromptFile, appendSystemPrompt); problem != nil {
		return fail(stderr, problem)
	}
	if given.safe = given.safe || !background && envvar.Truthy(envvar.SafeMode); given.safe {
		statusLine = managedStatusLine()
		suggestFiles = config.ManagedOnly().FileSuggestion
	}
	if given.restricted = given.restricted || envvar.Truthy(envvar.Restricted); given.restricted {
		if given.safe || len(pluginDirs)+len(pluginURLs) > 0 {
			return usageError(stderr, "--restricted works with none of --safe-mode, --plugin-dir and --plugin-url")
		}
		bare, strictMCP, settingSources, statusLine = true, true, ",", managedStatusLine()
		suggestFiles = config.ManagedOnly().FileSuggestion
	}
	if problem = given.check(printResult, outputFormat); problem != nil {
		return fail(stderr, problem)
	}
	if len(channels) > 0 && (printResult || background || given.safe || given.restricted) {
		return fail(stderr, errors.New("--channels needs a conversation in this terminal, without -p, --bg, --safe-mode and --restricted"))
	}
	if !printResult && !background && !cf.json && screen != nil {
		i18n.Use(i18n.Choose(screen.InterfaceLanguage, os.Getenv)) // for the warnings on the screen
		defer i18n.Use("en")
	}
	agents, agentNotes, problem := agentsFlag(agentsArg, printResult)
	if problem != nil {
		return fail(stderr, problem)
	}
	agentNotes = append(agentNotes, toolNote(toolsFlag.metadata())...)
	if given.safe {
		agentNotes = append(agentNotes, i18n.Look(safeModeNote))
	}
	if given.restricted && !printResult {
		agentNotes = append(agentNotes, i18n.Look(restrictedNote))
	}
	if printResult || background {
		for _, n := range agentNotes {
			say(stderr, "⚠ %s\n", n)
		}
	}
	switch outputFormat {
	case "text", "json", "stream-json":
	default:
		return usageError(stderr, "--output-format must be text, json or stream-json")
	}
	if outputFormat != "text" && !printResult {
		return usageError(stderr, "--output-format only works with --print")
	}
	if maxTurns < 0 || (maxTurns > 0 && !printResult) {
		return usageError(stderr, "--max-turns requires --print and a positive number")
	}
	if jsonSchema != "" {
		var schema map[string]any
		if !printResult {
			return usageError(stderr, "--json-schema requires --print")
		}
		if err := json.Unmarshal([]byte(jsonSchema), &schema); err != nil || schema["type"] != "object" {
			return usageError(stderr, "--json-schema must be a JSON Schema object with \"type\": \"object\"")
		}
	}
	switch {
	case inputFormat != "text" && inputFormat != "stream-json":
		return usageError(stderr, "--input-format must be text or stream-json")
	case inputFormat == "stream-json" && outputFormat != "stream-json":
		return fail(stderr, errs.Errorf("--input-format=stream-json requires output-format=stream-json"))
	}
	mcpConfig, merr := mergeMCPConfigs(mcpConfigs)
	if merr != nil {
		return fail(stderr, merr)
	}
	switch said := envvar.Get(envvar.EffortLevel); strings.ToLower(said) {
	case "", "auto", "unset":
	default:
		if _, problem := readEffort(said); problem != "" {
			return usageError(stderr, "%s is %q: %s, or auto to send no level", envvar.EffortLevel, said, problem)
		}
	}
	var ultracode *bool
	if effort == "ultracode" {
		on := true
		effort, ultracode = "xhigh", &on
	}
	if effort != "" {
		level, problem := readEffort(effort)
		if problem != "" {
			return usageError(stderr, "--effort %q: %s, or ultracode", effort, problem)
		}
		effort = level
	}
	if partialMessages && (!printResult || outputFormat != "stream-json") {
		return fail(stderr, errs.Errorf("--include-partial-messages requires --print and --output-format=stream-json"))
	}
	if suggestions && (!printResult || outputFormat != "stream-json") {
		return fail(stderr, errs.Errorf("--prompt-suggestions requires --print and --output-format=stream-json"))
	}
	if replayUser && (inputFormat != "stream-json" || outputFormat != "stream-json") {
		return fail(stderr, errs.Errorf("--replay-user-messages requires both --input-format=stream-json and --output-format=stream-json"))
	}
	if outputFormat == "stream-json" && !verbose {
		return fail(stderr, errs.Errorf("when using --print, --output-format=stream-json requires --verbose"))
	}
	fail := fail
	if printResult && outputFormat != "text" { // the flags are right: from here on a program reads why
		fail = func(stderr io.Writer, err error) int { return failJSON(stdout, stderr, err) }
	}
	if fs.Lookup("max-budget-usd") != nil {
		provided := false
		fs.Visit(func(f *flag.Flag) {
			if f.Name == "max-budget-usd" {
				provided = true
			}
		})
		if provided && (!printResult || !(maxCost > 0) || math.IsInf(maxCost, 0)) {
			return usageError(stderr, "--max-budget-usd requires print mode and a positive finite amount")
		}
	}
	piped, noPrompt := false, false
	argument := prompt // what follows is data, whose @ mentions nothing
	if (printResult || background) && inputFormat != "stream-json" && !given.initOnly {
		if !terminalFile(os.Stdin) {
			data, waited, err := readPipedStdin(os.Stdin, stdinWait)
			if err != nil {
				return fail(stderr, err)
			}
			if waited {
				fmt.Fprintf(stderr, "Warning: no stdin data received in %ds, proceeding without it. If piping from a slow command, redirect stdin explicitly: < /dev/null to skip, or wait longer.\n", int(stdinWait/time.Second))
			}
			if len(data) > 0 {
				if prompt != "" {
					prompt += "\n"
				}
				prompt += string(data)
				piped = true
			}
		}
		noPrompt = printResult && strings.TrimSpace(prompt) == "" && !goalFlags.set() // a goal carries its own
	}
	debugLog := ""
	if visiting && debugFile == "" {
		debugFile = mv.from.DebugLog
	}
	if debugFlag.set || debugFile != "" {
		debugSpec = debugFlag.name
		path, closeLog, err := openDebugLog(debugFile)
		if err != nil {
			return fail(stderr, err)
		}
		defer closeLog()
		debugLog = path
		fmt.Fprintf(stderr, "Debug log: %s\n", path)
	}
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "setting-sources" && strings.TrimSpace(settingSources) == "" {
			settingSources = "," // none of them, as Claude Code; unset is all
		}
	})
	if settingSources != "" {
		for _, s := range strings.Split(settingSources, ",") {
			switch strings.TrimSpace(s) {
			case "user", "project", "local", "":
			default:
				return fail(stderr, errs.Errorf("error processing --setting-sources: invalid setting source: %s. Valid options are: user, project, local", strings.TrimSpace(s)))
			}
		}
	}
	var flagSettings *config.Settings
	flagTask := ""
	if settingsArg != "" || autocompact != "" {
		extra := &config.Settings{}
		var err error
		if settingsArg != "" {
			settingsArg = config.SettingsText(settingsArg)
			if extra, err = config.ParseSettingsArg(settingsArg); err != nil {
				return fail(stderr, err)
			}
		}
		if autocompact != "" {
			if err := autoCompactFlag(autocompact, extra); err != nil {
				return usageError(stderr, "%v", err)
			}
		}
		if err := config.FlagProblem(extra); err != nil {
			return fail(stderr, err)
		}
		if flagTask, err = extra.TaskFlag(); err != nil {
			return fail(stderr, err)
		}
		if keys := config.PersonalKeys(flagTask); len(keys) > 0 && os.Getenv(sandbox.InCommand) != "" {
			return fail(stderr, errs.Errorf("--settings: %s count only when you start OnlyBash yourself, not in a command that it runs", strings.Join(keys, " and ")))
		}
		config.UseFlag(extra)
		for _, line := range hooks.FlagProblems() {
			fmt.Fprintln(stderr, "warning: --settings:", line)
		}
		defer config.UseFlag(nil)
		flagSettings = extra
		// Flags win over --settings, as in Claude Code.
		explicit := map[string]bool{}
		fs.Visit(func(f *flag.Flag) { explicit[f.Name] = true })
		fromSettings()
		if !explicit["mode"] {
			*mode = defMode
		}
		if !explicit["model"] && extra.Model != "" {
			*model = extra.Model
		}
		if !explicit["provider"] && extra.Provider != "" {
			*provider = extra.Provider
		}
		if !explicit["permission-mode"] {
			*permMode = defPerm
		}
		if mcpConfig, err = flagServers(mcpConfig, extra.MCPServers, strictMCP); err != nil {
			return fail(stderr, err)
		}
		if p := extra.Permissions; p != nil {
			if _, ok := core.ParsePermissionMode(p.DefaultMode); !ok {
				return fail(stderr, errs.Errorf("invalid --settings: permissions.defaultMode %q is not a permission mode", p.DefaultMode))
			}
			home, _ := os.UserHomeDir()
			for _, d := range p.AdditionalDirectories {
				if rest, ok := strings.CutPrefix(d, "~/"); ok && home != "" {
					d = filepath.Join(home, rest)
				}
				if err := addDirs.Set(d); err != nil {
					return fail(stderr, errs.Errorf("--settings additionalDirectories: %w", err))
				}
			}
		}
	}
	if len(pluginURLs) > 0 {
		if cf.server != "" || given.safe {
			return usageError(stderr, "%s: --plugin-url works with neither --server nor --safe-mode", command)
		}
		ctx, stop := signalContext()
		more, ok := fetchPlugins(ctx, pluginURLs, printResult || cf.json, stdout, stderr)
		stop()
		if !ok {
			return exitError
		}
		pluginDirs = append(pluginDirs, more...)
	}
	if noPrompt {
		dir, _ := os.Getwd()
		if !bare && !given.safe && cf.server == "" && hookMayBegin(dir, settingSources, pluginDirs, flagSettings) {
			prompt = "Do what the SessionStart hook says." // the hook's message replaces it
		} else if !resume && !latest { // else resumedCall looks
			return fail(stderr, errs.Errorf("input must be provided either through stdin or as a prompt argument when using --print"))
		}
	}

	autonomy, err := core.ParseAutonomyMode(*mode)
	if err != nil {
		return usageError(stderr, "chat: %v", err)
	}
	perm, valid := core.ParsePermissionMode(*permMode)
	if !valid {
		return usageError(stderr, "chat: --permission-mode must be auto, manual, acceptEdits, plan, dontAsk or bypassPermissions")
	}
	if *skipPerms {
		perm = core.PermBypass
	}
	if mv.from != nil {
		perm = mv.from.Permission
		if noBypass && perm == core.PermBypass {
			perm = core.PermManual // these settings do not offer it
		}
	}
	if given.restricted {
		if perm, err = restrictedMode(perm, *skipPerms || flagVisited(fs, "permission-mode"), flagSettings); err != nil {
			return fail(stderr, err)
		}
		noBypass = true
	}
	if noBypass && perm == core.PermBypass {
		return usageError(stderr, "chat: bypassPermissions is disabled by the settings (permissions.disableBypassPermissionsMode)")
	}
	if noBypass {
		*skipPerms = false
	}
	if noAuto && perm == core.PermAuto {
		perm = core.PermManual // what the server makes of it
	}

	ctx, cancel := signalContext()
	if printResult {
		cancel()
		ctx, cancel = printContext()
	}
	defer cancel()
	// Zero setup: with no server named, the TUI uses the per-user daemon
	// (started on demand), so every `onlybash` of this user shares it.
	warning := ""
	if cf.server == "" && command != "attach" && !(command == "agents" && cf.json) {
		cfg, err := config.Load()
		if err != nil {
			return fail(stderr, errs.Errorf("%w (`onlybash config check` shows every problem in the settings files)", err))
		}
		if cfg.NothingSetUp() && cfg.Model == "" && *model+*provider+*agent == "" && !latest && !resume && command != "agents" {
			// No turn could run: say what to do, and start no daemon that
			// would not know the key the person sets next.
			problem := cfg.ProviderProblem(cfg.Provider)
			if printResult && outputFormat != "text" {
				// A script reads it where Claude Code says that a login is missing.
				if err := tui.PrintNotStarted(stdout, problem); err != nil {
					return fail(stderr, err)
				}
				return exitError
			}
			if f, ok := termtext.File(stdout); printResult || cf.json || !ok || !onTerminal(stdout) || !terminalFile(os.Stdin) || !canAskOnScreen(f) {
				return fail(stderr, errors.New(problem))
			} else if code, done := firstSignIn(cfg, os.Stdin, f, stdout, stderr); code < 0 {
				return fail(stderr, errors.New(problem))
			} else if !done {
				return code
			}
			if cfg, err = config.Load(); err != nil {
				return fail(stderr, err)
			}
		}
		if !cfg.Configured(cfg.Provider) {
			// A warning, not a blocker: the TUI may still be used to pick
			// another provider with /model, and the daemon serves every
			// other endpoint. The error is what a turn reports if the
			// provider stays unusable.
			warning = providerNotReadyWarning(cfg)
		}
	}
	if soon := loginNotice(); soon != "" && cf.server == "" && !cf.json {
		if printResult {
			// The answer comes first where a person reads both together.
			if !onTerminal(stderr) {
				fmt.Fprintln(stderr, "onlybash:", soon)
			} else if firstToday("login-notice") {
				defer fmt.Fprintln(stderr, "\nonlybash:", soon)
			}
		} else {
			warning = strings.TrimPrefix(warning+"\n\n⚠ "+soon, "\n\n⚠ ")
		}
	}
	if !printResult {
		for _, n := range agentNotes {
			warning = strings.TrimPrefix(warning+"\n\n⚠ "+n, "\n\n⚠ ")
		}
		// What runCLI printed is behind the TUI's screen.
		for _, d := range config.DroppedSettings() {
			if d.Refused() {
				continue // the person said no: it was said once
			}
			if warning != "" {
				warning += "\n\n⚠ "
			}
			warning += i18n.Whole(d.StringIn)
		}
	}
	state := filepath.Join(config.Home(), "daemon")
	before := store.ReadRebuilt(state)
	c := newAPIClient(cf)
	if !printResult && cf.server == "" {
		more := append(networkWarnings(), shellWarning()...)
		if text := rebuiltSince(state, before); text != "" {
			more = append(more, text)
		}
		if dir, err := os.Getwd(); err == nil && !given.safe && !bare {
			if text := tui.NotesOverLimit(dir); text != "" {
				more = append(more, text)
			}
		}
		for _, m := range more {
			warning = strings.TrimPrefix(warning+"\n\n⚠ "+m, "\n\n⚠ ")
		}
	}

	if flagTask != "" || agents != "" || given.restricted {
		info, err := c.RuntimeInfo(ctx)
		if err != nil {
			return fail(stderr, err)
		}
		option := ""
		switch {
		case flagTask != "" && !slices.Contains(info.Capabilities, api.CapabilitySettings):
			if option = "--settings"; settingsArg == "" {
				option = "--autocompact"
			}
		case agents != "" && !slices.Contains(info.Capabilities, api.CapabilityAgents):
			option = "--agents"
		case given.restricted && !slices.Contains(info.Capabilities, api.CapabilityRestricted):
			option = "--restricted"
		}
		if option != "" {
			return fail(stderr, errors.New(option+" needs a newer OnlyBash server than the one that is running: upgrade it, or restart it with: onlybash restart"))
		}
	}

	ws := *workspace
	if ws == "" {
		ws, _ = os.Getwd()
	}
	var inWorktree *tui.StatusWorktree
	var ownTree *quitTree // the one of --worktree
	var env map[string]string
	if flagSettings != nil {
		env = flagSettings.Env
	}
	sources := sourceNames(settingSources) // checked above
	loadHooks := func(dir string) *hooks.Runner { return worktreeHooks(hooks.Load(dir, sources, flagSettings), dir, env) }
	var entered *core.SessionWorktree // by the conversation that is resumed
	hooked := false                   // a hook made the worktree, so it can be any folder
	ofPR := false                     // it has a pull request, which has its own trust
	if worktree.set {
		var path, note string
		var base, pr string
		if pr, base, ofPR, err = pullRequestBase(ctx, ws, worktree.name); err != nil {
			return fail(stderr, err)
		}
		if ofPR {
			worktree.name = pr
		} else if path, hooked, note, err = hookedWorktree(ctx, ws, worktree.name, hooks.Load(ws, sources, flagSettings), env); err != nil {
			return fail(stderr, err)
		}
		ownTree = &quitTree{path: path, main: ws, hooked: true}
		if note != "" {
			say(stderr, "⚠ %s\n", note)
		}
		if !hooked {
			t, err := createWorktree(ctx, ws, worktree.name, base, !ofPR && config.Worktrees(ws, flagSettings).BaseRef != config.WorktreeHead)
			if err != nil {
				return fail(stderr, err)
			}
			path = t.Path
			ownTree = &quitTree{path: path, main: t.Repo, base: t.Base, branch: "worktree-" + filepath.Base(path)}
			if base != "" && t.Base == "" {
				say(stderr, "⚠ The branch %s was there already, so the worktree has that and not the newest commit of the pull request.\n", t.Branch)
			}
			for _, n := range t.Notes {
				say(stderr, "⚠ %s\n", termtext.Printable(n))
			}
		}
		name := filepath.Base(path)
		inWorktree = &tui.StatusWorktree{Name: name, Path: path, Branch: "worktree-" + name, OriginalCwd: ws}
		if hooked {
			inWorktree.Branch = branchOf(ctx, path)
		}
		inWorktree.OriginalBranch = branchOf(ctx, ws)
		if err := os.Chdir(path); err != nil {
			return fail(stderr, err)
		}
		ws = path
	}
	if wd, err := os.Getwd(); err == nil && (hooked || ofPR || pin.Resolved(wd) != pin.Resolved(ws)) {
		// The permissions and MCP servers are this folder's.
		if background || !printResult && !cf.json && onTerminal(stdout) {
			ok, done := askAbout(ws, background, stdout, stderr)
			defer done()
			if !ok {
				return exitError
			}
		}
		if d, ok := config.UntrustedSettings(ws); ok {
			say(stderr, "⚠ %s\n", d)
			if !printResult {
				warning = strings.TrimPrefix(warning+"\n\n⚠ "+i18n.Whole(d.StringIn), "\n\n⚠ ")
			}
		}
	}

	if cwd != "" {
		cwd, err = filepath.Abs(cwd)
		if err != nil {
			return fail(stderr, err)
		}
	}
	if command == "agents" && cf.json {
		return printAgents(ctx, c, cwd, all, stdout, stderr)
	}
	if all {
		return usageError(stderr, "%s --all requires --json", command)
	}
	var sessionID, activeTask, attachedName, attachedHost string
	titleAuto := false // attachedName is not a name the person gave
	resumedBackground := false
	var entries []map[string]any
	earlier := 0 // entries before the fetched ones (PRD-049)
	var attached *attachment
	connected := func() {}
	moved := func(e *tui.MovedError) []string {
		return movedArgs(fs, e, movedFlags{startDir: startDir, settings: settingsArg, mcpConfig: mcpConfig, agents: agents,
			systemPrompt: systemPrompt, appendSystemPrompt: appendSystemPrompt, pluginDirs: pluginDirs})
	}
	// startOptions are the flags of this start; goOnWith changes them.
	startOptions := func() *tui.Options {
		return &tui.Options{Settings: flagTask, SettingSources: settingSources, Bare: bare, RequireHooks: requireHooks, AllowedTools: allowedTools,
			DisallowedTools: disallowedTools, Tools: toolsFlag.metadata(), DisableSlashCommands: noSlash, MCPConfig: mcpConfig, StrictMCPConfig: strictMCP,
			AddDirs: addDirs, PluginDirs: pluginDirs, FallbackModel: fallbackModel, SystemPrompt: systemPrompt, AppendSystemPrompt: appendSystemPrompt,
			Agents: agents, SafeMode: given.safe, Restricted: given.restricted}
	}
	var own *tui.OwnFlags
	var limits map[string]string
	goOnWith := func(o *tui.Options, kept map[string]string) error {
		o.SetFlags(kept)
		if o.Settings != flagTask {
			extra, err := config.ParseTaskFlag(o.Settings, false)
			if err != nil {
				return err
			}
			config.UseFlag(extra)
			flagTask, settingsArg, flagSettings, env = o.Settings, o.Settings, extra, nil
			if extra != nil {
				env = extra.Env
			}
			fromSettings()
		}
		settingSources, bare, requireHooks, allowedTools, disallowedTools = o.SettingSources, o.Bare, o.RequireHooks, o.AllowedTools, o.DisallowedTools
		toolsFlag, noSlash, mcpConfig, strictMCP = optionalString{set: o.Tools != "", value: o.Tools}, o.DisableSlashCommands, o.MCPConfig, o.StrictMCPConfig
		addDirs, pluginDirs, fallbackModel = o.AddDirs, o.PluginDirs, o.FallbackModel
		systemPrompt, appendSystemPrompt, agents = o.SystemPrompt, o.AppendSystemPrompt, o.Agents
		given.safe, given.restricted = o.SafeMode, o.Restricted
		sources = sourceNames(settingSources)
		if given.safe || given.restricted {
			statusLine, suggestFiles = managedStatusLine(), config.ManagedOnly().FileSuggestion
		}
		if noBypass = noBypass || given.restricted; noBypass {
			if *skipPerms = false; perm == core.PermBypass {
				perm = core.PermManual
			}
		}
		limits = kept
		return nil
	}
	if latest || resume {
		var selected, session *core.Session
		var ag *core.Agent // of session
		var selector []string
		if command == "attach" {
			if out, ok := termtext.File(stdout); ok && !cf.json && terminalFile(out) {
				connected = sayConnecting(out, resumeID)
				defer connected()
			}
			if pc, host, ref, ok := remoteTarget(ctx, c, resumeID); ok {
				// <host>:<name|id>: the TUI talks to that host through
				// the daemon's proxy, which adds the host's token.
				c, resumeID = pc, ref
				attachedHost = host
			}
			var resolveErr error
			session, ag, resolveErr = resolveWithAgent(ctx, c, resumeID)
			if resolveErr != nil {
				connected()
				if ctx.Err() != nil {
					resolveErr = errs.Errorf("cancelled")
				}
				return fail(stderr, resolveErr)
			}
			resumeID = session.ID
			attachedName = session.Title
			if attachedHost != "" {
				attachedName, titleAuto = attachedHost+":"+firstNonEmptyStr(session.Title, session.ID), true
			}
			if session.Workspace != "" {
				ws = session.Workspace
			}
			out, ok := termtext.File(stdout)
			if cf.json {
				return usageError(stderr, "attach has no JSON output")
			}
			if !ok || !terminalFile(out) {
				fmt.Fprintln(stdout, attachmentLabel(resumeID, attachedName))
				return exitOK
			}
		}
		if resumeID != "" {
			selector = []string{resumeID}
		}
		if command == "attach" {
			attached, err = readAttachment(ctx, c, session, ag)
			if err == nil {
				selected, entries, earlier = session, attached.entries, attached.earlier
			}
		} else {
			selected, entries, earlier, err = pickConversation(ctx, c, ws, latest, printResult, selector, pr, stdout)
		}
		if errors.As(err, &mv.next) && background { // its task runs in its own folder in any case
			selector, mv.next = []string{mv.next.SessionID}, nil
			selected, entries, earlier, err = pickConversation(ctx, c, ws, latest, printResult, selector, pr, stdout)
		}
		if errors.As(err, &mv.next) { // it opens in its own folder
			ok, done := askAbout(mv.next.Dir, background, stdout, stderr)
			if !ok {
				mv.next = nil
				return exitError
			}
			mv.next.Done, mv.next.Permission, mv.next.Effort = done, perm, effort
			mv.next.AddDirs, mv.next.AllowedTools, mv.next.Denied = addDirs, allowedTools, disallowedTools
			mv.next.Prompt, mv.args = argument, nil
			if forkSession {
				mv.args = append(mv.args, "--fork-session")
			}
			fs.Visit(func(f *flag.Flag) { // given for this conversation, unlike with /cd
				if slices.Contains([]string{"permission-mode", "dangerously-skip-permissions", "name", "n"}, f.Name) {
					mv.args = append(mv.args, "--"+f.Name+"="+f.Value.String())
				}
			})
			mv.args = append(mv.args, moved(mv.next)...)
			return exitOK
		}
		if err != nil {
			return fail(stderr, err)
		}
		if selected == nil {
			return exitOK
		}
		if noPrompt {
			if prompt, err = resumedCall(entries, prompt); err != nil {
				return fail(stderr, err)
			}
		}
		sessionID, *agent = selected.ID, selected.AgentID
		// -c / --resume on a background session attaches to it, exactly as
		// `onlybash attach` does: ctrl+z (or ctrl+c twice) detaches and the
		// session keeps running in the daemon.
		resumedBackground = selected.Background && command != "attach" && !background
		if resumedBackground && attachedName == "" {
			attachedName = selected.Title
		}
		if background {
			if name == "" {
				name = selected.Title
			}
			if selected.Workspace != "" {
				ws = selected.Workspace
				ok, done := askAbout(ws, true, stdout, stderr)
				defer done()
				if !ok {
					return exitError
				}
			}
		}
		var tasks []*core.Task
		if attached != nil {
			tasks = attached.tasks
		} else if tasks, err = c.ListTasks(ctx, map[string]string{"session_id": sessionID}); err != nil {
			return fail(stderr, err)
		}
		if command == "attach" || background {
			ws = firstNonEmptyStr(sessionDir(&core.Session{}, tasks), ws)
		}
		if command == "attach" && !elsewhere(cf, c) {
			// It works in its own folder: what applies there is read there.
			if fi, err := os.Stat(ws); err != nil || !fi.IsDir() {
				warning = strings.TrimPrefix(warning+"\n\n⚠ "+i18n.F("The folder of this session is not there any more: %s", termtext.Printable(ws)), "\n\n⚠ ")
			} else if pin.Resolved(ws) != pin.Resolved(startDir) && (mv.from == nil || pin.Resolved(mv.from.Dir) != pin.Resolved(ws)) {
				connected()
				ok, done := askAbout(ws, false, stdout, stderr)
				if !ok {
					return exitError
				}
				mv.next = &tui.MovedError{Dir: ws, Done: done, Attach: true}
				// --server first: not what the other folder's settings say.
				mv.command, mv.args = command, slices.Concat([]string{"--server="}, args[:len(args)-len(rest)], []string{attachTo(attachedHost, sessionID)})
				if visiting { // the folder was not known when it was opened
					next := *mv.from
					next.Dir, next.Done, mv.next = ws, done, &next
				}
				return exitOK
			}
			if effort == "" {
				level, ultra := server.KeptEffort(selected, tasks)
				if effort = level; ultra {
					ultracode = &ultra
				}
			}
		}
		for _, t := range tasks {
			if t.ParentTaskID == "" && !t.State.Terminal() {
				activeTask = t.ID
			}
		}
		// As in Claude Code, a conversation in the background keeps its flags; an
		// ordinary one, and a run with -p, has those that it is given.
		back := mv.from != nil && !mv.from.Resumed && command != "attach"
		if !printResult && (command == "attach" || background || selected.HasFlags() || back && mv.from.Attached) {
			kept, err := keptFlags(selected, tasks, elsewhere(cf, c))
			if err != nil {
				return fail(stderr, err)
			}
			o := startOptions()
			given := o.Flags()
			own = &tui.OwnFlags{Flags: given, Settings: config.FlagInUse(), AllowBypass: !noBypass, NoAuto: noAuto}
			if back {
				delete(kept, "allowed_tools") // the client before this one had them
				delete(kept, "add_dirs")
			}
			narrow := false
			if visiting {
				// What the terminal was started with that takes something away
				// holds for the prompts from here; nothing else of it goes along.
				given = mv.from.Own.Flags
				allow := !noBypass && !mv.from.Own.RefusesMode(core.PermBypass)
				own = &tui.OwnFlags{Flags: given, Settings: mv.from.Own.Settings, AllowBypass: allow, NoAuto: noAuto || mv.from.Own.RefusesMode(core.PermAuto)}
				kept, err = narrowed(kept, given)
			} else if mv.from != nil && mv.from.Resumed { // its flags were for another conversation
				kept, err = narrowed(kept, given)
			} else {
				if back && mv.from.Visits != nil && mv.from.Own != nil { // /cd in a session opened here
					n, _ := narrowed(kept, mv.from.Own.Flags)
					narrow = n[core.MetaNarrowed] != ""
				}
				if kept = withKept(fs, given, kept); narrow {
					kept[core.MetaNarrowed] = "true"
				}
			}
			if err == nil {
				err = goOnWith(o, kept)
			}
			if err != nil {
				return fail(stderr, err)
			}
			if visiting {
				if note := tui.VisitNote(kept, mv.from, sessionID); note != "" {
					warning = strings.TrimPrefix(warning+"\n\n⚠ "+note, "\n\n⚠ ")
				}
			} else if back && mv.from.Visits != nil && mv.from.Own != nil {
				own = mv.from.Own
			} else if note := tui.KeptNote(kept, given); note == "" {
				if own = nil; back {
					own = mv.from.Own
				}
			} else if background {
				say(stderr, "%s\n", note)
			} else {
				warning = strings.TrimPrefix(warning+"\n\n⚠ "+note, "\n\n⚠ ")
			}
		}
		if !background && activeTask != "" && (cf.json || printResult) {
			return fail(stderr, errs.Errorf("session %s is still working. Wait for it, stop it with onlybash stop %s, or go on in a copy with --fork-session", sessionID, sessionID))
		}
	}
	mainAgent := ""
	switch {
	case sessionID != "" && flagVisited(fs, "agent"):
		say(stderr, "⚠ --agent is not used: a conversation keeps the agent it began with.\n")
	case sessionID == "" && command != "agents":
		run := startAs{c: c, dir: ws, flag: flagSettings, remote: cf.server != "", server: *agent, set: flagVisited(fs, "agent"), mode: perm, model: *model, provider: *provider, sources: sources}
		if bare || given.safe { // only the managed settings and --settings
			run.sources = []string{"none"}
		}
		run.metadata = tui.TaskMetadata(&tui.Options{Workspace: ws, Agents: agents, SettingSources: settingSources, Settings: flagTask, Bare: bare, SafeMode: given.safe, PluginDirs: pluginDirs, AddDirs: addDirs})
		def, notes, err := run.resolve(ctx)
		if err != nil {
			return fail(stderr, err)
		}
		if def != nil {
			mainAgent, *agent = def.Name, ""
			if *model == "" && def.Model != "" {
				*model, *provider = def.Model, firstNonEmptyStr(def.Provider, *provider)
			}
			if effort == "" {
				effort = def.Effort
			}
			if def.PermissionMode != "" && !flagVisited(fs, "permission-mode") && !*skipPerms {
				perm = def.PermissionMode
			}
			if p := def.InitialPrompt; p != "" && inputFormat != "stream-json" {
				prompt = strings.TrimSpace(p + "\n\n" + prompt)
				argument = strings.TrimSpace(p + "\n\n" + argument)
			}
			notes = append(notes, def.Warnings...)
		}
		for _, n := range notes {
			if n = termtext.Printable(n); printResult || background {
				say(stderr, "⚠ %s\n", n)
			} else {
				warning = strings.TrimPrefix(warning+"\n\n⚠ "+n, "\n\n⚠ ")
			}
		}
	}
	agentID := ""
	if attached != nil {
		agentID = attached.agent.ID
	} else if agentID, err = ensureAgent(ctx, c, *agent, *model, *provider, string(autonomy)); err != nil {
		return fail(stderr, err)
	}
	effectiveModel := *model
	if effectiveModel == "" {
		effectiveModel = defaultModel()
	}
	effectiveProvider := firstNonEmptyStr(*provider, defaultProvider())
	// The server may have chosen the model (e.g. the first one a ChatGPT
	// plan offers); show what the agent actually runs.
	execution := core.DefaultExecutionConfig()
	getAgent := func() (*core.Agent, error) {
		if attached != nil {
			return attached.agent, nil
		}
		return c.GetAgent(ctx, agentID)
	}
	if ag, err := getAgent(); err == nil {
		execution = ag.Execution
		if command == "attach" && attachedName == "" {
			attachedName, titleAuto = ag.Name, true
		}
		effectiveModel = firstNonEmptyStr(ag.Model, effectiveModel)
		effectiveProvider = firstNonEmptyStr(ag.Provider, effectiveProvider)
	} else if background {
		return fail(stderr, err)
	}
	// A resumed or attached session keeps its own /model choice, which may
	// differ from its agent's and the launch defaults.
	if sessionID != "" {
		getSession := func() (*core.Session, error) {
			if attached != nil {
				return attached.session, nil
			}
			return c.GetSession(ctx, sessionID)
		}
		if sess, err := getSession(); err == nil {
			if !forkSession {
				entered = sess.Worktree
			}
			mainAgent = sess.MainAgent
			if sess.Title != "" && attachedHost == "" && !forkSession {
				attachedName, titleAuto = sess.Title, sess.TitleAuto
			}
			effectiveModel = firstNonEmptyStr(sess.Model, effectiveModel)
			effectiveProvider = firstNonEmptyStr(sess.Provider, effectiveProvider)
			if !flagVisited(fs, "permission-mode") && !*skipPerms && (mv.from == nil || mv.from.Resumed || command == "attach") {
				live := command == "attach" || (resumedBackground && !printResult || activeTask != "" && !background) && !forkSession
				picked := mv.from != nil && !mv.from.Named || resume && resumeID != sessionID && (resumeID == "" || !strings.EqualFold(resumeID, sess.Title))
				was, launch := sess.PermissionMode, perm
				perm = resumedMode(was, launch, live, picked || printResult, noBypass)
				if noAuto && perm == core.PermAuto {
					perm = core.PermManual
				}
				note := ""
				switch {
				case was == core.PermBypass && perm != was && !live:
					note = i18n.F("This conversation was in bypassPermissions mode.\n  It continues in %s mode (shift+tab changes it).", perm)
				case was == core.PermManual && sess.PermissionModeAt.IsZero() && launch == core.PermBypass:
					note = i18n.T("An older version ran this conversation last and did not\n  store its permission mode. It continues in manual mode\n  (shift+tab changes it).")
				}
				if note != "" && !printResult {
					warning = strings.TrimPrefix(warning+"\n\n⚠ "+note, "\n\n⚠ ")
				}
			}
			// What starts without this terminal (a message, a schedule) runs
			// in the mode it shows, too.
			if perm != sess.PermissionMode && !printResult && !background && !forkSession {
				if err := c.SetPermissionMode(ctx, sessionID, string(perm)); err != nil {
					return fail(stderr, errs.Errorf("set permission mode: %w", err))
				}
			}
		}
	}

	if newSessionID != "" {
		if !uuidPattern.MatchString(newSessionID) {
			return fail(stderr, errs.Errorf("invalid session ID. Must be a valid UUID"))
		}
		if latest || resume || command == "attach" || name != "" || background {
			return usageError(stderr, "--session-id starts a new conversation: it cannot be used with --continue, --resume, attach, --name or --bg")
		}
		if _, err := c.GetSession(ctx, newSessionID); err == nil {
			return fail(stderr, errs.Errorf("session ID %s is already in use. To go on with that conversation: onlybash --resume %s", newSessionID, newSessionID))
		}
		sessionID = newSessionID
	}
	// How the conversation starts, for the SessionStart hooks.
	startSource := ""
	if sessionID != "" && newSessionID == "" && command != "attach" {
		if startSource = "resume"; forkSession {
			startSource = "fork"
		}
	}
	// --no-session-persistence deletes the run's session: a conversation that
	// was there before is copied, and only the copy goes.
	copied := printResult && noPersistence && sessionID != "" && newSessionID == ""
	if (forkSession || copied) && sessionID != "" && command != "attach" {
		created, err := c.CreateProjectSession(ctx, agentID, ws)
		if err != nil {
			return fail(stderr, err)
		}
		if copied {
			resumedBackground = false // the copy is not in the background
			defer func() {
				// The daemon deletes the copy after its run; without a run
				// (an error before it) nothing else would.
				cctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				if tasks, err := c.ListTasks(cctx, map[string]string{"session_id": created.ID}); err == nil && len(tasks) == 0 {
					_ = c.DeleteSession(cctx, created.ID)
				}
			}()
		}
		if src, err := c.GetSession(ctx, sessionID); err == nil && (src.Model != "" || src.Provider != "") {
			// Its /model choice comes along, as with /branch.
			if err := c.SetSessionModel(ctx, created.ID, src.Model, src.Provider); err != nil {
				return fail(stderr, errs.Errorf("fork %s: %w", sessionID, err))
			}
		}
		if earlier > 0 {
			if entries, err = fullTranscript(ctx, c, sessionID); err != nil {
				return fail(stderr, errs.Errorf("fork %s: %w", sessionID, err))
			}
			earlier = 0
		}
		if len(entries) > 0 {
			if err := c.CopyTranscript(ctx, sessionID, created.ID, entries); err != nil {
				return fail(stderr, errs.Errorf("fork %s: %w", sessionID, err))
			}
		}
		if forkSession && !copied {
			_ = c.MarkBranch(ctx, created.ID, sessionID, perm) // for /subtask before its first turn; an older daemon refuses it
		}
		sessionID, activeTask = created.ID, ""
	}
	saidUnconfined := false
	if command != "agents" {
		from := tui.RuleSources{Dir: ws, Setting: settingSources, Bare: bare, Remote: elsewhere(cf, c), Deny: disallowedTools}
		lines := tui.DeadRuleLines(tui.DeadRules(from))
		if name := config.CacheOffBy(); name != "" && !from.Remote {
			lines = append(lines, i18n.F("Prompt caching is off (%s), so every turn pays for the whole conversation anew. To turn it on, take the variable away and run onlybash restart", name))
		}
		if st, err := config.LoadSettings(); err == nil && !from.Remote && st.Sandbox.On() && st.Sandbox.FailIfUnavailable != nil && st.Executor != "docker" {
			if err := trySandbox(ctx, st); err != nil && !st.Sandbox.MayBeMissing() {
				return fail(stderr, err)
			} else if err != nil && !errors.Is(err, sandbox.ErrMissing) {
				lines = append(lines, "Commands are refused until the sandbox starts. "+err.Error())
			} else if err != nil {
				lines = append(lines, sandbox.Unconfined+sandbox.Reason(err)+". To stop the start instead: sandbox.failIfUnavailable")
				saidUnconfined = true
			}
		}
		for _, l := range lines {
			switch {
			case printResult || background:
				say(stderr, "⚠ %s\n", l)
			case warning != "":
				warning += "\n\n⚠ " + l
			default:
				warning = l
			}
		}
	}
	savedEffort, err := config.LoadEffort(flagSettings)
	if err != nil {
		return fail(stderr, err)
	}
	if name != "" || background {
		originalID := sessionID
		copyActive := background && activeTask != ""
		if sessionID == "" || copyActive {
			if copyActive {
				startSource = "fork"
			}
			created, createErr := c.CreateProjectSession(ctx, agentID, ws)
			if createErr != nil {
				return fail(stderr, createErr)
			}
			sessionID = created.ID
			if copyActive && earlier > 0 {
				full, err := fullTranscript(ctx, c, originalID)
				if err != nil {
					return fail(stderr, errs.Errorf("copy transcript to %s: %w", sessionID, err))
				}
				entries, earlier = full, 0
			}
			if copyActive && len(entries) > 0 {
				if err := c.CopyTranscript(ctx, originalID, sessionID, entries); err != nil {
					return fail(stderr, errs.Errorf("copy transcript to %s: %w", sessionID, err))
				}
			}
		}
		if background {
			if err := c.SetSessionBackground(ctx, sessionID, true, name); err != nil {
				return fail(stderr, errs.Errorf("background session %s: %w", sessionID, err))
			}
		} else if name != "" {
			if err := c.RenameSession(ctx, sessionID, name); err != nil {
				return fail(stderr, errs.Errorf("name session %s: %w", sessionID, err))
			}
			attachedName, titleAuto = name, false
		}
		if background {
			var taskID string
			// What the flags say about the run holds in the background too.
			run := newOptions()
			run.Settings, run.SettingSources, run.Bare, run.RequireHooks = flagTask, settingSources, bare, requireHooks
			run.AllowedTools, run.DisallowedTools, run.Tools = allowedTools, disallowedTools, toolsFlag.metadata()
			run.DisableSlashCommands, run.MCPConfig, run.StrictMCPConfig = noSlash, mcpConfig, strictMCP
			run.AddDirs, run.PluginDirs, run.FallbackModel = addDirs, pluginDirs, fallbackModel
			run.SystemPrompt, run.AppendSystemPrompt, run.Agents = systemPrompt, appendSystemPrompt, agents
			run.MainAgent = mainAgent
			run.SafeMode, run.Restricted = given.safe, given.restricted
			run.SetLimits(limits)
			run.Screen = screen
			run.NoThinking, _ = screen.ThinkingNow()
			md := tui.TaskMetadata(run)
			delete(md, "no_approval_queue") // a person may answer later
			maps.Copy(md, backgroundMetadata(ws))
			if piped {
				md["piped_input"] = "true"
			}
			run.Effort, run.SavedEffort, run.Model = effort, savedEffort, effectiveModel
			run.Ultracode = ultracode
			run.PutEffort(md)
			execution.Mode, execution.PermissionMode = autonomy, perm
			if goalStart != nil {
				// --bg --goal-max: the daemon drives the run (PRD-026).
				if perm != "" {
					if err := c.SetPermissionMode(ctx, sessionID, string(perm)); err != nil {
						return fail(stderr, errs.Errorf("set permission mode: %w", err))
					}
				}
				if tui.Limits(md) { // no prompt has them yet
					if err := c.Opened(ctx, sessionID, md); err != nil {
						return fail(stderr, errs.Errorf("the flags of %s could not be saved: %w", sessionID, err))
					}
				}
				run, err := c.StartWorkflow(ctx, sessionID, startRequest(goalStart, startedFrom(md, startSource)))
				if err != nil {
					return fail(stderr, errs.Errorf("start goal-max on %s: %w", sessionID, err))
				}
				if cf.json {
					_ = emitJSON(stdout, map[string]string{"session_id": sessionID, "workflow_run_id": run.ID})
					return exitOK
				}
				fmt.Fprintf(stdout, "goal-max started in the background · %s · run %s\n  onlybash attach %s    open in this terminal\n  onlybash goal-max show %s\n", sessionID, run.ID, sessionID, run.ID)
				return exitOK
			}
			if prompt != "" {
				if words := tui.ArgumentMentions(argument, ws, addDirs, false); words != "" {
					md[core.MetaFileMentions] = words
				}
				ref, err := c.SubmitTask(ctx, agentID, client.TaskSubmit{SessionID: sessionID, Input: prompt, Execution: &execution, Metadata: startedFrom(md, startSource)}, "")
				if err != nil {
					return fail(stderr, errs.Errorf("submit to %s: %w", sessionID, err))
				}
				taskID = ref.TaskID
			} else if tui.Limits(md) { // no prompt has them yet
				if err := c.Opened(ctx, sessionID, md); err != nil {
					return fail(stderr, errs.Errorf("the flags of %s could not be saved: %w", sessionID, err))
				}
			}
			if cf.json {
				result := map[string]string{"session_id": sessionID}
				if taskID != "" {
					result["task_id"] = taskID
				}
				if name != "" {
					result["name"] = name
				}
				if copyActive {
					result["copied_from"] = originalID
				}
				if err := emitJSON(stdout, result); err != nil {
					return fail(stderr, err)
				}
				return exitOK
			}
			if copyActive {
				fmt.Fprintf(stdout, "Started a copy of the active session %s.\n", originalID)
			}
			fmt.Fprintf(stdout, "backgrounded · %s", sessionID)
			if name != "" {
				fmt.Fprintf(stdout, " · %s", name)
			}
			if prompt == "" {
				fmt.Fprint(stdout, " (idle — send a prompt to start)")
			}
			fmt.Fprintf(stdout, "\n  onlybash attach %s    open in this terminal\n  onlybash agents             list sessions\n", sessionID)
			return exitOK
		}
	}

	if envvar.Truthy(envvar.SkipCriticalRm) && !background {
		notice := i18n.F("%s is set, so in bypass mode the home folder and the disk can be removed without a question.", envvar.SkipCriticalRm)
		switch {
		case printResult:
			fmt.Fprintln(stderr, notice)
		case warning != "":
			warning += "\n\n⚠ " + notice
		default:
			warning = notice
		}
	}
	dataDir := "" // of the server on this computer
	if cfg := loadedConfig(); cfg != nil && !elsewhere(cf, c) {
		dataDir, _ = filepath.Abs(cfg.DataDir)
	}
	opts := tui.Options{
		ResumeTask:           activeTask,
		Attached:             command == "attach" || resumedBackground,
		SessionTitle:         attachedName,
		SessionStart:         startSource,
		TitleAuto:            titleAuto,
		InitialPrompt:        prompt,
		PromptArgument:       argument,
		MentionsOff:          envvar.Truthy(envvar.FileMentions),
		PrintResult:          printResult,
		OutputFormat:         outputFormat,
		Verbose:              verbose,
		InputFormat:          inputFormat,
		SystemPrompt:         systemPrompt,
		AppendSystemPrompt:   appendSystemPrompt,
		Agents:               agents,
		MainAgent:            mainAgent,
		MaxTurns:             maxTurns,
		AllowedTools:         allowedTools,
		FallbackModel:        fallbackModel,
		AddDirs:              addDirs,
		PluginDirs:           pluginDirs,
		Channels:             strings.Join(channels, " "),
		Tools:                toolsFlag.metadata(),
		Effort:               effort,
		Ultracode:            ultracode,
		SavedEffort:          savedEffort,
		DisableSlashCommands: noSlash,
		MCPConfig:            mcpConfig,
		Bare:                 bare,
		RequireHooks:         requireHooks,
		PermissionPromptTool: promptTool,
		SettingSources:       settingSources,
		Settings:             flagTask,
		PipedInput:           piped,
		SkipCriticalRm:       envvar.Truthy(envvar.SkipCriticalRm),
		SkipMountedRm:        envvar.Truthy(envvar.SkipMountedRm),
		Announcements:        announcements,
		FromClaudeCode:       importing.Newcomer(),
		MentionIgnored:       ignoredFiles,
		FileSuggestion:       suggestFiles.Run(),
		StatusLine:           statusLine,
		Screen:               screen,
		Worktree:             inWorktree,
		InWorktree:           entered,
		DataDir:              dataDir,
		NotifChannel:         notifChannel,
		NoLocalModels:        noLocal,
		EditorMode:           editorMode,
		ScreenReader:         screenReader(axFlag, axSetting),
		ReduceMotion:         reduceMotion,
		VimRemaps:            vimRemaps,
		Suggestions:          !printResult && suggestPrompts || suggestions,
		Recap:                !printResult && recap,
		StrictMCPConfig:      strictMCP,
		NoPersistence:        noPersistence && printResult,
		PartialMessages:      partialMessages,
		SaidUnconfined:       saidUnconfined,
		ReplayUserMessages:   replayUser,
		NewSession:           newSessionID != "",
		JSONSchema:           jsonSchema,
		DisallowedTools:      disallowedTools,
		MaxCost:              maxCost,
		Execution:            execution,
		Client:               c,
		AgentHub:             command == "agents",
		HubDirectory:         cwd,
		AgentID:              agentID,
		SessionID:            sessionID,
		History:              entries,
		HistoryEarlier:       earlier,
		Model:                effectiveModel,
		Provider:             effectiveProvider,
		Mode:                 autonomy,
		Workspace:            ws,
		HistoryFile:          tui.HistoryPath(),
		RemoteServer:         elsewhere(cf, c),
		// Bypass is in the shift+tab cycle unless the settings disable it
		// (permissions.disableBypassPermissionsMode).
		Permission:  perm,
		AllowBypass: !noBypass,
		NoAuto:      noAuto,
		Version:     version,
		Warning:     warning,
		Plain:       cf.json, // --json forces the plain renderer for scripting
		Out:         stdout,
		Err:         stderr,
	}
	// The TUI draws to the terminal directly; stdout is the logical sink for
	// the plain fallback.
	if f, ok := termtext.File(stdout); ok {
		opts.Out = f
	}
	mv.fill(&opts)
	opts.Keep = &tui.Keeping{Read: readKept(elsewhere(cf, c)), Own: own}
	opts.Opening = opening(elsewhere(cf, c))
	opts.Verbose = opts.Verbose || visiting && mv.from.Verbose
	opts.SetLimits(limits)
	if screen != nil && !cf.json && mv.from == nil {
		opts.LanguageNote = languageNote(screen.InterfaceLanguage, os.Getenv)
	}
	opts.NoThinking, _ = screen.ThinkingNow()
	opts.DebugLog = debugLog
	opts.OpenDebug = func() (string, error) {
		path, _, err := openDebugLog("") // until the client ends
		return path, err
	}
	given.options(&opts)
	opts.NoPrompt = noPrompt
	opts.TrySandbox = func(ctx context.Context) error {
		st, err := config.LoadSettings()
		if err != nil {
			return err
		}
		if !st.Sandbox.On() {
			st.Sandbox = &config.SandboxSettings{Mode: sandbox.ModeWorkspaceWrite}
		}
		return trySandbox(ctx, st)
	}
	if cf.server == "" {
		// /restart-daemon (PRD-052): restart, then the client rebinds.
		opts.RestartDaemon = func(ctx context.Context) error {
			if err := refuseUnsaved(ctx, "restart", unsavedWait); err != nil {
				return err
			}
			_, err := daemonManager().Restart(ctx, "onlybash")
			return err
		}
		opts.DaemonLog = daemonManager().LogPath()
	}
	if goalStart != nil {
		if printResult {
			// -p --goal-max: no TUI, nobody to ask (PRD-026).
			sid := sessionID
			if sid == "" {
				sess, err := c.CreateProjectSession(ctx, agentID, ws)
				if err != nil {
					return fail(stderr, err)
				}
				sid = sess.ID
			}
			if perm != "" {
				if err := c.SetPermissionMode(ctx, sid, string(perm)); err != nil {
					if opts.NoPersistence && newSessionID == "" {
						forgetGoalFlow(c, sid, "", stderr)
					}
					return fail(stderr, errs.Errorf("set permission mode: %w", err))
				}
			}
			md := tui.TaskMetadata(&opts)
			if md == nil {
				md = map[string]string{}
			}
			md = startedFrom(md, startSource)
			md["goal_flow_headless"] = "true" // nobody to ask (PRD-026)
			delete(md, core.MetaEndUnread)    // the run is followed, not its turns
			return runGoalFlowPrint(ctx, c, sid, newSessionID == "", startRequest(goalStart, md), outputFormat, verbose, stdout, stderr)
		}
		opts.GoalFlow = goalStart
	}
	if !printResult && !opts.AgentHub && terminalFile(os.Stdout) {
		opts.UpdatedFrom, opts.JustUpdated = noteVersion(version)
	}
	connected()
	mv.started()
	if !printResult && !background && !opts.AgentHub {
		opts.Quit = func(end tui.Quit) {
			said := false
			if in := end.Worktree; in != nil && in.Made && !opts.RemoteServer {
				q := &quitTree{path: in.Path, main: firstNonEmptyStr(in.Repo, in.From), base: in.Base, branch: "worktree-" + filepath.Base(in.Path), hooked: in.Hooked}
				said = q.leave(ctx, c, end, loadHooks, os.Stdin, stdout)
			}
			if ownTree != nil {
				said = ownTree.leave(ctx, c, end, loadHooks, os.Stdin, stdout) || said
			}
			dir := ""
			if mv.from != nil {
				dir = startDir
			}
			if !said {
				sayHowToResume(termtext.Terminal(stdout), fs, args, dir, end)
			}
		}
	}
	if err := tui.Run(ctx, opts); err != nil {
		if errors.As(err, &mv.next) {
			if mv.next.Open {
				mv.opened(mv.next, command, args, fs, cf, attachedHost, moved)
			} else {
				mv.args = moved(mv.next)
			}
			return exitOK
		}
		var bg *tui.BackgroundedError
		if errors.As(err, &bg) {
			fmt.Fprintln(stdout, bg.Notice())
			return exitOK
		}
		if code := stopCode(ctx); code != 0 {
			return code
		}
		if printResult && errors.Is(err, syscall.EPIPE) {
			return 128 + int(syscall.SIGPIPE) // whoever read it has left: nothing to say
		}
		if errors.Is(err, tui.ErrPrintFailed) {
			return exitError // the JSON result already says why
		}
		return fail(stderr, err)
	}
	if command == "attach" || resumedBackground {
		fmt.Fprintln(stdout, attachmentLabel(sessionID, attachedName))
	}
	return exitOK
}

// flagServers adds the servers of --settings to those of --mcp-config, which
// go first and, with --strict-mcp-config, are the only ones.
func flagServers(mcpConfig string, servers map[string]mcp.ServerConfig, strict bool) (string, error) {
	if len(servers) == 0 || strict {
		return mcpConfig, nil
	}
	all := maps.Clone(servers)
	if mcpConfig != "" {
		if err := json.Unmarshal([]byte(mcpConfig), &all); err != nil {
			return "", errs.Errorf("--mcp-config: %w", err)
		}
	}
	data, err := json.Marshal(all)
	if err != nil {
		return "", errs.Errorf("--settings mcpServers: %w", err)
	}
	return string(data), nil
}

// backgroundMetadata is what a --bg task carries. A person may answer its
// questions later, except about removals that are refused when nobody is
// there (PRD-075); the switch that skips those questions stays behind.
func backgroundMetadata(dir string) map[string]string {
	md := map[string]string{"project_dir": dir, "interactive": "true", runtime.UnattendedKey: "true"}
	if envvar.Truthy(envvar.SkipMountedRm) {
		md[runtime.SkipMountedRmKey] = "true"
	}
	if envvar.Truthy(envvar.FileMentions) {
		md[core.MetaMentionsOff] = "true"
	}
	return md
}

// startedFrom adds the SessionStart source to a first prompt's metadata.
func startedFrom(md map[string]string, source string) map[string]string {
	if source != "" {
		md[server.SessionStartKey] = source
	}
	return md
}

type agentSessionRow struct {
	Name      string         `json:"name,omitempty"`
	SessionID string         `json:"session_id"`
	AgentID   string         `json:"agent_id"`
	TaskID    string         `json:"task_id"`
	State     core.TaskState `json:"state"`
	Input     string         `json:"input"`
	// GoalMax is the session's goal-max run: "implement 3/7", "paused",
	// "done" (PRD-026); omitted without one.
	GoalMax string `json:"goal_max,omitempty"`
}

// conversationArgs separates the optional resume selector, options and prompt.
// Value-taking options consume the following token even when it starts with "-".
func conversationArgs(fs *flag.FlagSet, args []string) (opts []string, prompt, selector string) {
	var words []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			words = append(words, args[i+1:]...)
			break
		}
		if !strings.HasPrefix(arg, "-") || arg == "-" {
			words = append(words, arg)
			continue
		}
		name, value, inline := strings.Cut(strings.TrimLeft(arg, "-"), "=")
		if name == "r" || name == "resume" {
			opts = append(opts, "--resume")
			if inline {
				selector = value
			} else if i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				i++
				selector = args[i]
			}
			continue
		}
		opts = append(opts, arg)
		f := fs.Lookup(name)
		if f == nil || inline {
			continue
		}
		if b, ok := f.Value.(interface{ IsBoolFlag() bool }); ok && b.IsBoolFlag() {
			continue
		}
		if i+1 < len(args) {
			i++
			opts = append(opts, args[i])
		}
	}
	return opts, strings.Join(words, " "), selector
}

func terminalFile(file *os.File) bool {
	return term.IsTerminal(file.Fd())
}

// onTerminal reports whether w is a terminal, wrapped (termtext) or not.
func onTerminal(w io.Writer) bool {
	f, ok := termtext.File(w)
	return ok && terminalFile(f)
}

// toolRuleList collects --allowedTools / --disallowedTools values. As in
// Claude Code, one value may hold several rules separated by commas or
// spaces; spaces inside a rule's parentheses belong to the rule.
type toolRuleList []string

func (l *toolRuleList) String() string { return strings.Join(*l, " ") }

func (l *toolRuleList) Set(v string) error {
	*l = append(*l, splitToolRules(v)...)
	return nil
}

func splitToolRules(v string) []string {
	var out []string
	var cur strings.Builder
	depth := 0
	flush := func() {
		if s := strings.TrimSpace(cur.String()); s != "" {
			out = append(out, s)
		}
		cur.Reset()
	}
	for _, r := range v {
		switch {
		case r == '(':
			depth++
		case r == ')' && depth > 0:
			depth--
		case (r == ',' || r == ' ' || r == '\t' || r == '\n') && depth == 0:
			flush()
			continue
		}
		cur.WriteRune(r)
	}
	flush()
	return out
}

// dirList collects --add-dir values as absolute, existing folders.
type dirList []string

func (l *dirList) String() string { return strings.Join(*l, " ") }

func (l *dirList) Set(v string) error {
	abs, err := filepath.Abs(v)
	if err != nil {
		return err
	}
	if fi, err := os.Stat(abs); err != nil || !fi.IsDir() {
		return errs.Errorf("%s is not a folder", v)
	}
	*l = append(*l, abs)
	return nil
}

// uuidPattern is a UUID in its canonical text form (--session-id).
var uuidPattern = lazyregexp.New(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// optionalString is a flag whose empty value differs from leaving it out.
type optionalString struct {
	set   bool
	value string
}

func (o *optionalString) String() string { return o.value }

func (o *optionalString) Set(v string) error {
	o.set, o.value = true, strings.TrimSpace(v)
	return nil
}

// metadata is the --tools value for the task: "" when not limiting
// (absent or "default"), "none" for no built-in tool, else the names.
func (o optionalString) metadata() string {
	switch {
	case !o.set || o.value == "default":
		return ""
	case o.value == "":
		return "none"
	}
	return o.value
}

// stringList is a repeatable string flag.
type stringList []string

func (l *stringList) String() string { return strings.Join(*l, " ") }

func (l *stringList) Set(v string) error {
	*l = append(*l, v)
	return nil
}

// flagVisited reports whether the command line set the named flag.
func flagVisited(fs *flag.FlagSet, name string) bool {
	given := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == name {
			given = true
		}
	})
	return given
}

// screenReader says what turned screen reader mode on, "" for nothing: the
// flag, else the environment, else the setting, as in Claude Code.
func screenReader(flag, setting bool) string {
	name, value := envvar.First(envvar.ScreenReader, envvar.ScreenReaderCC)
	switch {
	case flag:
		return "flag"
	case value != "" && envvar.Truthy(name):
		return "env"
	case value == "" && setting:
		return "settings"
	}
	return ""
}

// printAgents is `onlybash agents --json`.
func printAgents(ctx context.Context, c *client.Client, cwd string, all bool, stdout, stderr io.Writer) int {
	tasks, err := c.ListTasks(ctx, nil)
	if err != nil {
		return fail(stderr, err)
	}
	inScope := func(dir string) bool {
		return cwd == "" || dir == cwd || strings.HasPrefix(dir, strings.TrimSuffix(cwd, string(filepath.Separator))+string(filepath.Separator))
	}
	sessions, err := c.ListSessions(ctx, nil)
	if err != nil {
		return fail(stderr, err)
	}
	rows := []agentSessionRow{}
	indexed := make(map[string]bool)
	titles := make(map[string]string)
	open := make(map[string]bool)
	for _, s := range sessions {
		titles[s.ID] = s.Title
		open[s.ID] = s.Background
	}
	for _, t := range conversationTasks(tasks, inScope) {
		indexed[t.SessionID] = true
		if all || !t.State.Terminal() || open[t.SessionID] {
			rows = append(rows, agentSessionRow{SessionID: t.SessionID, AgentID: t.AgentID, TaskID: t.ID, State: t.State, Input: t.Input, Name: titles[t.SessionID]})
		}
	}
	for _, s := range sessions {
		// A session with no top-level task here is still a conversation:
		// list background and named ones so every session is reachable,
		// not only those whose tasks ran in this directory.
		if !indexed[s.ID] && (s.Background || all && s.Workspace != "" || s.Title != "" && inScope(s.Workspace)) {
			rows = append(rows, agentSessionRow{SessionID: s.ID, AgentID: s.AgentID, Name: s.Title})
		}
	}
	// The GOAL-MAX column (PRD-026): each session's newest run.
	if runs, err := c.ListWorkflowRuns(ctx, "", ""); err == nil {
		newest := map[string]*core.WorkflowRun{}
		for _, r := range runs { // newest first
			if newest[r.SessionID] == nil {
				newest[r.SessionID] = r
			}
		}
		for i := range rows {
			rows[i].GoalMax = goalFlowCell(newest[rows[i].SessionID])
		}
	}
	if err := json.NewEncoder(stdout).Encode(rows); err != nil {
		return fail(stderr, err)
	}
	return exitOK
}

// mergeMCPConfigs makes one configuration of the --mcp-config values.
func mergeMCPConfigs(args []string) (string, error) {
	if len(args) == 0 {
		return "", nil
	}
	cwd, _ := os.Getwd()
	merged := map[string]mcp.ServerConfig{}
	var problems []string
	for _, arg := range args {
		servers, err := mcp.ParseConfigArg(arg, cwd)
		if err != nil {
			problems = append(problems, err.Error())
			continue
		}
		maps.Copy(merged, servers)
	}
	if len(problems) > 0 {
		return "", errs.Errorf("invalid MCP configuration:\n%s", strings.Join(problems, "\n"))
	}
	b, _ := json.Marshal(merged)
	return string(b), nil
}
