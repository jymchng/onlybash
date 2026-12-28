package main

import (
	"flag"
	"fmt"
	"io"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/termtext"
)

func init() { subcommands["session"] = runSession }

// runSession dispatches `onlybash session <subcommand>`.
func runSession(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, sessionUsage)
		return exitUsage
	}
	sub, rest := args[0], args[1:]
	switch sub {
	case "create":
		return sessionCreate(rest, stdout, stderr)
	case "list", "ls":
		return sessionList(rest, stdout, stderr)
	case "get", "show":
		return sessionGet(rest, stdout, stderr)
	case "close":
		return sessionClose(rest, stdout, stderr)
	case "transcript":
		return sessionTranscript(rest, stdout, stderr)
	case "export":
		return sessionExport(rest, stdout, stderr)
	case "help", "-h", "--help":
		fmt.Fprint(stdout, sessionUsage)
		return exitOK
	default:
		fmt.Fprintf(stderr, "onlybash session: unknown subcommand %q%s\n\n%s", sub, didYouMean("session", sub), sessionUsage)
		return exitUsage
	}
}

const sessionUsage = `usage: onlybash session <command> [flags] [args]

Commands:
  create --agent ID      Start a session for an agent
  list                   List sessions
  get <session_id>       Show one session
  close <session_id>     Terminate and unregister a session
  transcript <session_id>  Print the working-memory transcript
  export <id|name> [file]  Save the conversation as text, or as Markdown in a .md file
`

// sessionCreate implements `onlybash session create`.
func sessionCreate(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("onlybash session create", flag.ContinueOnError)
	var cf commonFlags
	addCommon(fs, &cf)
	agent := fs.String("agent", "", "agent id (required)")

	code, ok, _ := parseFlags(fs, args, stderr)
	if !ok {
		return code
	}
	if *agent == "" {
		return usageError(stderr, "session create: --agent is required")
	}

	ctx, cancel := signalContext()
	defer cancel()
	s, err := newAPIClient(cf).CreateSession(ctx, *agent)
	if err != nil {
		return fail(stderr, err)
	}
	if cf.json {
		if err := emitJSON(stdout, s); err != nil {
			return fail(stderr, err)
		}
		return exitOK
	}
	fmt.Fprintf(stdout, "session %s  agent=%s  status=%s\n", s.ID, s.AgentID, s.Status)
	return exitOK
}

// sessionList implements `onlybash session list`.
func sessionList(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("onlybash session list", flag.ContinueOnError)
	var cf commonFlags
	addCommon(fs, &cf)
	agent := fs.String("agent", "", "filter by agent id")
	status := fs.String("status", "", "filter by status")
	alive := fs.String("alive", "", "filter by liveness (true|false)")
	spawnedBy := fs.String("spawned-by", "", "only sessions this session started with spawn_session")

	code, ok, _ := parseFlags(fs, args, stderr)
	if !ok {
		return code
	}
	filter := map[string]string{"agent_id": *agent, "status": *status, "alive": *alive, "spawned_by": *spawnedBy}

	ctx, cancel := signalContext()
	defer cancel()
	sessions, err := newAPIClient(cf).ListSessions(ctx, filter)
	if err != nil {
		return fail(stderr, err)
	}
	if cf.json {
		if err := emitJSON(stdout, map[string]any{"sessions": sessions}); err != nil {
			return fail(stderr, err)
		}
		return exitOK
	}
	if len(sessions) == 0 {
		fmt.Fprintln(stdout, "no sessions")
		return exitOK
	}
	rows := make([][]string, 0, len(sessions))
	for _, s := range sessions {
		from := "-"
		if s.SpawnedBy != nil {
			from = s.SpawnedBy.SessionID
		}
		status, machine := string(s.Status), s.MachineID
		if s.Remote != nil {
			// A session on another host: its state as the host reports it.
			status, machine = s.Remote.Status, "@"+s.Remote.Host
			if s.SpawnedBy != nil && from == "-" {
				from = s.SpawnedBy.SessionID
			}
		} else if s.SpawnedBy != nil && s.SpawnedBy.Host != "" {
			from = s.SpawnedBy.Host + ":" + s.SpawnedBy.SessionID
		}
		rows = append(rows, []string{s.ID, firstNonEmptyStr(termtext.Printable(s.Title), "-"), s.AgentID, status, machine, from, formatTime(s.CreatedAt)})
	}
	printTable(stdout, []string{"ID", "NAME", "AGENT", "STATUS", "MACHINE", "SPAWNED BY", "CREATED"}, rows)
	return exitOK
}

// sessionGet implements `onlybash session get`.
func sessionGet(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("onlybash session get", flag.ContinueOnError)
	var cf commonFlags
	addCommon(fs, &cf)

	code, ok, rest := parseFlags(fs, args, stderr)
	if !ok {
		return code
	}
	if len(rest) != 1 {
		return usageError(stderr, "session get: exactly one session id is required")
	}

	ctx, cancel := signalContext()
	defer cancel()
	s, err := newAPIClient(cf).GetSession(ctx, rest[0])
	if err != nil {
		return fail(stderr, err)
	}
	if cf.json {
		if err := emitJSON(stdout, s); err != nil {
			return fail(stderr, err)
		}
		return exitOK
	}
	st := newStyle(stdout)
	fmt.Fprintf(stdout, "%s  %s\n", st.bold(s.ID), s.Status)
	fmt.Fprintf(stdout, "  agent      %s\n", s.AgentID)
	fmt.Fprintf(stdout, "  machine    %s\n", s.MachineID)
	fmt.Fprintf(stdout, "  runtime    %s\n", s.Runtime)
	fmt.Fprintf(stdout, "  model      %s\n", s.Model)
	if s.SpawnedBy != nil {
		fmt.Fprintf(stdout, "  spawned by %s (task %s)\n", s.SpawnedBy.SessionID, s.SpawnedBy.TaskID)
	}
	fmt.Fprintf(stdout, "  lease      %s\n", formatTime(s.LeaseExpiry))
	fmt.Fprintf(stdout, "  tokens     %d / %d\n", s.Resources.UsedTokens, s.Resources.MaxTokens)
	spend := fmt.Sprintf("$%.4f", s.Resources.UsedCost)
	if s.Resources.UsedCost == 0 && s.Resources.UsedTokens > 0 {
		spend = "price unknown"
	}
	fmt.Fprintf(stdout, "  spend      %s / %s\n", spend, formatBudget(s.Resources.MaxCost))
	return exitOK
}

// sessionClose implements `onlybash session close`.
func sessionClose(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("onlybash session close", flag.ContinueOnError)
	var cf commonFlags
	addCommon(fs, &cf)

	code, ok, rest := parseFlags(fs, args, stderr)
	if !ok {
		return code
	}
	if len(rest) != 1 {
		return usageError(stderr, "session close: exactly one session id is required")
	}

	ctx, cancel := signalContext()
	defer cancel()
	if err := newAPIClient(cf).CloseSession(ctx, rest[0]); err != nil {
		return fail(stderr, err)
	}
	if cf.json {
		_ = emitJSON(stdout, map[string]string{"closed": rest[0]})
		return exitOK
	}
	fmt.Fprintf(stdout, "closed session %s\n", rest[0])
	return exitOK
}

// sessionTranscript implements `onlybash session transcript`.
func sessionTranscript(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("onlybash session transcript", flag.ContinueOnError)
	var cf commonFlags
	addCommon(fs, &cf)

	code, ok, rest := parseFlags(fs, args, stderr)
	if !ok {
		return code
	}
	if len(rest) != 1 {
		return usageError(stderr, "session transcript: exactly one session id is required")
	}

	ctx, cancel := signalContext()
	defer cancel()
	tr, err := newAPIClient(cf).Transcript(ctx, rest[0])
	if err != nil {
		return fail(stderr, err)
	}
	if err := emitJSON(stdout, tr); err != nil {
		return fail(stderr, err)
	}
	return exitOK
}

// compile-time assertions that the types used here stay in sync.
var (
	_ = client.TaskSubmit{}
	_ = core.ModeAdaptive
)
