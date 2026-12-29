package runtime

import "github.com/jymchng/onlybash/internal/model"

// What the model planned in the same reply after a question was planned
// without the answer. So it is not run, and the model decides again, as in
// Claude Code (card #518). Further questions are asked: they are no action.

const askTool = "ask_user_question"

// untilQuestion are the calls up to the first question: only those may start
// before their turn comes.
func untilQuestion(calls []model.ToolCall) []model.ToolCall {
	for i, c := range calls {
		if c.Name == askTool {
			return calls[:i]
		}
	}
	return calls
}

// afterQuestionResult is what the model reads of a call that was not run.
func afterQuestionResult() string {
	return toolResult{Data: map[string]any{
		"error": "not run: you called this in the same reply as a question, before you knew what the user would say. Decide again with what you heard, and call it once more if it still fits",
	}, IsError: true}.encode()
}
