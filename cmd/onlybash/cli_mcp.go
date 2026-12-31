package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/mcp"
	"github.com/jymchng/onlybash/internal/skills"
	"github.com/jymchng/onlybash/internal/termtext"
)

func init() {
	subcommands["mcp"] = runMCP
	subcommands["skills"] = runSkills
}

const mcpUsage = `Usage (as Claude Code's "claude mcp"):
  onlybash mcp list                          Servers, their scope and health (connects to each)
  onlybash mcp get NAME                      One server's configuration and tools
  onlybash mcp add [flags] NAME [--] COMMAND [ARGS...]   Add a stdio server
  onlybash mcp add [flags] -t http NAME URL         Add a Streamable HTTP server
  onlybash mcp add-json [-s SCOPE] NAME JSON [--client-secret]   Add a server from its JSON entry (-: read it from standard input)
  onlybash mcp add-from-claude-desktop [-s SCOPE] [FILE]   Choose servers of Claude Desktop to add
  onlybash mcp serve                         Be an MCP server: offer bash in this folder to another program
  onlybash mcp remove [-s SCOPE] NAME        Remove a server
  onlybash mcp approve NAME                  Approve a project (.mcp.json) server for this project
  onlybash mcp deny NAME                     Refuse a project server
  onlybash mcp login NAME                    Sign in (OAuth) to a remote server that needs a user's consent
      --paste                                without a browser on this machine: paste the address back
  onlybash mcp logout NAME                   Forget a server's stored OAuth token

Flags for add (before or after NAME; everything after COMMAND or -- belongs to the server):
  -s, --scope local|project|user   local (default): ./.onlybash/settings.local.json, just you, this project
                                   project: ./.mcp.json, shared with the team (and with Claude Code)
                                   user: ~/.onlybash/settings.json, you, every project
  -t, --transport stdio|http|sse   default stdio, or http when the target is a URL; sse for a legacy HTTP+SSE server;
                                   a WebSocket (ws) server is added with add-json
  -e, --env KEY=VALUE              environment for a stdio server (repeatable)
  -H, --header "Name: value"       header for an http server (repeatable)
      --client-id ID               sign in (OAuth) with a client that you registered with the server
      --client-secret              ask for that client's secret, or take it from MCP_CLIENT_SECRET; kept with the tokens
      --callback-port PORT         the port of http://localhost:PORT/callback, as it is registered
      --tool-loading eager|on-demand   send every tool's schema, or only its name until one is used
                                   (default: only its name, see ENABLE_TOOL_SEARCH)
      --timeout MS                 the longest a call may take, at least 1000 (default: MCP_TOOL_TIMEOUT)

Values may use ${VAR} and ${VAR:-default}; they are expanded when the server starts.
Project servers start only after "onlybash mcp approve NAME" (or enableAllProjectMcpServers),
and need it again when the repository changes what they run. One written out in a project's
agent file is called agent:AGENT:SERVER, and only "mcp approve" lets it start.

Examples:
  onlybash mcp add files npx -y @modelcontextprotocol/server-filesystem .
  onlybash mcp add -s user -t http github https://api.githubcopilot.com/mcp/ -H "Authorization: Bearer ${GITHUB_TOKEN}"
  onlybash mcp add -s project -e API_KEY='${API_KEY}' db uvx my-db-server`

// mcpInput is where add-json -, the import and serve read.
var mcpInput io.Reader = os.Stdin

// runMCP implements `onlybash mcp`.
func runMCP(args []string, stdout, stderr io.Writer) int {
	_ = loadedConfig() // the settings' "env" may name the proxy
	if len(args) == 0 {
		args = []string{"list"}
	}
	wd, _ := os.Getwd()
	switch args[0] {
	case "help", "-h", "--help":
		fmt.Fprintln(stdout, mcpUsage)
		return exitOK
	case "list", "ls":
		return mcpList(wd, stdout, stderr)
	case "get":
		if len(args) != 2 {
			fmt.Fprintln(stderr, "usage: onlybash mcp get NAME")
			return exitUsage
		}
		return mcpGet(wd, args[1], stdout, stderr)
	case "add":
		return mcpAdd(wd, args[1:], false, stdout, stderr)
	case "add-json":
		return mcpAdd(wd, args[1:], true, stdout, stderr)
	case "add-from-claude-desktop":
		return mcpImport(wd, args[1:], mcpInput, stdout, stderr)
	case "serve":
		if len(args) != 1 {
			fmt.Fprintln(stderr, "usage: onlybash mcp serve")
			return exitUsage
		}
		return mcpServe(wd, mcpInput, stdout, stderr)
	case "remove", "rm":
		return mcpRemove(wd, args[1:], stdout, stderr)
	case "approve", "deny":
		if len(args) != 2 {
			fmt.Fprintf(stderr, "usage: onlybash mcp %s NAME\n", args[0])
			return exitUsage
		}
		if args[0] == "approve" && notForAgent(stderr, "mcp", "approve", args[1]) {
			return exitError
		}
		// What is approved is printed, and nothing else gets approved.
		shown, unpinned := "", ""
		if entries, err := config.MCPList(wd); err == nil && args[0] == "approve" {
			for _, e := range entries {
				if e.Name == args[1] && e.Scope == mcp.ScopeProject {
					cfg, _ := json.MarshalIndent(e.Shown(), "  ", "  ")
					fmt.Fprintf(stdout, "  %s\n", cfg)
					shown = e.ApprovalHash
					unpinned = mcp.UnpinnedNote(e.Config.Unpinned())
				}
			}
		}
		if err := config.ApproveProjectMCP(wd, args[1], args[0] == "approve", shown); err != nil {
			fmt.Fprintln(stderr, "onlybash mcp:", err)
			return exitError
		}
		verb := map[string]string{"approve": "Approved", "deny": "Refused"}[args[0]]
		fmt.Fprintf(stdout, "%s project MCP server %q for %s\n", verb, args[1], wd)
		if unpinned != "" {
			fmt.Fprintln(stderr, "warning:", unpinned)
		}
		return exitOK
	case "login":
		if len(args) < 2 {
			fmt.Fprintln(stderr, "usage: onlybash mcp login [--paste] NAME")
			return exitUsage
		}
		paste := false
		var name string
		for _, a := range args[1:] {
			if a == "--paste" || a == "--headless" {
				paste = true
			} else {
				name = a
			}
		}
		if name == "" {
			fmt.Fprintln(stderr, "usage: onlybash mcp login [--paste] NAME")
			return exitUsage
		}
		return mcpLogin(wd, name, paste, stdout, stderr)
	case "logout":
		if len(args) != 2 {
			fmt.Fprintln(stderr, "usage: onlybash mcp logout NAME")
			return exitUsage
		}
		return mcpLogout(wd, args[1], stdout, stderr)
	}
	fmt.Fprintf(stderr, "onlybash mcp: unknown command %q%s\n\n%s\n", args[0], didYouMean("mcp", args[0]), mcpUsage)
	return exitUsage
}

func mcpStatuses(wd string) ([]mcp.Status, error) {
	entries, err := config.MCPList(wd)
	if err != nil {
		return nil, err
	}
	if st, err := config.LoadSettings(); err == nil {
		st.ApplyEnv() // a server may name the variables of "env"
	}
	m := &mcp.Manager{ClientVersion: version}
	defer m.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	_, st := m.Tools(ctx, entries, wd)
	return st, nil
}

func mcpList(wd string, stdout, stderr io.Writer) int {
	st, err := mcpStatuses(wd)
	if err != nil {
		fmt.Fprintln(stderr, "onlybash mcp:", err)
		return exitError
	}
	if len(st) == 0 {
		fmt.Fprintln(stdout, "No MCP servers configured. Add one with: onlybash mcp add NAME COMMAND [ARGS...]")
		return exitOK
	}
	tw := tabwriter.NewWriter(stdout, 0, 2, 2, ' ', 0)
	for _, s := range st {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", s.Name, s.Scope, s.Target, describeState(s))
	}
	_ = tw.Flush()
	for _, s := range st {
		for _, note := range []string{mcp.UnsetNote(s.Unset), mcp.HeldBackNote(s.HeldBack), s.TimeoutNote} {
			if note != "" {
				fmt.Fprintf(stdout, "Warning: %s: %s\n", s.Name, note)
			}
		}
		for _, p := range s.ToolProblems {
			fmt.Fprintf(stdout, "Warning: %s: tool %s\n", s.Name, p)
		}
	}
	return exitOK
}

// describeState is a status in words, as "claude mcp list" prints it.
func describeState(s mcp.Status) string {
	switch s.State {
	case mcp.StateConnected:
		label := fmt.Sprintf("✔ connected · %d %s", len(s.Tools), "tools")
		if len(s.Tools) == 1 {
			label = "✔ connected · 1 tool"
		}
		if s.OAuth {
			label += " · oauth"
		}
		if s.ToolLoading != "" {
			label += " · " + s.ToolLoading
		}
		return label
	case mcp.StateNeedsApproval:
		if err := mcp.NoCommand(s.Target); err != nil {
			return "✘ " + err.Error()
		}
		if s.Error != "" {
			return "needs approval: " + s.Error + " (onlybash mcp get " + s.Name + ", then mcp approve " + s.Name + ")"
		}
		return "needs approval (onlybash mcp approve " + s.Name + ")"
	case mcp.StateDisabled:
		return "disabled"
	case mcp.StateIdle:
		return "approved, starts with its agent"
	case mcp.StateBlocked:
		return "✘ " + s.Error
	}
	if s.OAuth && !s.SignedIn {
		return "✘ sign-in required: onlybash mcp login " + s.Name
	}
	return "✘ failed: " + s.Error
}

func mcpGet(wd, name string, stdout, stderr io.Writer) int {
	entries, err := config.MCPList(wd)
	if err != nil {
		fmt.Fprintln(stderr, "onlybash mcp:", err)
		return exitError
	}
	st, _ := mcpStatuses(wd)
	for _, e := range entries {
		if e.Name != name {
			continue
		}
		shown := e.Readable()
		cfg, _ := json.MarshalIndent(shown.Written(), "  ", "  ")
		fmt.Fprintf(stdout, "%s (%s scope)\n  %s\n", e.Name, e.Scope, cfg)
		if mcp.HasClientSecret(config.Home(), name, &e.Config) {
			fmt.Fprintln(stdout, "  OAuth: a client secret is stored")
		}
		for _, s := range st {
			if s.Name == name {
				fmt.Fprintf(stdout, "  Status: %s\n", describeState(s))
				for _, note := range []string{mcp.UnpinnedNote(s.Unpinned), mcp.UnsetNote(s.Unset), mcp.HeldBackNote(s.HeldBack), s.TimeoutNote} {
					if note != "" {
						fmt.Fprintf(stdout, "  Warning: %s\n", note)
					}
				}
				for _, t := range s.Tools {
					fmt.Fprintf(stdout, "    %s\n", mcp.ToolName(name, t))
				}
				for _, p := range s.ToolProblems {
					fmt.Fprintf(stdout, "  Warning: tool %s\n", p)
				}
				for i := range s.Skills {
					fmt.Fprintf(stdout, "    /%s (skill)\n", s.Skills[i].Name)
				}
				for _, p := range s.SkillProblems {
					fmt.Fprintf(stdout, "  Skill left out: %s\n", p)
				}
			}
		}
		return exitOK
	}
	fmt.Fprintf(stderr, "onlybash mcp: no server named %q\n", name)
	return exitError
}

// mcpFlags are the flags of mcp add and the like.
type mcpFlags struct {
	scope     mcp.Scope
	transport string
	env       map[string]string
	headers   map[string]string
	loading   string
	timeout   any // of a call, in ms
	client    mcpClientFlags
}

func parseMCPFlags(args []string) (mcpFlags, []string, error) {
	return mcpFlags{scope: mcp.ScopeLocal}.parse(args)
}

// parse adds the flags args start with to f and returns what follows them. A
// "--" ends the flags; everything after it stays as it is.
func (f mcpFlags) parse(args []string) (mcpFlags, []string, error) {
	i := 0
	next := func(flag string) (string, error) {
		if i+1 >= len(args) {
			return "", errs.Errorf("%s needs a value", flag)
		}
		i++
		return args[i], nil
	}
	for ; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			i++
			break
		}
		if !strings.HasPrefix(a, "-") || a == "-" { // - is standard input
			break
		}
		flag, val, hasVal := strings.Cut(a, "=")
		if flag == "--client-secret" {
			if hasVal { // others on this machine could read it, and the shell keeps it
				return f, nil, errs.Errorf("--client-secret takes no value: it is asked for, or taken from MCP_CLIENT_SECRET")
			}
			f.client.secret = true
			continue
		}
		get := func() (string, error) {
			if hasVal {
				return val, nil
			}
			return next(flag)
		}
		v, err := get()
		if err != nil {
			return f, nil, err
		}
		switch flag {
		case "-s", "--scope":
			f.scope = mcp.Scope(v)
		case "-t", "--transport":
			f.transport = v
		case "--client-id":
			f.client.id = v
		case "--callback-port":
			port, err := strconv.ParseUint(v, 10, 16)
			if err != nil || port == 0 {
				return f, nil, errs.Errorf("--callback-port wants a port from 1 to 65535, got %q", v)
			}
			f.client.port = int(port)
		case "--tool-loading":
			f.loading = v
		case "--timeout":
			ms, err := strconv.ParseUint(v, 10, 48)
			if err != nil || ms < 1000 {
				return f, nil, errs.Errorf("--timeout wants a number of milliseconds, at least 1000, got %q", v)
			}
			f.timeout = float64(ms)
		case "-e", "--env":
			k, val, ok := strings.Cut(v, "=")
			if !ok {
				return f, nil, errs.Errorf("--env wants KEY=VALUE, got %q", v)
			}
			if f.env == nil {
				f.env = map[string]string{}
			}
			f.env[k] = val
		case "-H", "--header":
			k, val, ok := strings.Cut(v, ":")
			if !ok {
				return f, nil, errs.Errorf("--header wants \"Name: value\", got %q", v)
			}
			if f.headers == nil {
				f.headers = map[string]string{}
			}
			f.headers[strings.TrimSpace(k)] = strings.TrimSpace(val)
		default:
			return f, nil, errs.Errorf("unknown flag %s", flag)
		}
	}
	switch f.scope {
	case mcp.ScopeLocal, mcp.ScopeProject, mcp.ScopeUser:
	default:
		return f, nil, errs.Errorf("unknown scope %q (want local, project or user)", f.scope)
	}
	return f, args[i:], nil
}

func mcpAdd(wd string, args []string, fromJSON bool, stdout, stderr io.Writer) int {
	f, rest, err := parseMCPFlags(args)
	name := ""
	if err == nil && len(rest) > 0 {
		// As in Claude Code's "claude mcp add NAME -s user -- COMMAND ARGS".
		name = rest[0]
		f, rest, err = f.parse(rest[1:])
	}
	if err != nil || len(rest) == 0 {
		if err != nil {
			fmt.Fprintln(stderr, "onlybash mcp:", err)
		}
		fmt.Fprintln(stderr, "\n"+mcpUsage)
		return exitUsage
	}
	var cfg mcp.ServerConfig
	switch {
	case fromJSON:
		if len(rest) > 1 && strings.HasPrefix(rest[1], "-") { // flags after the JSON
			var left []string
			if f, left, err = f.parse(rest[1:]); err != nil || len(left) > 0 {
				if err == nil {
					err = errs.Errorf("unexpected argument %q after the JSON", left[0])
				}
				fmt.Fprintln(stderr, "onlybash mcp:", err)
				return exitUsage
			}
			rest = rest[:1]
		}
		text := []byte(strings.Join(rest, " "))
		if len(rest) == 1 && rest[0] == "-" {
			if text, err = io.ReadAll(io.LimitReader(mcpInput, 1<<20)); err != nil {
				return fail(stderr, err)
			}
		}
		if err := json.Unmarshal(text, &cfg); err != nil {
			fmt.Fprintln(stderr, "onlybash mcp: invalid JSON:", err)
			return exitUsage
		}
		if secretInJSON(text) {
			fmt.Fprintln(stderr, "onlybash mcp: nothing was added: a client secret does not belong in the JSON. Leave it out and add --client-secret, which asks for it")
			return exitUsage
		}
	case f.transport == "http" || f.transport == "sse" || (f.transport == "" && (strings.HasPrefix(rest[0], "http://") || strings.HasPrefix(rest[0], "https://"))):
		t := f.transport
		if t == "" {
			t = mcp.TypeHTTP
		}
		// Flags may follow the URL too, as in Claude Code's
		// "claude mcp add --transport http NAME URL --header …".
		var left []string
		if f, left, err = f.parse(rest[1:]); err != nil || len(left) > 0 {
			if err == nil {
				err = errs.Errorf("unexpected argument %q after the URL", left[0])
			}
			fmt.Fprintln(stderr, "onlybash mcp:", err)
			return exitUsage
		}
		cfg = mcp.ServerConfig{Type: t, URL: rest[0], Headers: f.headers}
	default:
		cfg = mcp.ServerConfig{Command: rest[0], Args: rest[1:], Env: f.env}
		if f.transport == mcp.TypeWS {
			fmt.Fprintf(stderr, "onlybash mcp: a WebSocket server is added with: onlybash mcp add-json %s '{\"type\":\"ws\",\"url\":\"wss://…\"}'\n", name)
			return exitUsage
		}
		if f.transport != "" && f.transport != mcp.TypeStdio {
			fmt.Fprintf(stderr, "onlybash mcp: unknown transport %q\n", f.transport)
			return exitUsage
		}
	}
	if f.loading != "" {
		cfg.ToolLoading = f.loading
	}
	if f.timeout != nil {
		cfg.Timeout = f.timeout
	}
	secret, err := f.client.apply(name, &cfg, stdout)
	if err != nil {
		fmt.Fprintln(stderr, "onlybash mcp: nothing was added:", err)
		return exitUsage
	}
	if code := addServer(wd, f.scope, name, &cfg, stdout, stderr); code != exitOK {
		return code
	}
	return keepClientSecret(name, &cfg, secret, stdout, stderr)
}

func addServer(wd string, scope mcp.Scope, name string, cfg *mcp.ServerConfig, stdout, stderr io.Writer) int {
	if _, there := config.MCPServerIn(scope, wd, name); there {
		fmt.Fprintf(stderr, "onlybash mcp: nothing was added: the %s scope has a server %q already. To replace it, remove it first: onlybash mcp remove -s %s %s\n", scope, name, scope, name)
		return exitError
	}
	added := []mcp.Entry{{Name: name, Scope: scope, Config: *cfg}}
	if config.BlockMCP(wd, added); added[0].Blocked != "" {
		fmt.Fprintln(stderr, "onlybash mcp: nothing was added:", mcp.ErrBlocked(name, added[0].Blocked))
		return exitError
	}
	if err := config.SetMCPServer(scope, wd, name, cfg); err != nil {
		fmt.Fprintln(stderr, "onlybash mcp:", err)
		return exitError
	}
	fmt.Fprintf(stdout, "Added %s MCP server %q (%s scope)\n", cfg.Transport(), name, scope)
	if note := cfg.TimeoutNote(); note != "" {
		fmt.Fprintln(stderr, "warning:", note)
	}
	if scope == mcp.ScopeProject {
		fmt.Fprintf(stdout, "Wrote ./%s. Approve it to use it here: onlybash mcp approve %s\n", mcp.ProjectFile, name)
	}
	return exitOK
}

func mcpRemove(wd string, args []string, stdout, stderr io.Writer) int {
	f, rest, err := parseMCPFlags(args)
	if err != nil || len(rest) != 1 {
		fmt.Fprintln(stderr, "usage: onlybash mcp remove [-s local|project|user] NAME")
		return exitUsage
	}
	scopes := []mcp.Scope{f.scope}
	if !flagGiven(args, "-s", "--scope") {
		// As Claude Code: without -s, remove it from whichever scope has it.
		entries, err := config.MCPEntries(wd)
		if err != nil {
			fmt.Fprintln(stderr, "onlybash mcp:", err)
			return exitError
		}
		scopes = nil
		for _, e := range entries {
			if e.Name == rest[0] {
				scopes = []mcp.Scope{e.Scope}
			}
		}
		if scopes == nil {
			fmt.Fprintf(stderr, "onlybash mcp: no server named %q\n", rest[0])
			return exitError
		}
		var in []string
		for _, s := range []mcp.Scope{mcp.ScopeLocal, mcp.ScopeUser, mcp.ScopeProject} {
			if _, there := config.MCPServerIn(s, wd, rest[0]); there {
				in = append(in, "-s "+string(s))
			}
		}
		if len(in) > 1 { // another person's or project's may be meant
			fmt.Fprintf(stderr, "onlybash mcp: nothing was removed: %q is in several scopes. Say which one: %s\n", rest[0], strings.Join(in, ", "))
			return exitError
		}
	} else if _, there := config.MCPServerIn(f.scope, wd, rest[0]); !there {
		fmt.Fprintf(stderr, "onlybash mcp: no server named %q in the %s scope\n", rest[0], f.scope)
		return exitError
	}
	removed, known := config.MCPServerIn(scopes[0], wd, rest[0])
	if err := config.SetMCPServer(scopes[0], wd, rest[0], nil); err != nil {
		fmt.Fprintln(stderr, "onlybash mcp:", err)
		return exitError
	}
	if known {
		if err := mcp.StoreClientSecret(config.Home(), rest[0], &removed, ""); err != nil {
			fmt.Fprintln(stderr, "onlybash mcp: the server is removed, but its client secret could not be deleted:", err)
			return exitError
		}
	}
	fmt.Fprintf(stdout, "Removed MCP server %q (%s scope)\n", rest[0], scopes[0])
	return exitOK
}

func flagGiven(args []string, names ...string) bool {
	for _, a := range args {
		for _, n := range names {
			if a == n || strings.HasPrefix(a, n+"=") {
				return true
			}
		}
	}
	return false
}

const skillsUsage = `Usage:
  onlybash skills          List the skills agents can use here
  onlybash skills path     Print the directories searched

A skill is a directory with a SKILL.md file:

  ---
  name: my-skill                 # lowercase, digits, hyphens
  description: What it does and when to use it.
  ---
  Instructions for the agent…

Put it in ~/.onlybash/skills/ (you, every project) or ./.onlybash/skills/
(this project). Claude Code's ~/.claude/skills/ and ./.claude/skills/ are read
too, and in a git repository those of every folder up to its top. A command is
one Markdown file in a commands/ folder beside skills/: fix.md is /fix,
frontend/component.md is /frontend:component. Agents load a skill or command
when they judge it relevant; type /<name> [args] in the TUI to run one yourself.`

// runSkills implements `onlybash skills`.
func runSkills(args []string, stdout, stderr io.Writer) int {
	wd, _ := os.Getwd()
	roots := config.SkillRoots(wd)
	if len(args) > 0 {
		switch args[0] {
		case "help", "-h", "--help":
			fmt.Fprintln(stdout, skillsUsage)
			return exitOK
		case "path", "paths":
			for _, r := range roots {
				fmt.Fprintf(stdout, "%s\t(%s)\n", r.Dir, r.Scope)
			}
			return exitOK
		case "list", "ls":
		default:
			fmt.Fprintf(stderr, "onlybash skills: unknown command %q%s\n\n%s\n", args[0], didYouMean("skills", args[0]), skillsUsage)
			return exitUsage
		}
	}
	found, problems := skills.Discover(roots)
	on, bad := config.Plugins(wd)
	found, problems = append(found, config.PluginSkills(on)...), append(problems, bad...)
	for _, p := range problems {
		fmt.Fprintln(stderr, "warning:", termtext.Printable(p.Error())) // it has file names of the project
	}
	if len(found) == 0 {
		fmt.Fprintln(stdout, "No skills found. See: onlybash skills help")
		return exitOK
	}
	tw := tabwriter.NewWriter(stdout, 0, 2, 2, ' ', 0)
	for _, s := range found {
		desc := strings.Join(strings.Fields(s.Description), " ")
		if r := []rune(desc); len(r) > 80 {
			desc = string(r[:79]) + "…"
		}
		fmt.Fprintf(tw, "/%s\t%s\t%s\n", s.Name, s.Scope, desc)
	}
	_ = tw.Flush()
	return exitOK
}

// mcpLogin runs the browser OAuth flow for a server configured with
// "auth": "oauth" and stores its token. The token is never printed. With
// paste it works headless: it prints the URL, and the user pastes back the
// redirected URL.
func mcpLogin(wd, name string, paste bool, stdout, stderr io.Writer) int {
	entries, err := config.MCPEntries(wd)
	if err != nil {
		fmt.Fprintln(stderr, "onlybash mcp:", err)
		return exitError
	}
	var entry *mcp.Entry
	for i := range entries {
		if entries[i].Name == name {
			entry = &entries[i]
		}
	}
	if entry == nil {
		fmt.Fprintf(stderr, "onlybash mcp: no server named %q\n", name)
		return exitError
	}
	if !entry.Config.OAuthEnabled() {
		fmt.Fprintf(stderr, "onlybash mcp: %q does not use OAuth; set \"auth\": \"oauth\" in its config\n", name)
		return exitError
	}
	cfg := entry.Config
	home := config.Home()
	how := cfg.SignIn(home, name)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	if paste {
		p, err := mcp.BeginHeadless(ctx, name, cfg.URL, how)
		if err != nil {
			fmt.Fprintln(stderr, "onlybash mcp:", err)
			return exitError
		}
		fmt.Fprintf(stdout, "Open this URL in a browser (on any machine), sign in, then paste the address it redirects to:\n\n  %s\n\n", p.AuthorizeURL)
		fmt.Fprint(stdout, "Redirected address: ")
		var redirect string
		if _, err := fmt.Fscanln(os.Stdin, &redirect); err != nil || strings.TrimSpace(redirect) == "" {
			fmt.Fprintln(stderr, "\nonlybash mcp: no address pasted")
			return exitError
		}
		tok, err := mcp.FinishHeadless(ctx, home, name, p, redirect)
		if err != nil {
			fmt.Fprintln(stderr, "onlybash mcp:", err)
			return exitError
		}
		fmt.Fprintf(stdout, "Signed in to %q.\n", name)
		_ = tok
		return exitOK
	}
	fmt.Fprintf(stdout, "Opening the browser to sign in to %q…\n", name)
	tok, err := mcp.Login(ctx, home, name, how, cfg.URL, func(u string) {
		fmt.Fprintf(stdout, "If the browser did not open, visit:\n  %s\n", u)
		_ = openBrowser(u)
	})
	if err != nil {
		fmt.Fprintln(stderr, "onlybash mcp:", err)
		return exitError
	}
	if tok.Scope != "" {
		fmt.Fprintf(stdout, "Signed in to %q (scopes: %s).\n", name, tok.Scope)
	} else {
		fmt.Fprintf(stdout, "Signed in to %q.\n", name)
	}
	return exitOK
}

func mcpLogout(wd, name string, stdout, stderr io.Writer) int {
	if _, err := config.MCPEntries(wd); err != nil {
		fmt.Fprintln(stderr, "onlybash mcp:", err)
		return exitError
	}
	cfg, _ := config.MCPEntry(wd, name)
	secret := mcp.HasClientSecret(config.Home(), name, &cfg)
	ok, err := mcp.Logout(config.Home(), name)
	if err != nil {
		fmt.Fprintln(stderr, "onlybash mcp:", err)
		return exitError
	}
	if !ok {
		fmt.Fprintf(stdout, "No stored token for %q.\n", name)
		return exitOK
	}
	fmt.Fprintf(stdout, "Signed out of %q.\n", name)
	if secret {
		fmt.Fprintf(stdout, "Its client secret is deleted too. To sign in again, remove the server and add it with --client-secret.\n")
	}
	return exitOK
}
