// Package ctlsock is a session's control socket: a Unix domain socket per
// OnlyBash session through which other agents on this machine (Codex, Claude
// Code, other OnlyBash sessions, scripts) talk to that session directly.
//
// Where: $XDG_RUNTIME_DIR/onlybash/<session-id>.sock when XDG_RUNTIME_DIR is
// set, otherwise /tmp/onlybash-socks-<uid>/<session-id>.sock, on Windows in
// the temporary folder, or ~/.obs when the path of that is too long
// (ONLYBASH_SOCKET_DIR overrides both). The folder is 0700 and each socket
// 0600; on Linux the server also refuses a peer whose uid is not its own.
//
// Wire format: newline-delimited JSON, one request per line, one response
// per line, on the same connection (several requests may follow each other).
// A line that is not a JSON object is taken as {"op":"send","message":line}.
//
//	{"op":"send","message":"…","from":"codex","reply_to":"uds:/path.sock","wait":true,"timeout_sec":600}
//	→ {"ok":true,"session_id":"ses_…","status":"started","task_id":"tsk_…","output":"…"}
//	{"op":"status"} → {"ok":true,"session_id":"…","title":"…","state":"idle",…}
//	{"op":"ping"}   → {"ok":true,"session_id":"…"}
//	{"op":"workflow"} → {"ok":true,"session_id":"…","workflow":{"phase":"implement_goal","goal_index":3,"goal_count":7,…}}
//
// See docs/control-socket.md.
package ctlsock

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/errs"
)

// Scheme prefixes a socket address ("uds:/tmp/onlybash-socks-1000/ses_x.sock"),
// as Claude Code writes the address of a local session.
const Scheme = "uds:"

// Request is one line a client sends.
type Request struct {
	_ [0]func()
	// Op is "send" (default when Message is set), "status", "workflow" or
	// "ping".
	Op string `json:"op"`
	// Message is the text for the session (op send).
	Message string `json:"message,omitempty"`
	// From names the sender as the session sees it ("codex", "claude code",
	// "session \"build\""); empty is "another agent".
	From string `json:"from,omitempty"`
	// ReplyTo is where the sender takes replies (a uds: address); the
	// session is told to answer there with send_message.
	ReplyTo string `json:"reply_to,omitempty"`
	// Wait keeps the connection until the turn that handles the message has
	// finished and returns its answer in Output.
	Wait bool `json:"wait,omitempty"`
	// Mode is the permission mode of the agent that sends: the turn for its
	// message is in no looser one. Empty when the sender has none.
	Mode string `json:"permission_mode,omitempty"`
	// FromProgram says that a command, a hook or an MCP server of OnlyBash
	// started the sender. The daemon looks for itself where it can.
	FromProgram bool `json:"from_program,omitempty"`
	// TimeoutSec bounds Wait (default 600).
	TimeoutSec int `json:"timeout_sec,omitempty"`
}

// Response is the server's answer to one request.
type Response struct {
	_         [0]func()
	OK        bool   `json:"ok"`
	Error     string `json:"error,omitempty"`
	SessionID string `json:"session_id,omitempty"`
	// Status (op send) is "queued" (the session is working and reads the
	// message before its next model call) or "started" (it was idle; a turn
	// started to handle it).
	Status string `json:"status,omitempty"`
	TaskID string `json:"task_id,omitempty"`
	// Output (send with wait) is the answer of the turn that handled the
	// message; State its final task state.
	Output string `json:"output,omitempty"`
	State  string `json:"state,omitempty"`
	// Status fields (op status).
	Title          string `json:"title,omitempty"`
	Agent          string `json:"agent,omitempty"`
	Model          string `json:"model,omitempty"`
	Workspace      string `json:"workspace,omitempty"`
	PermissionMode string `json:"permission_mode,omitempty"`
	Socket         string `json:"socket,omitempty"`
	// Workflow (op workflow) is the session's active workflow run, nil
	// when it has none.
	Workflow *WorkflowStatus `json:"workflow,omitempty"`
}

// WorkflowStatus summarizes a session's active workflow run (PRD-024 §5):
// read-only; changes go through the HTTP API.
type WorkflowStatus struct {
	_           [0]func()
	RunID       string `json:"workflow_run_id"`
	Workflow    string `json:"workflow"`
	State       string `json:"state"`
	PauseReason string `json:"pause_reason,omitempty"`
	Intent      string `json:"intent"`
	Phase       string `json:"phase"`
	Attempt     int    `json:"attempt"`
	// GoalIndex is the active goal's 1-based position, 0 outside a goal.
	GoalIndex int `json:"goal_index,omitempty"`
	GoalCount int `json:"goal_count"`
	Verified  int `json:"verified"`
}

// Dir is the folder that holds this user's session sockets.
func Dir() string {
	if d := os.Getenv("ONLYBASH_SOCKET_DIR"); d != "" {
		return d
	}
	if d := os.Getenv("XDG_RUNTIME_DIR"); d != "" {
		return filepath.Join(d, "onlybash")
	}
	short := "/tmp"
	if runtime.GOOS == "windows" {
		if home, err := os.UserHomeDir(); err == nil {
			short = home
		}
	}
	return socketDir(os.TempDir(), short, os.Getuid())
}

// socketDir is the folder in temp, or in short when the paths of sockets would
// be too long there: they stop at 103 characters on macOS and at 107 on Linux
// and Windows, and "/ses_….sock" takes 34.
func socketDir(temp, short string, uid int) string {
	name := fmt.Sprintf("onlybash-socks-%d", uid)
	dir := filepath.Join(temp, name)
	if uid < 0 { // Windows, where a home folder is one user's
		name = ".obs"
	}
	if other := filepath.Join(short, name); len(dir) > 69 && len(other) < len(dir) {
		return other
	}
	return dir
}

// PathFor is the socket path of a session.
func PathFor(sessionID string) string {
	return filepath.Join(Dir(), sessionID+".sock")
}

// Address is the uds: address of a socket path.
func Address(path string) string { return Scheme + path }

// ParseAddress returns the socket path an address names: "uds:/p.sock" or
// an absolute path ending in .sock. ok is false for anything else.
func ParseAddress(s string) (path string, ok bool) {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, Scheme)
	if filepath.IsAbs(s) && strings.HasSuffix(s, ".sock") {
		return filepath.Clean(s), true
	}
	return "", false
}

// EnsureDir creates the socket folder, private to this user.
func EnsureDir() (string, error) {
	dir := Dir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	fi, err := os.Lstat(dir)
	if err != nil {
		return "", err
	}
	if !fi.IsDir() {
		return "", errs.Errorf("control sockets: %s is not a folder", dir)
	}
	if fi.Mode().Perm()&0o077 != 0 {
		if err := os.Chmod(dir, 0o700); err != nil {
			return "", errs.Errorf("control sockets: %s is open to other users and cannot be made private: %w", dir, err)
		}
	}
	return dir, nil
}

// Call sends one request to the socket at path and reads its response.
func Call(ctx context.Context, path string, req Request) (*Response, error) {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "unix", path)
	if err != nil {
		return nil, errs.Errorf("connect %s: %w", path, err)
	}
	defer conn.Close()
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Now()) })
	defer stop()
	b, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	if _, err := conn.Write(append(b, '\n')); err != nil {
		return nil, err
	}
	sc := bufio.NewScanner(conn)
	sc.Buffer(make([]byte, 64<<10), MaxLine)
	if !sc.Scan() {
		if err := sc.Err(); err != nil {
			return nil, err
		}
		return nil, errors.New("the session closed the connection without answering")
	}
	var resp Response
	if err := json.Unmarshal(sc.Bytes(), &resp); err != nil {
		return nil, errs.Errorf("bad answer from %s: %w", path, err)
	}
	if !resp.OK && resp.Error != "" {
		return &resp, errors.New(resp.Error)
	}
	return &resp, nil
}

// MaxLine bounds one request or response line (4 MiB).
const MaxLine = 4 << 20

// ParseRequest reads one request line: a JSON object, or plain text taken
// as a message.
func ParseRequest(line []byte) Request {
	trimmed := strings.TrimSpace(string(line))
	var req Request
	if strings.HasPrefix(trimmed, "{") && json.Unmarshal([]byte(trimmed), &req) == nil {
		if req.Op == "" && req.Message != "" {
			req.Op = "send"
		}
		return req
	}
	return Request{Op: "send", Message: trimmed}
}
