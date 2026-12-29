package core

import (
	"fmt"
	"strings"
)

// PlanCommentsAnswer is the key of Approval.Answers with the person's comments
// on lines of a plan, as the model reads them.
const PlanCommentsAnswer = " comments"

// PlanComment is what the person says about one line of a plan. Line counts
// from 1 in the plan as they saw it, and Quote is that line.
type PlanComment struct {
	Line  int    `json:"line"`
	Quote string `json:"quote,omitempty"`
	Text  string `json:"text"`
}

const planQuote = 200 // characters of a line that are quoted

// PlanCommentsText is all comments in one text for the model, "" without any.
func PlanCommentsText(comments []PlanComment) string {
	var b strings.Builder
	for _, c := range comments {
		text := strings.TrimSpace(c.Text)
		if text == "" {
			continue
		}
		fmt.Fprintf(&b, "\n- Line %d", c.Line)
		if quote := []rune(strings.TrimSpace(c.Quote)); len(quote) > planQuote {
			fmt.Fprintf(&b, " (%q…)", string(quote[:planQuote]))
		} else if len(quote) > 0 {
			fmt.Fprintf(&b, " (%q)", string(quote))
		}
		b.WriteString(": " + strings.ReplaceAll(text, "\n", "\n  "))
	}
	return strings.TrimPrefix(b.String(), "\n")
}
