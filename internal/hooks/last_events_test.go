package hooks

import (
	"context"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

// Card #436: the last events, with their input, their matcher and their answers.
func TestLastEvents(t *testing.T) {
	say := func(event, fields string) string {
		return `echo '{"hookSpecificOutput":{"hookEventName":"` + event + `",` + fields + `}}'`
	}
	more := map[string]any{"mcp_server_name": "git", "message": "Which?"}
	for name, c := range map[string]struct {
		event, kind, matcher, cmd string
		want                      Outcome
	}{
		"idle blocked":          {TeammateIdle, "", "", "echo build it >&2; exit 2", Outcome{Decision: Block, Reason: "build it"}},
		"idle decision":         {TeammateIdle, "", "", `echo '{"decision":"block","reason":"go on"}'`, Outcome{Decision: Block, Reason: "go on"}},
		"idle stop":             {TeammateIdle, "", "", `echo '{"continue":false,"stopReason":"enough"}'`, Outcome{Stop: true, StopReason: "enough"}},
		"folder cannot block":   {DirectoryAdded, "slash_command", "slash_command", "exit 2", Outcome{}},
		"folder cannot decide":  {DirectoryAdded, "slash_command", "", `echo '{"decision":"block"}'`, Outcome{}},
		"accept":                {Elicitation, "git", "git", say(Elicitation, `"action":"accept","content":{"b":"main"}`), Outcome{Action: "accept", Content: map[string]any{"b": "main"}}},
		"cancel":                {Elicitation, "git", "", say(Elicitation, `"action":"cancel"`), Outcome{Action: "cancel"}},
		"exit 2":                {Elicitation, "git", "", say(Elicitation, `"action":"accept"`) + "; echo no >&2; exit 2", Outcome{Decision: Block, Reason: "no"}},
		"exit 1":                {Elicitation, "git", "", say(Elicitation, `"action":"accept"`) + "; exit 1", Outcome{Failed: "x"}},
		"result declined":       {ElicitationResult, "git", "", say(ElicitationResult, `"action":"decline"`), Outcome{Decision: Block, Action: "decline", Reason: "a ElicitationResult hook gave no reason"}},
		"block beats an action": {ElicitationResult, "git", "", `echo '{"decision":"block","reason":"r","hookSpecificOutput":{"hookEventName":"ElicitationResult","action":"accept"}}'`, Outcome{Decision: Block, Action: "accept", Reason: "r"}},
		"unknown action":        {Elicitation, "git", "", say(Elicitation, `"action":"maybe"`), Outcome{Failed: "x"}},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			var l log
			r := w.ready(hook(c.event, c.matcher, command("cat > in.json; "+c.cmd)))
			if c.matcher != "" && r.Matches(c.event, "another", nil) {
				t.Error("the matcher does not hold")
			}
			out := r.Run(context.Background(), Request{Event: c.event, Kind: c.kind, More: more}, l.emit)
			if out.Failed != "" {
				out.Failed = "x"
			}
			if !reflect.DeepEqual(out, c.want) {
				t.Errorf("%+v, want %+v; %v", out, c.want, l.events)
			}
			data, _ := os.ReadFile(w.project + "/in.json")
			got := map[string]any{}
			if err := json.Unmarshal(data, &got); err != nil || got["hook_event_name"] != c.event || got["message"] != "Which?" || c.event == DirectoryAdded && got["source"] != c.kind {
				t.Errorf("%v %s", err, data)
			}
			if name == "folder cannot block" && !strings.Contains(l.outcome(), "error") {
				t.Errorf("outcome %s", l.outcome())
			}
		})
	}
}

// A hook that must answer a server's question declines it when it fails, and an
// older approval covers none of these events.
func TestLastEventsApprovalAndFailure(t *testing.T) {
	w := newWorld(t)
	out := w.ready(hook(Elicitation, "", command("exit 3")+`,"onFailure":"block"`)).Run(context.Background(), Request{Event: Elicitation, Kind: "git"}, new(log).emit)
	if out.Decision != Block {
		t.Errorf("%+v", out)
	}
	for _, event := range []string{TeammateIdle, DirectoryAdded, Elicitation, ElicitationResult} {
		h := Handler{Event: event, Type: "command", Async: true, OnFailure: "continue"}
		if h.version() != 16 || h.newKind() != event {
			t.Errorf("%s: %d %s", event, h.version(), h.newKind())
		}
	}
	if h := (Handler{Event: MessageDisplay, Type: "command"}); h.version() != 18 || h.newKind() != MessageDisplay || h.timeout() != 10*time.Second {
		t.Errorf("%d %s %s", h.version(), h.newKind(), h.timeout())
	}
}

// Card #512: a MessageDisplay hook changes how a text looks and nothing else.
func TestMessageDisplayAnswers(t *testing.T) {
	for script, want := range map[string]string{
		`echo '{"hookSpecificOutput":{"hookEventName":"MessageDisplay","displayContent":"X"}}'`:                       "X",
		`echo '{"hookSpecificOutput":{"displayContent":""},"systemMessage":"m","continue":false,"decision":"block"}'`: "",
		`echo '{"hookSpecificOutput":{"displayContent":"X"}}'; exit 2`:                                                "none",
		`echo '{"hookSpecificOutput":{"displayContent":"X"}}' | tr -d '}'`:                                            "none",
		`echo '{"hookSpecificOutput":{"displayContent":7}}'`:                                                          "none",
		`exit 1`:     "none",
		`echo plain`: "none",
		`sleep 5`:    "none",
		`grep -q '"delta":"a\\n","final":true,"hook_event_name":"MessageDisplay","index":3' && echo '{"hookSpecificOutput":{"displayContent":"read"}}'`: "read",
	} {
		w := newWorld(t)
		out := w.ready(hook(MessageDisplay, "Bash", command(script)+`,"timeout":1`)).
			Run(context.Background(), Request{Event: MessageDisplay, More: map[string]any{"delta": "a\n", "final": true, "index": 3}}, new(log).emit)
		got := "none"
		if out.Display != nil {
			got = *out.Display
		}
		if got != want || out.Decision != None || out.Stop || len(out.Context) > 0 {
			t.Errorf("%s: %q, want %q; %+v", script, got, want, out)
		}
	}
}
