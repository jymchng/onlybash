package runtime

// The comment a person may give with the answer to a permission prompt, as
// Claude Code's: with Yes the model reads it after the action's result, with
// No it is the reason, and the turn goes on.

import (
	"context"
	"strings"

	"github.com/jymchng/onlybash/internal/core"
)

const (
	// CommentField of a tool result is ApprovedComment and the comment.
	CommentField    = "user_comment"
	ApprovedComment = "The user approved this action and told you: "
	// DeclinedComment starts the error of a declined action with a comment.
	DeclinedComment = "The user declined this action; nothing was run or changed. Go on, and do as they told you: "

	DeclinedSummary = "Declined"
)

type commentKey struct{}

// withComments returns the context of one tool call and where the comments
// on what it asks are kept.
func withComments(ctx context.Context) (context.Context, *[]string) {
	kept := new([]string)
	return context.WithValue(ctx, commentKey{}, kept), kept
}

type callIDKey struct{}

// CallID is the tool call that runs in ctx, "" outside of one.
func CallID(ctx context.Context) string {
	id, _ := ctx.Value(callIDKey{}).(string)
	return id
}

// askPermission puts a permission prompt to the person. Its first option
// allows this one action and its last refuses it: they take a comment. That
// of an approval is kept for the tool's result.
func askPermission(ctx context.Context, ask AskFunc, q core.Question) (answer, comment string, err error) {
	yes, no := &q.Options[0], &q.Options[len(q.Options)-1]
	yes.Comment, no.Comment = true, true
	answers, err := ask(ctx, []core.Question{q})
	decidedBy(ctx, answeredBy(q, answers[q.Question], err))
	if err != nil {
		return "", "", err
	}
	answer, comment = answers[q.Question], strings.TrimSpace(answers[core.CommentAnswer])
	if kept, _ := ctx.Value(commentKey{}).(*[]string); kept != nil && comment != "" && answer == yes.Label {
		*kept = append(*kept, comment)
	}
	return answer, comment, nil
}

// declineResult is the result of an action the person said no to. Without a
// word from them the turn ends. An answer that is none of the options (from
// an API client) is their word too.
func declineResult(answer, comment string) *toolResult {
	if comment == "" && !strings.HasPrefix(answer, "No") {
		comment = answer
	}
	if comment == "" {
		return stopResult()
	}
	r := errorResult("%s%s", DeclinedComment, comment)
	return &r
}

// declinedFor is the comment r was declined with, or "".
func declinedFor(r toolResult) string {
	text, _ := r.Data["error"].(string)
	if _, comment, ok := strings.Cut(text, DeclinedComment); ok && r.refused {
		return comment
	}
	return ""
}
