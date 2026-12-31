package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/model"
)

// Card #P129: these prompts of -p are done without a request to the model, and
// hold for the conversation that --resume names.
func TestCommandsAsThePromptOfPrint(t *testing.T) {
	fake := model.NewFake([]model.FakeTurn{{Text: "hello"}})
	c, url, sid := goalFlowServer(t, fake)
	ctx := context.Background()
	on := func(args ...string) (int, string, string) {
		return run(append([]string{"--server", url, "--provider", "fake", "--model", "fake-1"}, args...)...)
	}

	for prompt, want := range map[string]string{
		"/model fake-2":       "Model set to fake-2 (fake) for this conversation.\n",
		"/rename  The parser": "Session renamed to: The parser.\n",
		"/mcp":                "No MCP servers configured.\n",
	} {
		if code, out, errOut := on("-r", sid, "-p", prompt); code != exitOK || out != want {
			t.Errorf("%s: %d %q %q", prompt, code, out, errOut)
		}
	}
	if s, err := c.GetSession(ctx, sid); err != nil || s.Model != "fake-2" || s.Title != "The parser" {
		t.Errorf("%+v %v", s, err)
	}
	for prompt, want := range map[string]string{
		"/theme":                "/theme is a command of the terminal",
		"/clear":                "/clear is a command of the terminal",
		"/effort hihg":          `Unknown effort level "hihg". Did you mean high?`,
		"/effort max":           "--effort max",
		"/config permissions=1": "settings of its own",
		"/mcp approve x":        "takes no argument",
	} {
		if code, out, errOut := on("-r", sid, "-p", prompt); code == exitOK || out != "" || !strings.Contains(errOut, want) {
			t.Errorf("%s: %d %q %q", prompt, code, out, errOut)
		}
	}

	// A new conversation is named, and --resume goes on with it.
	code, out, errOut := on("-p", "--output-format", "json", "/model fake-3")
	var line map[string]any
	if err := json.Unmarshal([]byte(out), &line); err != nil || code != exitOK || line["is_error"] != false || line["num_turns"] != 0.0 {
		t.Fatalf("%d %q %q %v", code, out, errOut, err)
	}
	id, _ := line["session_id"].(string)
	if s, err := c.GetSession(ctx, id); err != nil || s.Model != "fake-3" {
		t.Errorf("%+v %v", s, err)
	}
	if code, out, _ := on("-p", "--output-format", "json", "/theme"); code == exitOK || !strings.Contains(out, `"is_error":true`) {
		t.Errorf("%d %q", code, out)
	}
	if code, _, errOut := on("-p", "--no-session-persistence", "/rename x"); code == exitOK || !strings.Contains(errOut, "no conversation to change") {
		t.Errorf("%d %q", code, errOut)
	}
	if n := len(fake.Requests()); n != 0 {
		t.Fatalf("%d requests to the model", n)
	}
	if code, out, errOut := on("-r", id, "-p", "hi"); code != exitOK || out != "hello\n" || fake.Requests()[0].Model != "fake-3" {
		t.Errorf("%d %q %q", code, out, errOut)
	}
	// Without slash commands it is a text like any other.
	if on("-p", "--disable-slash-commands", "/theme"); len(fake.Requests()) != 2 {
		t.Errorf("%d requests", len(fake.Requests()))
	}
}
