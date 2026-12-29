package runtime

// ask_user_question is Claude Code's AskUserQuestion: the model asks the
// user one to four multiple-choice questions and waits for the answers. The
// user can always answer in their own words instead of picking an option.
// The tool exists only when the run has someone to ask (Config.Ask): an
// interactive client, never a delegated subagent.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/model"
)

// AskFunc asks the user questions and returns the answers keyed by question
// text. It returns ErrDeclined when the user dismisses the questions.
type AskFunc func(ctx context.Context, questions []core.Question) (map[string]string, error)

// ErrDeclined reports that the user dismissed the questions.
var ErrDeclined = errors.New("the user declined to answer the questions")

// ErrNoAnswer reports that a question's time limit ran out.
var ErrNoAnswer = errors.New("nobody answered in time")

// Limits, as in Claude Code's schema.
const (
	maxQuestions    = 4
	minOptions      = 2
	maxOptions      = 4
	maxHeaderLength = 12
)

func (e *EngineImpl) askTool(cfg *Config) tool {
	option := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"label":       stringSchema("The choice as the user sees it: 1-5 words."),
			"description": stringSchema("What the choice means or implies."),
		},
		"required": []string{"label", "description"},
	}
	question := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"question":    stringSchema("The complete question, ending with a question mark."),
			"header":      stringSchema(fmt.Sprintf("A very short label shown as a tab (at most %d characters), e.g. \"Library\".", maxHeaderLength)),
			"options":     map[string]any{"type": "array", "minItems": minOptions, "maxItems": maxOptions, "items": option, "description": "The choices. The user can always type an answer of their own instead."},
			"multiSelect": map[string]any{"type": "boolean", "description": "Allow several choices."},
		},
		"required": []string{"question", "header", "options", "multiSelect"},
	}
	return tool{
		schema: model.ToolSchema{
			Name:        "ask_user_question",
			Description: askDescription,
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"questions": map[string]any{"type": "array", "minItems": 1, "maxItems": maxQuestions, "items": question, "description": "The questions, shown together: 1-4."},
				},
				"required": []string{"questions"},
			},
		},
		exec: func(ctx context.Context, raw json.RawMessage) toolResult {
			var args struct {
				Questions []core.Question `json:"questions"`
			}
			if err := decodeArgs(raw, &args); err != nil {
				return errorResult("%v", err)
			}
			if err := validateQuestions(args.Questions); err != nil {
				return errorResult("%v", err)
			}
			if r := cfg.planMissing(args.Questions); r != nil {
				return *r
			}
			for i := range args.Questions {
				q := &args.Questions[i] // the runtime's own prompts set these
				q.Action, q.Kind, q.From, q.URL = "", "", "", ""
			}
			answers, err := cfg.Ask(ctx, args.Questions)
			if errors.Is(err, ErrDeclined) {
				r := errorResult("The user declined to answer your questions. Do not ask them again unless the user asks you to; continue with what you know, or stop and wait for the user.")
				r.asked = true
				return r
			}
			if err != nil {
				return errorResult("asking the user failed: %v", err)
			}
			byProgram := answers[core.ProgramAnswer] != ""
			if byProgram {
				answers = maps.Clone(answers)
				delete(answers, core.ProgramAnswer)
			}
			agreed := cfg.batchAnswered(answers)
			res := newResult()
			res.asked = true
			res.Data["answers"] = answers
			res.Data["content"] = AnswerText(args.Questions, answers)
			if byProgram {
				return res
			}
			cfg.Modes.hear(cfg.Judge, "(Answers to the agent's questions; the questions and choices are the agent's words.) "+AnswerText(args.Questions, answers)+agreed)
			return res
		},
	}
}

// AnswerText is the result the model reads, in Claude Code's words.
func AnswerText(questions []core.Question, answers map[string]string) string {
	parts := make([]string, 0, len(questions))
	for _, q := range questions {
		a, ok := answers[q.Question]
		if !ok || a == "" {
			a = "(no answer)"
		}
		parts = append(parts, fmt.Sprintf("%q=%q", q.Question, a))
	}
	if answers[core.AwayAnswer] != "" {
		return "The user did not answer in time and may be away from the keyboard. What was selected until then: " + strings.Join(parts, ", ") + ". Go on by your own judgment; you can ask again later."
	}
	return "User has answered your questions: " + strings.Join(parts, ", ") + ". You can now continue with the user's answers in mind."
}

// validateQuestions enforces the schema's limits, so a malformed call comes
// back to the model instead of reaching the user.
func validateQuestions(qs []core.Question) error {
	if len(qs) == 0 || len(qs) > maxQuestions {
		return errs.Errorf("questions: want 1 to %d, got %d", maxQuestions, len(qs))
	}
	seen := map[string]bool{}
	for i, q := range qs {
		n := i + 1
		if strings.TrimSpace(q.Question) == "" {
			return errs.Errorf("question %d: text is required", n)
		}
		if seen[q.Question] {
			return errs.Errorf("question %d: the same question twice", n)
		}
		seen[q.Question] = true
		if h := strings.TrimSpace(q.Header); h == "" || len([]rune(h)) > maxHeaderLength {
			return errs.Errorf("question %d: header must be 1 to %d characters", n, maxHeaderLength)
		}
		if len(q.Options) < minOptions || len(q.Options) > maxOptions {
			return errs.Errorf("question %d: want %d to %d options, got %d", n, minOptions, maxOptions, len(q.Options))
		}
		labels := map[string]bool{}
		for j, o := range q.Options {
			if strings.TrimSpace(o.Label) == "" {
				return errs.Errorf("question %d, option %d: label is required", n, j+1)
			}
			if labels[o.Label] {
				return errs.Errorf("question %d: option %q twice", n, o.Label)
			}
			labels[o.Label] = true
		}
	}
	return nil
}
