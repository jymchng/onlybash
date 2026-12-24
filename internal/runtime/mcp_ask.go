package runtime

import (
	"context"
	"fmt"
	"slices"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/mcp"
)

const (
	leaveEmpty = "Leave empty"
	formTries  = 3 // how often a form with a wrong value is shown again
)

// serverAsker shows the person the questions of an MCP server while it works
// on a call. Where nobody can answer they are declined at once. said is what
// the model is told about it.
func serverAsker(cfg *Config, server string, said *string) mcp.Asker {
	ask := permissionPrompt(cfg)
	return func(ctx context.Context, f *mcp.Form) (map[string]any, bool) {
		if ask == nil {
			*said = "The server asked the user something. Nobody can answer in this session, so it was declined."
			return nil, false
		}
		wrong := ""
		for range formTries {
			answers, err := ask(ctx, formQuestions(server, f, wrong))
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
		*said = "The server asked the user something, and the user declined to answer."
		return nil, false
	}
}

// formQuestions is a server's form as questions, one for each field.
func formQuestions(server string, f *mcp.Form, wrong string) []core.Question {
	base := core.Question{Kind: core.QuestionServer, From: server, Header: "Confirm", Closed: true}
	if len(f.Fields) == 0 {
		base.Question = formText(f, nil, wrong)
		base.Options = []core.QuestionOption{{Label: "Accept"}, {Label: "Decline"}}
		return []core.Question{base}
	}
	out := make([]core.Question, len(f.Fields))
	for i := range f.Fields {
		field, q := &f.Fields[i], base
		q.Question, q.Header, q.Closed = formText(f, field, wrong), truncateRunes(field.Title, maxHeaderLength), len(field.Choices) > 0
		q.Options = []core.QuestionOption{} // a list for every client
		if field.Default != "" {
			q.Options = append(q.Options, core.QuestionOption{Label: field.Default, Description: "the server's default"})
		}
		for _, c := range field.Choices {
			if c.Label != field.Default {
				q.Options = append(q.Options, core.QuestionOption{Label: c.Label})
			}
		}
		if !field.Required {
			q.Options = append(q.Options, core.QuestionOption{Label: leaveEmpty})
		}
		out[i] = q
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
