package hooks

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var updateContract = flag.Bool("update-contract", false, "rewrite testdata/contract.golden")

// What a hook reads on stdin is a contract (docs/programs.md): this file shows
// each change of it in review.
func TestContractOfHookInput(t *testing.T) {
	r := &Runner{cwd: "/work"}
	base := Request{SessionID: "ses_1", TaskID: "tsk_1", TranscriptPath: "/work/t.jsonl", PermissionMode: "manual", Model: "big-1"}
	var b bytes.Buffer
	add := func(name string, change func(*Request)) {
		req := base
		change(&req)
		var doc bytes.Buffer
		if err := json.Indent(&doc, r.document(req), "", "  "); err != nil {
			t.Fatal(err)
		}
		b.WriteString("== " + name + "\n" + strings.TrimSpace(doc.String()) + "\n")
	}
	add("PreToolUse with everything that is not always there", func(q *Request) {
		q.Event, q.Tool, q.ToolCallID, q.Input = PreToolUse, "bash", "call_1", json.RawMessage(`{"command":"ls","timeout_seconds":5}`)
		q.AgentID, q.AgentType, q.Effort, q.ContextWindow, q.Scratchpad = "agt_1", "Explore", "high", 200000, "/work/scratch"
	})
	for _, c := range [][2]string{
		{"read", `{"path":"a.txt","offset":2,"limit":3}`},
		{"write", `{"path":"a.txt","content":"x"}`},
		{"edit", `{"path":"a.txt","old_string":"x","new_string":"y","replace_all":true}`},
		{"glob", `{"pattern":"*.go"}`},
		{"grep", `{"pattern":"x","path":"."}`},
		{"web_fetch", `{"url":"https://example.com","prompt":"what"}`},
		{"task", `{"description":"look","prompt":"look around","subagent_type":"Explore"}`},
		{"mcp__files__list", `{"dir":"."}`},
	} {
		add("PreToolUse "+c[0], func(q *Request) {
			q.Event, q.Tool, q.ToolCallID, q.Input = PreToolUse, c[0], "call_1", json.RawMessage(c[1])
		})
	}
	for _, ev := range []string{PostToolUse, PostToolUseFailure, PermissionRequest, PermissionDenied, UserPromptSubmit, UserPromptExpansion, PreCompact, PostCompact,
		InstructionsLoaded, ConfigChange, DirectoryAdded, Interrupt, Stop, SubagentStop, Setup, SessionStart, SessionEnd, StopFailure, Notification} {
		add(ev, func(q *Request) {
			q.Event, q.Kind, q.Reason, q.Error = ev, "KIND", "REASON", "ERROR"
			q.Prompt, q.LastMessage, q.Summary, q.Message, q.Instructions, q.SessionTitle = "PROMPT", "LAST", "SUMMARY", "MESSAGE", "INSTRUCTIONS", "TITLE"
			q.StopActive, q.SinceResponse, q.ContextTokens, q.DurationMS = true, 60, 1000, 7
			q.Tool, q.ToolCallID, q.Input, q.Response = "bash", "call_1", json.RawMessage(`{"command":"ls"}`), map[string]any{"stdout": "a.txt"}
		})
	}
	path := filepath.Join("testdata", "contract.golden")
	if *updateContract {
		_ = os.MkdirAll("testdata", 0o755)
		if err := os.WriteFile(path, b.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if want := strings.ReplaceAll(string(want), "\r\n", "\n"); b.String() != want {
		t.Errorf("hooks read something else now (docs/programs.md says what may change); -update-contract rewrites %s\n--- got\n%s\n--- want\n%s", path, b.String(), want)
	}
}
