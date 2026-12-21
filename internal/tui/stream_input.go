package tui

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/jymchng/onlybash/internal/client"
)

// runStreamInput is --input-format stream-json: every stdin line is a user
// message ({"type":"user","message":{"role":"user","content":...}}), run as
// one turn of the same session, each printed as stream-json.
func runStreamInput(ctx context.Context, opts Options, in io.Reader) error {
	if opts.Client == nil {
		return fmt.Errorf("no API client configured")
	}
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 64<<10), 16<<20)
	first, failed := true, false
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		text, err := userMessageText(line)
		if err != nil {
			return err
		}
		opts.replay = nil
		if opts.ReplayUserMessages && text != "" {
			var raw map[string]any
			if json.Unmarshal([]byte(line), &raw) == nil {
				opts.replay = raw
			}
		}
		if text == "" {
			continue
		}
		execution := opts.turnExecution()
		ref, err := opts.Client.SubmitTask(ctx, opts.AgentID, client.TaskSubmit{
			Input: text, SessionID: opts.SessionID, Execution: &execution, Metadata: taskMetadata(opts),
		}, "")
		if err != nil {
			return err
		}
		stream, stop := followStream(ctx, opts.Client, ref.TaskID)
		sid, perr := printJSONTurn(ctx, opts, ref.TaskID, stream, first)
		stop()
		first = false
		if sid != "" {
			opts.SessionID = sid // the next message continues this session
		}
		if errors.Is(perr, ErrPrintFailed) {
			failed = true
			continue
		}
		if perr != nil {
			return perr
		}
	}
	if err := sc.Err(); err != nil {
		return err
	}
	if failed {
		return ErrPrintFailed
	}
	return nil
}

// userMessageText reads a stream-json user line: content is a string or a
// list of parts whose text parts are joined.
func userMessageText(line string) (string, error) {
	var msg struct {
		Type    string `json:"type"`
		Message struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"message"`
	}
	if err := json.Unmarshal([]byte(line), &msg); err != nil {
		return "", fmt.Errorf("stream-json input: %v", err)
	}
	if msg.Type != "user" {
		return "", nil // other kinds (control messages) are not turns
	}
	var s string
	if json.Unmarshal(msg.Message.Content, &s) == nil {
		return strings.TrimSpace(s), nil
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(msg.Message.Content, &parts); err != nil {
		return "", fmt.Errorf("stream-json input: content must be a string or a list of parts")
	}
	var b strings.Builder
	for _, p := range parts {
		if p.Type == "text" {
			if b.Len() > 0 {
				b.WriteString("\n")
			}
			b.WriteString(p.Text)
		}
	}
	return strings.TrimSpace(b.String()), nil
}
