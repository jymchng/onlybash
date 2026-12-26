package runtime

// A call to an MCP server that takes long moves to the background, as in
// Claude Code: the model goes on, and the result comes as a notification. The
// call is then one of the session's shells, so that it is listed, stopped and
// ended like them.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jymchng/onlybash/internal/crash"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/mcp"
	"github.com/jymchng/onlybash/internal/sandbox"
)

const (
	mcpBackgroundAfter = 2 * time.Minute
	mcpBackgroundKey   = "ONLYBASH_MCP_AUTO_BACKGROUND_MS"

	// A longer result is in a file, and the model hears where and its beginning.
	maxResultInline = 50_000
	longResultStart = 2000
)

// externalCall is one call of an external tool. What it brought is there to
// be read when done is closed.
type externalCall struct {
	sandbox.Executor // Shells only calls Exec

	tool   *ExternalTool
	asker  *serverAsker
	done   chan struct{}
	cancel context.CancelFunc
	from   time.Time

	text     string
	isError  bool
	err      error
	pictures [][]byte

	dir    string // where long results and pictures of a call are kept
	limit  int    // characters of a result that the model gets, before MAX_MCP_OUTPUT_TOKENS
	kept   string // the file of a long result
	notice string // what the model hears of a call in the background
}

func (c *externalCall) run(ctx context.Context, cfg *Config, raw json.RawMessage) {
	defer close(c.done)
	defer func() {
		if v := recover(); v != nil {
			path := cfg.Crashes.Panic("the tool "+c.tool.Schema.Name, v, debug.Stack())
			c.err = errors.New(crash.Sentence("this tool call", path))
		}
	}()
	c.text, c.isError, c.err = c.asker.call(context.WithValue(ctx, picturesKey{}, &c.pictures), c.tool, raw)
}

// backgroundsCallsAfter is how long a call may hold up the turn; 0 for ever.
// Only the main conversation of a person has calls in the background: a
// subagent and a run of print mode end with their answer.
func backgroundsCallsAfter(cfg *Config) time.Duration {
	if cfg.Shells == nil || cfg.Session == nil || cfg.Task == nil || cfg.Task.ParentTaskID != "" || cfg.Fork != nil ||
		cfg.Task.Metadata["interactive"] != "true" || envvar.Truthy("ONLYBASH_DISABLE_BACKGROUND_TASKS") {
		return 0
	}
	if d, ok := envvar.Millis(mcpBackgroundKey); ok {
		return max(0, d)
	}
	return mcpBackgroundAfter
}

// attended reports whether the call is of the conversation that somebody has
// open in a terminal: not of a subagent, -p or a session in the background.
func attended(cfg *Config) bool {
	return cfg.Task != nil && cfg.Task.ParentTaskID == "" && cfg.Fork == nil && taskFlag(cfg, "interactive") && !taskFlag(cfg, UnattendedKey)
}

// callExternal calls x. moved is what the model gets instead of the result
// when the call went to the background.
func (e *EngineImpl) callExternal(ctx context.Context, cfg *Config, ws *Workspace, x *ExternalTool, raw json.RawMessage) (c *externalCall, moved *toolResult) {
	c = &externalCall{tool: x, asker: &serverAsker{server: x.Server, show: permissionPrompt(cfg), e: e, cfg: cfg, signIn: attended(cfg)}, done: make(chan struct{}), from: time.Now(),
		dir: toolOutputDir(ws), limit: min(maxResultInline, e.toolOutputBudget(cfg))}
	after := backgroundsCallsAfter(cfg)
	if after == 0 {
		c.run(ctx, cfg, raw)
		return c, nil
	}
	own, cancel := context.WithCancel(context.WithoutCancel(ctx))
	c.cancel = cancel
	go c.run(own, cfg, raw)
	timer := time.NewTimer(after)
	defer timer.Stop()
	for {
		select {
		case <-c.done:
			cancel()
			return c, nil
		case <-ctx.Done():
			cancel()
			<-c.done
			return c, nil
		case <-timer.C:
			if !c.asker.leave() { // the person is about to answer the server
				timer.Reset(time.Second)
				continue
			}
		}
		break
	}
	id := toolCallIDFrom(ctx)
	sh := cfg.Shells.startWatched(cfg.Session.ID, cfg.Task.ID, id, x.Server+" - "+x.Tool, c,
		sandbox.ExecRequest{Command: x.Schema.Name + " " + string(raw)}, true, nil, "", 0)
	if ctx.Err() != nil { // who stopped the turn may have looked for it before
		cfg.Shells.markNotified(sh.info.ID)
		cfg.Shells.Kill(sh.info.ID)
		c.err = ctx.Err()
		return c, nil
	}
	return c, &toolResult{Data: map[string]any{
		"server": x.Server, "shell_id": sh.info.ID, "background": true,
		"message": fmt.Sprintf("The call takes longer than %s and goes on in the background with ID: %s. Its result arrives as a task notification: do not wait for it or call the tool again for the same; carry on, or end your turn. kill_shell stops it.", after, sh.info.ID),
	}}
}

// Exec waits for the call, which runs already.
func (c *externalCall) Exec(ctx context.Context, req sandbox.ExecRequest) (*sandbox.ExecResult, error) {
	defer c.cancel()
	select {
	case <-c.done:
	case <-ctx.Done():
		c.cancel()
		<-c.done
		return nil, ctx.Err()
	}
	res := &sandbox.ExecResult{}
	text, head := c.text, "Its result:"
	if c.err != nil {
		text = c.err.Error()
	}
	if c.err != nil || c.isError {
		res.ExitCode, head = 1, "It failed:"
	}
	_, _ = req.Output.Write([]byte(text)) // for shell_output and /tasks
	text = c.fitted(text)
	for i, data := range c.pictures[:min(len(c.pictures), maxSentImages)] {
		text += "\n" + c.leavePicture(i, data)
	}
	c.pictures = nil
	if c.asker.said != "" {
		text += "\n" + c.asker.said
	}
	c.notice = head + "\n" + text
	c.text = ""
	return res, nil
}

// fitted is a result as the model gets it: whole, or when it is long its
// beginning and the file that has all of it.
func (c *externalCall) fitted(text string) string {
	limit := c.limit
	if c.tool.MaxResult > 0 {
		limit = c.tool.MaxResult
	}
	if c.tool.MaxResult == 0 || len(c.pictures) > 0 {
		limit = min(limit, mcp.OutputLimit())
	}
	n := utf8.RuneCountInString(text)
	if n <= limit {
		return text
	}
	path, err := c.keep("mcp-*.log", []byte(text))
	if err != nil {
		return truncateBytes(text, limit) + fmt.Sprintf("\n... [the result has %d characters and could not be kept in a file: %v] ...", n, err)
	}
	c.kept = path
	return fmt.Sprintf("All %d characters of the result are in %s; read it with offset/limit or search it. It begins:\n%s\n...", n, path, truncateBytes(text, longResultStart))
}

// keep writes a file of the conversation, for its owner only.
func (c *externalCall) keep(pattern string, data []byte) (string, error) {
	if c.dir == "" {
		return "", errors.New("the conversation has no folder")
	}
	if err := os.MkdirAll(c.dir, 0o700); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(c.dir, pattern)
	if err != nil {
		return "", err
	}
	_, err = f.Write(data)
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		_ = os.Remove(f.Name()) // a part would pass for the whole
	}
	return filepath.ToSlash(f.Name()), err
}

// leavePicture puts a picture where view_image may open it: a notification is
// text.
func (c *externalCall) leavePicture(i int, data []byte) string {
	kind, ok := strings.CutPrefix(imageKind(data), "image/")
	if !ok {
		return "A picture of the result cannot be shown."
	}
	path, err := c.keep(fmt.Sprintf("mcp-%d-*.%s", i+1, kind), data)
	if err != nil {
		return "A picture of the result could not be kept: " + err.Error()
	}
	return "A picture of the result is in " + path + "; view_image opens it."
}

// callNotice is what the model hears of the end of a call in the background.
func callNotice(s *ShellInfo, c *externalCall) string {
	if s.State == ShellKilled || c.notice == "" {
		return fmt.Sprintf("MCP call %q (%s) was stopped by the user. The server may still finish the work.", s.Title(), s.ID)
	}
	return fmt.Sprintf("MCP call %q (%s) ended. %s", s.Title(), s.ID, c.notice)
}
