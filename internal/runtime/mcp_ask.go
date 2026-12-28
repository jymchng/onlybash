package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/mcp"
)

const (
	leaveEmpty = "Leave empty"
	formTries  = 3 // how often a form with a wrong value is shown again
)

// serverAsker shows the person the questions of an MCP server while it works
// on a call.
type serverAsker struct {
	server string
	show   AskFunc // nil: nobody can answer
	signIn bool    // the person is at a terminal and can sign in to the server
	e      *EngineImpl
	cfg    *Config // nil: no hooks

	mu   sync.Mutex // held while a question is open
	over bool
	away bool   // the call goes on in the background
	said string // what the model is told
}

// call runs a call of the server. A question that is still open when the call
// ends is withdrawn before call returns.
func (a *serverAsker) call(ctx context.Context, x *ExternalTool, raw json.RawMessage) (text string, isError bool, err error) {
	ctx, cancel := context.WithCancel(ctx)
	if a.signIn {
		ctx = mcp.WithSignIn(ctx)
	}
	if a.cfg != nil && a.cfg.Session != nil {
		ctx = mcp.InConversation(ctx, a.cfg.Session.ID)
	}
	text, isError, err = x.Call(mcp.WithAsker(ctx, a.ask), raw)
	cancel()
	a.mu.Lock()
	defer a.mu.Unlock()
	a.over = true
	return text, isError, err
}

// leave says that the call goes to the background; false while a question is
// open.
func (a *serverAsker) leave() bool {
	if !a.mu.TryLock() {
		return false
	}
	defer a.mu.Unlock()
	a.away = true
	return true
}

func (a *serverAsker) ask(ctx context.Context, f *mcp.Form) (map[string]any, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.over {
		return nil, false
	}
	if f.SignIn != "" {
		return nil, a.askSignIn(ctx, f)
	}
	if f.Finish {
		return a.askPerson(ctx, f)
	}
	return a.askHooked(ctx, f)
}

func (a *serverAsker) askPerson(ctx context.Context, f *mcp.Form) (map[string]any, bool) {
	if a.away {
		a.said = "The server asked the user something. Nobody is asked for a call in the background, so it was declined."
		return nil, false
	}
	if a.show == nil {
		a.said = "The server asked the user something. Nobody can answer in this session, so it was declined."
		return nil, false
	}
	wrong := ""
	for range formTries {
		answers, err := a.show(ctx, formQuestions(a.server, f, wrong))
		if f.Finish && errors.Is(context.Cause(ctx), mcp.ErrFinished) {
			return nil, true
		}
		if ctx.Err() != nil {
			a.said = "The server asked the user something, but the call ended before there was an answer."
			return nil, false
		}
		if err != nil {
			break
		}
		if len(f.Fields) == 0 {
			if answers[formText(f, nil, wrong)] == formYes(f) {
				return map[string]any{}, true
			}
			break
		}
		values := map[string]any{}
		next := ""
		for i := range f.Fields {
			field := &f.Fields[i]
			text := answers[formText(f, field, wrong)]
			if text == leaveEmpty && !field.Required {
				continue
			}
			v, err := field.Value(text)
			if err != nil {
				next = err.Error()
				break
			}
			values[field.Name] = v
		}
		if next == "" {
			return values, true
		}
		wrong = next
	}
	a.said = "The server asked the user something, and the user declined to answer."
	return nil, false
}

// askSignIn asks the person to sign in to the server. Where nobody can, the
// call fails as it would without the question.
func (a *serverAsker) askSignIn(ctx context.Context, f *mcp.Form) bool {
	if a.away || a.show == nil {
		return false
	}
	f.Asked = true
	q := core.Question{Kind: core.QuestionServer, From: a.server, Header: "Sign in", Closed: true, Action: core.ActionMCPSignIn, URL: f.SignIn,
		Question: "Your sign-in to this server has ended, and it refused a call. Sign in again? The call then goes out once more.\n\n" + f.SignIn,
		Options:  []core.QuestionOption{{Label: core.AnswerSignIn}, {Label: "Not now", Scope: core.ScopeNo}}}
	answers, err := a.show(ctx, []core.Question{q})
	if err == nil && answers[q.Question] == core.AnswerSignIn {
		return true
	}
	if ctx.Err() == nil {
		a.said = "The user was asked to sign in to the server, and did not."
	}
	return false
}

// formYes is the answer that agrees to a question without fields.
func formYes(f *mcp.Form) string {
	switch {
	case f.Link != nil:
		return core.AnswerOpenLink
	case f.Finish:
		return "I am done"
	}
	return "Accept"
}

// formQuestions is a server's form as questions, one for each field.
func formQuestions(server string, f *mcp.Form, wrong string) []core.Question {
	out := make([]core.Question, max(1, len(f.Fields)))
	for i := range out {
		q := &out[i]
		q.Kind, q.From, q.Header, q.Closed = core.QuestionServer, server, "Confirm", true
		if len(f.Fields) == 0 {
			q.Question = formText(f, nil, wrong)
			q.Options = []core.QuestionOption{{Label: formYes(f), Scope: core.ScopeOnce}, {Label: "Decline", Scope: core.ScopeNo}}
			if f.Link != nil {
				q.URL = f.Link.URL
				q.Options[0].Scope = "" // the client opens the link, on its computer
			}
			break
		}
		field := &f.Fields[i]
		q.Question, q.Header, q.Closed = formText(f, field, wrong), truncateRunes(field.Title, maxHeaderLength), len(field.Choices) > 0
		if field.Type == "array" {
			q.MultiSelect = true
			for _, c := range field.Choices {
				q.Options = append(q.Options, core.QuestionOption{Label: c.Label, Scope: core.ScopeOnce, Selected: slices.Contains(field.Defaults, c.Label)})
			}
			if !field.Required {
				q.Options = append(q.Options, core.QuestionOption{Label: leaveEmpty, Scope: core.ScopeNo})
			} else if field.Empty() {
				q.Options = append(q.Options, core.QuestionOption{Label: mcp.NoChoice, Scope: core.ScopeNo})
			}
			continue
		}
		labels := []string{}
		if field.Default != "" {
			labels = append(labels, field.Default)
		}
		for k := range field.Choices {
			if l := field.Choices[k].Label; l != field.Default {
				labels = append(labels, l)
			}
		}
		if !field.Required {
			labels = append(labels, leaveEmpty)
		}
		q.Options = make([]core.QuestionOption, len(labels)) // a list for every client
		for k, l := range labels {
			q.Options[k].Label, q.Options[k].Scope = l, core.ScopeOnce
		}
		if field.Default != "" {
			q.Options[0].Description = "the server's default"
		}
	}
	return out
}

// formText is what a question says. Answers are found by it, so it names the
// field, which no other has.
func formText(f *mcp.Form, field *mcp.Field, wrong string) string {
	text := f.Message
	if wrong != "" {
		text = "Not accepted: " + wrong + ".\n\n" + text
	}
	if f.Link != nil {
		text += "\n\n" + f.Link.URL + "\n\nHost: " + f.Link.Host
		if f.Link.Punycode {
			text += "\nCareful: this name is written in letters of another script and can look like another one."
		}
	}
	if f.Finish {
		text += "\n\nFinish in your browser. The call goes on by itself when the server says that you are done."
	}
	if field == nil {
		return text
	}
	name := field.Title
	for i := range f.Fields {
		if o := &f.Fields[i]; o != field && o.Title == name {
			name += fmt.Sprintf(" (field %d)", slices.IndexFunc(f.Fields, func(x mcp.Field) bool { return x.Name == field.Name })+1)
			break
		}
	}
	text += "\n\n" + name
	if field.Description != "" {
		text += ": " + field.Description
	}
	return text
}
