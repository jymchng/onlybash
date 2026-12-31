package web

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
)

func lastSaid(req model.Request) string {
	for i := len(req.Messages) - 1; i >= 0; i-- {
		if req.Messages[i].Role == model.RoleUser {
			return req.Messages[i].Content
		}
	}
	return ""
}

// The commands of a conversation: the terminal's, what is for the terminal
// only, and the person's own, which one sends as a message.
func TestCommands(t *testing.T) {
	var mu sync.Mutex
	var got []string
	l := newLab(t, func(_ context.Context, req model.Request) model.Message {
		mu.Lock()
		defer mu.Unlock()
		got = append(got, lastSaid(req))
		return say("fine")
	})
	l.web.o.Commands = []Command{{Name: "/compact", Does: "Summarise", Hint: "[instructions]"}, {Name: "/clear", Aliases: []string{"/new"}}, {Name: "/permissions"}, {Name: "/diff"}}
	l.write(filepath.Join(l.dir, ".onlybash", "commands", "greet.md"), "---\ndescription: Says hello\nargument-hint: <name>\n---\nGreet $ARGUMENTS warmly.")
	l.write(filepath.Join(l.dir, ".onlybash", "commands", "diff.md"), "My own diff.")
	b := l.browser()
	k := l.over(l.turn("hello", core.PermManual, nil).ID)
	list := func(session, query string) (act map[string]string, off bool) {
		t.Helper()
		st, body := b.do("GET", "/web/sessions/"+session+"/commands"+query, nil, nil)
		var in struct {
			Commands []offered
			Off      bool
			Problem  string
		}
		if st != 200 || json.Unmarshal([]byte(body), &in) != nil || in.Problem != "" {
			t.Fatalf("%d %s", st, body)
		}
		act = map[string]string{}
		for _, c := range in.Commands {
			if act[c.Name] != "" {
				t.Errorf("%s is there twice", c.Name)
			}
			act[c.Name] = c.Act
			if c.Name == "/greet" && (c.Does != "Says hello" || c.Hint != "<name>") {
				t.Errorf("%+v", c)
			}
		}
		return act, in.Off
	}
	act, _ := list(k.SessionID, "")
	for name, want := range map[string]string{"/compact": "compact", "/clear": "new", "/permissions": "terminal", "/greet": "send", "/diff": "send"} {
		if act[name] != want {
			t.Errorf("%s: %q, not %q", name, act[name], want)
		}
	}
	st, body := b.do("POST", "/web/sessions/"+k.SessionID+"/send", map[string]any{"id": "greet-0001", "text": "/greet Ada"}, nil)
	var out sent
	if st != 202 || json.Unmarshal([]byte(body), &out) != nil {
		t.Fatalf("%d %s", st, body)
	}
	if k := l.over(out.TaskID); k.State != core.TaskCompleted {
		t.Errorf("%s: %s", k.State, k.Error)
	}
	mu.Lock()
	if !slices.ContainsFunc(got, func(s string) bool { return strings.Contains(s, "Greet Ada warmly.") }) {
		t.Errorf("the command was not expanded: %q", got)
	}
	mu.Unlock()
	if st, _ := b.do("GET", "/web/sessions/"+k.SessionID+"/commands?new=1", nil, nil); st != 403 {
		t.Errorf("for a new conversation, which is off: %d", st)
	}
	l.allowNew("true")
	if act, _ := list(k.SessionID, "?new=1"); act["/greet"] != "send" {
		t.Errorf("for a new conversation: %v", act)
	}
	none := l.over(l.turn("no commands", core.PermManual, map[string]string{"disable_skills": "true"}).ID)
	if act, off := list(none.SessionID, ""); len(act) > 0 || !off {
		t.Errorf("with --disable-slash-commands: %v %v", act, off)
	}
}

// A side question is answered with the conversation and leaves it as it was;
// a summary takes its place.
func TestAsideAndCompact(t *testing.T) {
	var tools int
	l := newLab(t, func(_ context.Context, req model.Request) model.Message {
		switch last := lastSaid(req); {
		case strings.Contains(last, "which colour"):
			tools = len(req.Tools)
			said := ""
			for _, m := range req.Messages {
				said += m.Content + "\n"
			}
			if !strings.Contains(said, "the sky") || !strings.Contains(last, "Answer: early") {
				return say("I know nothing of it: " + said)
			}
			return say("**blue**")
		case strings.Contains(last, "recap this conversation"):
			return say("It is about the sky.")
		case strings.Contains(last, "keep the colours"):
			return say("The sky was described, with its colours.")
		}
		return say(strings.Repeat("fine weather ", 400))
	})
	b := l.browser()
	k := l.over(l.turn("describe the sky", core.PermManual, nil).ID)
	at := "/web/sessions/" + k.SessionID
	text := func() string {
		t.Helper()
		_, body := b.do("GET", "/v1/sessions/"+k.SessionID+"/transcript", nil, nil)
		return body
	}
	before := text()
	if st, body := b.do("POST", at+"/aside", map[string]any{"question": "which colour?", "earlier": []map[string]string{{"question": "when?", "answer": "early"}}}, nil); st != 200 || !strings.Contains(body, "**blue**") {
		t.Errorf("%d %s", st, body)
	}
	if tools != 0 {
		t.Errorf("the side question had %d tools", tools)
	}
	if st, body := b.do("POST", at+"/aside", map[string]any{"recap": true}, nil); st != 200 || !strings.Contains(body, "about the sky") {
		t.Errorf("%d %s", st, body)
	}
	if text() != before {
		t.Error("the conversation is another than before")
	}
	l.until("the copies are gone", func() bool {
		all, err := l.api.ListSessions(context.Background(), nil)
		return err == nil && len(all) == 1
	})
	for _, bad := range []map[string]any{{}, {"question": "x", "tools": "all"}, {"question": strings.Repeat("x", maxMessage+1)}} {
		if st, _ := b.do("POST", at+"/aside", bad, nil); st != 400 {
			t.Errorf("%.40v: %d", bad, st)
		}
	}

	var about about
	if st, body := b.do("GET", at+"/about", nil, nil); st != 200 || json.Unmarshal([]byte(body), &about) != nil || about.Room == nil || about.Room.Tokens == 0 || len(about.Room.Parts) < 2 {
		t.Errorf("%d %s", st, body)
	}
	if st, body := b.do("POST", at+"/compact", map[string]string{"instructions": "keep the colours"}, nil); st != 200 || !strings.Contains(body, `"after"`) {
		t.Errorf("%d %s", st, body)
	}
	if now := text(); !strings.Contains(now, "with its colours") || strings.Contains(now, "fine weather fine weather") {
		t.Errorf("the conversation after it: %.600s", now)
	}

	free := l.over(l.turn("no checks", core.PermBypass, nil).ID)
	for _, path := range []string{"/aside", "/compact"} {
		body := map[string]any{"question": "x"}
		if path == "/compact" {
			body = map[string]any{}
		}
		if st, _ := b.do("POST", "/web/sessions/"+free.SessionID+path, body, nil); st != 403 {
			t.Errorf("%s without permission checks: %d", path, st)
		}
	}
}
