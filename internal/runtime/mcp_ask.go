package runtime

import (
	"context"
	"encoding/json"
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

	mu   sync.Mutex // held while a question is open
	over bool
	away bool   // the call goes on in the background
	said string // what the model is told
}

// call runs a call of the server. A question that is still open when the call
// ends is withdrawn before call returns.
func (a *serverAsker) call(ctx context.Context, x *ExternalTool, raw json.RawMessage) (text string, isError bool, err error) {
	ctx, cancel := context.WithCancel(ctx)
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
		if ctx.Err() != nil {
			a.said = "The server asked the user something, but the call ended before there was an answer."
			return nil, false
		}
		if err != nil {
			break
		}
		if len(f.Fields) == 0 {
			if answers[formText(f, nil, wrong)] == "Accept" {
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

// formQuestions is a server's form as questions, one for each field.
func formQuestions(server string, f *mcp.Form, wrong string) []core.Question {
	out := make([]core.Question, max(1, len(f.Fields)))
	for i := range out {
		q := &out[i]
		q.Kind, q.From, q.Header, q.Closed = core.QuestionServer, server, "Confirm", true
		if len(f.Fields) == 0 {
			q.Question = formText(f, nil, wrong)
			q.Options = []core.QuestionOption{{Label: "Accept"}, {Label: "Decline"}}
			break
		}
		field := &f.Fields[i]
		q.Question, q.Header, q.Closed = formText(f, field, wrong), truncateRunes(field.Title, maxHeaderLength), len(field.Choices) > 0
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
			q.Options[k].Label = l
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
