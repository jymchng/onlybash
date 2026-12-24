package main

// Markdown task lists as goal lists (PRD-064 §6).

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/lazyregexp"
)

// goalsFile is what --goal-max-goals read.
type goalsFile struct {
	goals  []string
	checks map[int]client.WorkflowCheck
	// taskList: the counts below are worth telling.
	taskList    bool
	done, other int
}

// notice says what a task list became, with every command it carries: the
// file may come from someone else's repository.
func (g *goalsFile) notice() string {
	if !g.taskList {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "goal-max: %s, %d with checks; skipped %s and %s\n", countOf(len(g.goals), "goal"), len(g.checks),
		countOf(g.done, "done item"), countOf(g.other, "other line"))
	for i := range g.goals {
		if c, ok := g.checks[i]; ok {
			fmt.Fprintf(&b, "  check for goal %d: %s\n", i+1, showCommand(c.Command))
		}
	}
	return b.String()
}

//go:noinline
func countOf(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}

// showCommand is a command on one line, quoted when it holds characters a
// terminal would not show as they are.
func showCommand(s string) string {
	if strings.ContainsFunc(s, func(r rune) bool { return !unicode.IsPrint(r) }) {
		return strconv.Quote(s)
	}
	return s
}

var (
	taskItem  = lazyregexp.New(`^(\s*)[-*+] \[([ xX])\] (.*)$`)
	taskCheck = lazyregexp.New("^(.*?)\\s*\\(check: `([^`]+)`\\)\\s*$")
	codeFence = lazyregexp.New("^\\s*(?:[-*+] )?(`{3,}|~{3,})(.*)$")
)

// taskLines calls fn for each line with whether it belongs to a code fence.
func taskLines(b []byte, fn func(n int, line string, fenced bool) bool) {
	fence := ""
	for i, line := range strings.Split(strings.TrimPrefix(string(b), "\uFEFF"), "\n") {
		line = strings.TrimRight(line, "\r")
		m := codeFence.FindStringSubmatch(line)
		inside := fence != ""
		switch {
		case inside && m != nil && m[1][0] == fence[0] && len(m[1]) >= len(fence) && strings.TrimSpace(m[2]) == "":
			fence = ""
		case !inside && m != nil && !(m[1][0] == '`' && strings.Contains(m[2], "`")):
			fence, inside = m[1], true
		}
		if !fn(i+1, line, inside) {
			return
		}
	}
}

// isTaskList reports whether a line outside a code fence is a task item.
func isTaskList(b []byte) bool {
	found := false
	taskLines(b, func(_ int, line string, fenced bool) bool {
		found = !fenced && taskItem.MatchString(line)
		return !found
	})
	return found
}

// parseTaskList turns the open items into goals.
func parseTaskList(b []byte) (*goalsFile, error) {
	type item struct {
		indent int
		goal   int // the goal its text belongs to; -1: a finished item
		depth  int // below that goal's own item
	}
	out := &goalsFile{taskList: true, checks: map[int]client.WorkflowCheck{}}
	var stack []item
	var perr error
	// addText adds a line to goal it.goal, taking a check from its end.
	addText := func(n int, it item, prefix, text string) error {
		if m := taskCheck.FindStringSubmatch(text); m != nil {
			if it.depth > 0 {
				return errs.Errorf("line %d: a nested item becomes part of its parent's goal, so it cannot have a check of its own; move the check to the parent or the item to the top level", n)
			}
			if _, dup := out.checks[it.goal]; dup {
				return errs.Errorf("line %d: the goal already has a check; join the commands with &&", n)
			}
			out.checks[it.goal] = client.WorkflowCheck{Command: m[2]}
			text = m[1]
		}
		if strings.TrimSpace(text) == "" {
			return nil
		}
		if out.goals[it.goal] != "" {
			out.goals[it.goal] += "\n"
		}
		out.goals[it.goal] += prefix + strings.TrimSpace(text)
		return nil
	}
	taskLines(b, func(n int, line string, fenced bool) bool {
		if strings.TrimSpace(line) == "" {
			return true
		}
		if fenced {
			out.other++
			return true
		}
		indent := indentWidth(line)
		for len(stack) > 0 && stack[len(stack)-1].indent >= indent {
			stack = stack[:len(stack)-1]
		}
		m := taskItem.FindStringSubmatch(line)
		if m == nil {
			if len(stack) == 0 || stack[len(stack)-1].goal < 0 {
				out.other++
				return true
			}
			it := stack[len(stack)-1]
			perr = addText(n, it, strings.Repeat("  ", it.depth+1), line)
			return perr == nil
		}
		if m[2] != " " {
			out.done++
			stack = append(stack, item{indent: indent, goal: -1})
			return true
		}
		if strings.TrimSpace(m[3]) == "" {
			out.other++
			return true
		}
		if len(stack) > 0 && stack[len(stack)-1].goal >= 0 {
			parent := stack[len(stack)-1]
			it := item{indent: indent, goal: parent.goal, depth: parent.depth + 1}
			stack = append(stack, it)
			perr = addText(n, it, strings.Repeat("  ", it.depth)+"- ", m[3])
			return perr == nil
		}
		it := item{indent: indent, goal: len(out.goals)}
		out.goals = append(out.goals, "")
		stack = append(stack, it)
		if perr = addText(n, it, "", m[3]); perr == nil && out.goals[it.goal] == "" {
			perr = errs.Errorf("line %d: the item has a check but no text", n)
		}
		return perr == nil
	})
	if perr != nil {
		return nil, perr
	}
	if len(out.goals) == 0 {
		return nil, errors.New("the task list has no open items")
	}
	return out, nil
}

// indentWidth is the width of a line's leading blanks, a tab going to the
// next multiple of four as in Markdown.
func indentWidth(line string) int {
	w := 0
	for _, r := range line {
		switch r {
		case ' ':
			w++
		case '\t':
			w += 4 - w%4
		default:
			return w
		}
	}
	return w
}
