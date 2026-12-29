package main

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/jymchng/onlybash/internal/api"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/update"
)

// runCLI is the CLI dispatcher. It returns a process exit code:
// 0 success, 1 runtime error, 2 usage error.
func runCLI(args []string, stdout, stderr io.Writer) int {
	ok, done := askBeforeStart(args, stdout, stderr)
	defer done()
	if !ok {
		return exitError
	}
	return dispatch(args, stdout, stderr)
}

// tooOld refuses to start a conversation when the managed settings ask for a
// newer OnlyBash; the commands that set it right go on.
func tooOld(stderr io.Writer) bool {
	want := config.MinimumVersion()
	if want == "" || !update.Newer(version, "0.0.0") || !update.Newer(want, version) {
		return false
	}
	fmt.Fprintf(stderr, "onlybash: this is version %s, and requiredMinimumVersion in %s asks for %s or newer. To update: onlybash update\n", version, config.ManagedSettingsPath(), want)
	return true
}

func dispatch(args []string, stdout, stderr io.Writer) int {
	// Only explicit management commands enter the command dispatcher.
	// Options and a positional prompt belong to the root conversation.
	if !managementInvocation(args) {
		// A short prompt that looks like a mistyped command is checked
		// first (PRD-053).
		interactive := isTerminal(os.Stdin) && isTerminal(os.Stderr)
		if code, run, handled := confirmTypo(args, os.Stdin, interactive, stderr); handled {
			if run == nil {
				return code
			}
			return dispatch(run, stdout, stderr)
		}
		if tooOld(stderr) {
			return exitError
		}
		warnDropped(stderr)
		return launchChat("root", args, stdout, stderr)
	}
	args = hoistGlobalFlags(args)
	cmd, rest := args[0], args[1:]
	if h := sharedHelp(cmd, rest); h != "" {
		fmt.Fprintln(stdout, h)
		return exitOK
	}

	switch cmd {
	case "help", "-h", "--help":
		fmt.Fprintln(stdout, usage())
		return 0
	case "version", "--version", "-v":
		if len(rest) == 1 && rest[0] == "--json" {
			// For SSH hosts (PRD-013): what a remote daemon would speak.
			_ = emitJSON(stdout, map[string]any{"version": version, "api_version": api.APIVersion})
			return 0
		}
		fmt.Fprintln(stdout, buildInfo())
		return 0
	case "server":
		if serverEntrypoint == nil {
			fmt.Fprintln(stderr, "onlybash server: not linked")
			return 1
		}
		return serverEntrypoint(rest)
	default:
		if cmd == "attach" && len(rest) == 1 && (rest[0] == "--help" || rest[0] == "-h") {
			fmt.Fprintln(stdout, "usage: onlybash attach <id|name>\n\nOpen a session by ID or part of its name. Left opens the agents hub. Ctrl+Z detaches.")
			return exitOK
		}
		if h, ok := simpleHelp[cmd]; ok && wantsHelp(rest) {
			fmt.Fprintf(stdout, "usage: onlybash %s\n\n%s\n", cmd, h)
			return exitOK
		}
		if fn, ok := subcommands[cmd]; ok {
			if (cmd == "chat" || cmd == "run" || cmd == "attach" || cmd == "agents") && tooOld(stderr) {
				return exitError
			}
			if cmd != "__complete" && cmd != "completion" && cmd != "trust" {
				warnDropped(stderr)
			}
			return fn(rest, stdout, stderr)
		}
		if s := suggest(cmd, topCommands()); s != "" {
			fmt.Fprintf(stderr, "onlybash: unknown command %q — did you mean %q?\n", cmd, s)
			return 2
		}
		fmt.Fprintf(stderr, "onlybash: unknown command %q\n\n%s\n", cmd, usage())
		return 2
	}
}

func managementInvocation(args []string) bool {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch arg {
		case "--server", "--token":
			i++
			continue
		case "--json":
			continue
		case "help", "-h", "--help", "version", "--version", "-v", "server":
			return true
		}
		if strings.HasPrefix(arg, "--server=") || strings.HasPrefix(arg, "--token=") {
			continue
		}
		return subcommands[arg] != nil
	}
	return false
}

// hoistGlobalFlags lets `onlybash --server URL agent create ...` work by moving
// global flags to just after the command words (command and, if there is one,
// subcommand), where each subcommand's flag parser expects them. Flags already
// in the right place are left untouched, and so is everything after "--":
// it belongs to someone else's command.
func hoistGlobalFlags(args []string) []string {
	if args[0] == "sandbox" {
		return args // what follows is another program's command line
	}
	var globals []string
	var positional []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			positional = append(positional, args[i:]...)
			break
		}
		switch {
		case a == "--server" || a == "--token":
			globals = append(globals, a)
			if i+1 < len(args) {
				globals = append(globals, args[i+1])
				i++
			}
		case strings.HasPrefix(a, "--server=") || strings.HasPrefix(a, "--token=") || a == "--json":
			globals = append(globals, a)
		default:
			positional = append(positional, a)
		}
	}
	if len(globals) == 0 || len(positional) == 0 {
		return args
	}
	// Command words are the leading non-flag tokens: two where a command has
	// commands of its own. What follows "run" is the prompt, "attach" a name.
	maxWords := 1
	if commandWords[positional[0]] != nil {
		maxWords = 2
	}
	words := 0
	for words < len(positional) && words < maxWords && !strings.HasPrefix(positional[words], "-") {
		words++
	}
	out := make([]string, 0, len(args))
	out = append(out, positional[:words]...)
	out = append(out, globals...)
	out = append(out, positional[words:]...)
	return out
}

// subcommands is populated by the cli_*.go files.
var subcommands = map[string]func([]string, io.Writer, io.Writer) int{}

func usage() string {
	var b strings.Builder
	b.WriteString(`onlybash — autonomous agent infrastructure

Usage:
  onlybash [options] [prompt]   Start the TUI (runs a local server if none is reachable)
  onlybash --bg [-n name] [prompt]  Launch a background session
  onlybash -p [prompt]          Print the response and exit (accepts piped input)
  onlybash --continue            Continue the latest conversation in this directory
  onlybash --resume [session]    Pick a conversation or resume its ID
  onlybash <command> [flags] [args]

Commands:
  server     Run the Agent API server
  run        Run a single task and print the result
  chat       Interactive terminal client
  agents     Open the agent hub or list sessions with --json
  attach ID|NAME  Open a session by ID or part of its display name
  agent      Manage agents (create, list, get, delete)
  task       Manage tasks (submit, get, list, watch, cancel, result)
  session    Manage sessions (create, list, get, close, transcript, export)
  login      Sign in to your OnlyBash account, with Google or GitHub (logout: sign out)
  setup-token  Make a login token for scripts and CI
  auth       Sign in to model providers (ChatGPT OAuth) and manage API keys
  sandbox    Run one command as agents' commands run under a sandbox mode
  config     Show or change settings (~/.onlybash/settings.json) and list providers
  mcp        Add, list and approve MCP servers (as "claude mcp")
  plugin     Install and manage plugins and marketplaces (as "claude plugin")
  trust      Say whether you trust a repository, or a folder's own settings
  auto-mode  Show the rules of auto mode's judge, or go back to the built-in ones (defaults, config, critique, reset)
  hooks      List, approve and deny command hooks (settings "hooks")
  skills     List the skills agents can use (SKILL.md, shared with Claude Code)
  completion bash|zsh|fish|powershell  Print a shell completion script
  status     Show the per-user daemon (pid, version, uptime)
  doctor     Check the installation: settings, daemon, provider and its API
  rm ID|NAME  Take a finished background session off the list (its conversation is kept)
  restart    Restart the daemon (picks up a new binary, settings or credentials)
  stop [ID]  Stop a session, or the daemon when called without arguments
  kill ID    Stop a session and keep its conversation
  respawn ID Restart a background session, running or stopped (--all: every working one)
  logs [ID|NAME]  Print a session's recent conversation, or the daemon log
  msg ID|NAME|uds:PATH [message]  Message a session through its control socket (--wait for the answer, --status)
  sockets    List sessions with their control sockets
  remote     Name and check other OnlyBash servers (list, test, login, add); <host>:<name> reaches their sessions
  cleanup    List the old conversations that will be deleted (--dry-run; setting cleanupPeriodDays)
  purge PATH  Delete what OnlyBash keeps about one project (--dry-run, --yes, --interactive)
  import     Bring over what you set up for Codex, Gemini CLI or Cursor (--dry-run, --yes)
  usage      Show what was spent per day, project and model (--days N, --json)
  web        Read and answer conversations in a browser (link, devices)
  schedule   Start prompts at a time or repeatedly (add, list, show, pause, resume, run, rm)
  update     Install the latest release (--check to only look)
  changelog  What changed since the version before (also release-notes)
  version    Print build information
  help       Show this help

Global flags:
  --server URL   API base URL (default: the per-user daemon, started on demand)
  --token TOKEN  Bearer token for the API
  --json         Emit machine-readable JSON

Settings:
  ~/.onlybash/settings.json, then ./.onlybash/settings.json and
  ./.onlybash/settings.local.json; see "onlybash config help".

Environment (overrides settings):
  ONLYBASH_HOME, ONLYBASH_PROVIDER, ONLYBASH_MODEL, ONLYBASH_API_KEY,
  ONLYBASH_BASE_URL, ONLYBASH_SERVER, ONLYBASH_API_ADDR, ONLYBASH_DATA_DIR,
  ONLYBASH_TRANSPORT, ONLYBASH_DB_URL, ONLYBASH_EXECUTOR, ONLYBASH_API_TOKEN,
  ONLYBASH_LOGIN_TOKEN
`)
	return b.String()
}

// simpleHelp is the help of the commands that take no arguments.
var simpleHelp = map[string]string{
	"status":  "Show the per-user daemon: pid, version, url, uptime, log file.",
	"doctor":  "Check the installation: version, settings files, daemon, provider credentials and API reachability.",
	"rm":      "Take a finished background session off the `onlybash agents` list; its conversation is kept for --resume.\nrm --on-host HOST:NAME also deletes the session on its host.",
	"restart": "Restart the daemon so it picks up a new binary, settings or credentials. --force: also when a conversation is not saved.",
	"stop":    "Stop a session by ID, or the daemon with no arguments. --force: also when a conversation is not saved.",
	"logs":    "Print a session's recent conversation (by id or part of its name), or the daemon log.",
}

func wantsHelp(args []string) bool {
	for _, a := range args {
		if a == "-h" || a == "--help" || a == "-help" || a == "help" {
			return true
		}
	}
	return false
}
