package main

// onlybash msg / onlybash sockets: talk to a session through its control
// socket (internal/ctlsock), the way Codex, Claude Code or a script on this
// machine reaches an OnlyBash session directly.

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/ctlsock"
)

func init() {
	subcommands["msg"] = runMsg
	subcommands["sockets"] = runSockets
	simpleHelp["sockets"] = "List sessions with their control sockets (uds:…) and whether each is open."
}

// runMsg is `onlybash msg <session|uds:path> [message]`.
func runMsg(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("onlybash msg [--wait] [--from NAME] <session id|name|uds:/path.sock> [message]", flag.ContinueOnError)
	var cf commonFlags
	addCommon(fs, &cf)
	wait := fs.Bool("wait", false, "wait for the turn that handles the message and print its answer")
	from := fs.String("from", "", "sender name the session sees (default: $ONLYBASH_MSG_FROM, or \"a script\")")
	replyTo := fs.String("reply-to", "", "uds: address the session should send replies to")
	timeout := fs.Duration("timeout", 10*time.Minute, "how long --wait waits")
	status := fs.Bool("status", false, "print the session's status instead of sending a message")
	code, ok, rest := parseFlags(fs, args, stderr)
	if !ok {
		return code
	}
	if len(rest) == 0 {
		return usageError(stderr, "expected a session id, name or uds: address")
	}
	ctx, cancel := signalContext()
	defer cancel()
	path, err := socketFor(ctx, cf, rest[0])
	if err != nil {
		return fail(stderr, err)
	}
	if *status {
		resp, err := ctlsock.Call(ctx, path, ctlsock.Request{Op: "status"})
		if err != nil {
			return fail(stderr, err)
		}
		if cf.json {
			_ = emitJSON(stdout, resp)
			return exitOK
		}
		fmt.Fprintf(stdout, "session:    %s\ntitle:      %s\nstate:      %s\nagent:      %s\nmodel:      %s\nworkspace:  %s\npermission: %s\nsocket:     uds:%s\n",
			resp.SessionID, resp.Title, resp.State, resp.Agent, resp.Model, resp.Workspace, resp.PermissionMode, path)
		return exitOK
	}
	message := strings.Join(rest[1:], " ")
	if message == "" {
		if fi, err := os.Stdin.Stat(); err == nil && fi.Mode()&os.ModeCharDevice == 0 {
			b, err := io.ReadAll(os.Stdin)
			if err != nil {
				return fail(stderr, err)
			}
			message = strings.TrimSpace(string(b))
		}
	}
	if message == "" {
		return usageError(stderr, "expected a message (as arguments or on stdin)")
	}
	name := *from
	if name == "" {
		name = os.Getenv("ONLYBASH_MSG_FROM")
	}
	if name == "" {
		name = "a script"
	}
	req := ctlsock.Request{Op: "send", Message: message, From: name, ReplyTo: *replyTo, Wait: *wait}
	if *wait {
		req.TimeoutSec = int(timeout.Seconds())
		var c context.CancelFunc
		ctx, c = context.WithTimeout(ctx, *timeout+30*time.Second)
		defer c()
	}
	resp, err := ctlsock.Call(ctx, path, req)
	if cf.json && resp != nil {
		_ = emitJSON(stdout, resp)
		if err != nil {
			return exitError
		}
		return exitOK
	}
	if err != nil {
		return fail(stderr, err)
	}
	if *wait {
		fmt.Fprintln(stdout, resp.Output)
		return exitOK
	}
	fmt.Fprintf(stdout, "%s: message %s (task %s)\n", resp.SessionID, resp.Status, resp.TaskID)
	return exitOK
}

// socketFor resolves a session id, part of a session's name, or a uds:
// address to a socket path; for a session it makes sure the daemon runs and
// waits briefly for the socket to open.
func socketFor(ctx context.Context, cf commonFlags, target string) (string, error) {
	if path, ok := ctlsock.ParseAddress(target); ok {
		return path, nil
	}
	c := newAPIClient(cf) // starts the per-user daemon when none runs
	sess, err := resolveAttachment(ctx, c, target)
	if err != nil {
		return "", err
	}
	path := ctlsock.PathFor(sess.ID)
	deadline := time.Now().Add(8 * time.Second)
	for {
		if _, err := os.Stat(path); err == nil {
			return path, nil
		}
		if time.Now().After(deadline) {
			return "", fmt.Errorf("session %s has no control socket at %s (is the daemon's ONLYBASH_CONTROL_SOCKETS off, or the session among the 256 newest?)", sess.ID, path)
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
}

// runSockets is `onlybash sockets`: every session with its socket.
func runSockets(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("onlybash sockets", flag.ContinueOnError)
	var cf commonFlags
	addCommon(fs, &cf)
	code, ok, _ := parseFlags(fs, args, stderr)
	if !ok {
		return code
	}
	ctx, cancel := signalContext()
	defer cancel()
	sessions, err := newAPIClient(cf).ListSessions(ctx, nil)
	if err != nil {
		return fail(stderr, err)
	}
	sort.Slice(sessions, func(i, j int) bool { return sessions[i].UpdatedAt.After(sessions[j].UpdatedAt) })
	type row struct {
		SessionID string `json:"session_id"`
		Title     string `json:"title,omitempty"`
		Socket    string `json:"socket"`
		Open      bool   `json:"open"`
	}
	var rows []row
	for _, s := range sessions {
		path := ctlsock.PathFor(s.ID)
		_, statErr := os.Stat(path)
		rows = append(rows, row{SessionID: s.ID, Title: s.Title, Socket: ctlsock.Address(path), Open: statErr == nil})
	}
	if cf.json {
		_ = emitJSON(stdout, map[string]any{"sockets": rows, "dir": ctlsock.Dir()})
		return exitOK
	}
	if len(rows) == 0 {
		fmt.Fprintln(stdout, "no sessions yet")
		return exitOK
	}
	for _, r := range rows {
		state := "open"
		if !r.Open {
			state = "closed"
		}
		title := r.Title
		if title == "" {
			title = "-"
		}
		fmt.Fprintf(stdout, "%-30s %-6s %s  %s\n", r.SessionID, state, r.Socket, title)
	}
	return exitOK
}
