package runtime

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/lazyregexp"
	"github.com/jymchng/onlybash/internal/model"
)

// What stays after a summary word for word, as Claude Code documents it for a
// compaction: the approved plan, the skills that were used (how much
// of them: compact_fit.go), and what still runs in the background. The files
// changed last: compact_changed.go.

// The kinds of a CarriedPart.
const (
	carriedPlan    = "plan"
	carriedSkill   = "skill"
	carriedRunning = "running"
)

const (
	// maxCarriedPart is Claude Code's 5,000 tokens for one skill, and
	// maxCarried its 25,000 for all.
	maxCarriedPart = 20_000
	maxCarried     = 100_000
)

// CarriedPart says where in a summary's Content one part stands, so that the
// next summary carries it on.
type CarriedPart struct {
	Kind  string `json:"kind"`
	Name  string `json:"name,omitempty"`
	Dir   string `json:"dir,omitempty"` // a skill's folder
	At    int    `json:"at"`
	Bytes int    `json:"bytes"`
}

// PlanPrompt begins the prompt of a conversation that carries out a plan
// approved in another one.
const PlanPrompt = "Implement the following plan:\n\n"

type carried struct{ kind, name, dir, text string }

// carriedFrom collects the parts of the entries that a summary replaces: the
// newest approved plan, and the newest text of each skill, the newest last.
func carriedFrom(entries []TranscriptEntry) []carried {
	plan := ""
	var used []carried
	use := func(kind, name, dir, text string) {
		used = slices.DeleteFunc(used, func(c carried) bool { return c.name == name })
		used = append(used, carried{kind, name, dir, text})
	}
	plans := map[string]string{} // by the id of the call
	for _, e := range entries {
		for _, p := range e.Carried {
			text := e.carriedText(p)
			switch {
			case text == "":
			case p.Kind == carriedPlan:
				plan = text
			case p.Kind == carriedSkill || p.Kind == carriedLeftOut:
				use(p.Kind, p.Name, cmp.Or(p.Dir, typedFolder(text)), text)
			}
		}
		for _, c := range e.ToolCalls {
			if c.Name == "exit_plan_mode" {
				var args exitPlanArgs
				_ = json.Unmarshal([]byte(c.Arguments), &args)
				plans[c.ID] = strings.TrimSpace(args.Plan)
			}
		}
		switch {
		case e.Role == model.RoleTool && e.Name == "exit_plan_mode":
			var res struct {
				Approved bool   `json:"approved"`
				Message  string `json:"message"`
			}
			if json.Unmarshal([]byte(e.Content), &res) == nil && res.Approved {
				if plan = planIn(res.Message); plan == "" {
					plan = plans[e.ToolCallID]
				}
				plan += planNotesIn(res.Message)
			}
		case e.Role == model.RoleTool && e.Name == "skill":
			var res struct {
				Name         string `json:"name"`
				Dir          string `json:"dir"`
				Instructions string `json:"instructions"`
			}
			if json.Unmarshal([]byte(e.Content), &res) == nil && res.Instructions != "" {
				use(carriedSkill, res.Name, res.Dir, res.Instructions)
			}
		case e.Role == model.RoleUser:
			text := e.Content
			if e.Shown != nil {
				text = e.Shown.Text
			}
			if p, ok := strings.CutPrefix(text, PlanPrompt); ok {
				plan = strings.TrimSpace(p)
			}
			for _, p := range e.Loaded {
				if text := e.carriedText(p); text != "" {
					use(carriedSkill, p.Name, p.Dir, text)
				}
			}
			if len(e.Loaded) > 0 {
				continue
			}
			// An entry of before there was Loaded.
			if rest, ok := strings.CutPrefix(strings.TrimPrefix(e.Content, planReminder+"\n\n"), "<command-name>/"); ok {
				if name, text, ok := strings.Cut(rest, "</command-name>\n"); ok && text != "" {
					use(carriedSkill, name, typedFolder(text), text)
				}
			}
		}
	}
	if plan != "" {
		used = append([]carried{{kind: carriedPlan, text: plan}}, used...)
	}
	return used
}

func (e *TranscriptEntry) carriedText(p CarriedPart) string {
	if p.At < 0 || p.Bytes <= 0 || p.At+p.Bytes > len(e.Content) {
		return "" // the entry was changed by hand
	}
	return e.Content[p.At : p.At+p.Bytes]
}

var carriedMark = lazyregexp.New(`(?i)<(\s*/?\s*(?:used-skill|approved-plan)\b)`)

// plainMarks keeps a text from ending the part that it is in, or from
// starting one: only OnlyBash says what the user approved.
func plainMarks(s string) string { return carriedMark.ReplaceAllString(s, "&lt;$1") }

// withCarried adds what stays to a summary's text. running are lines about what
// still runs, changed the files that changed last.
func withCarried(content string, kept []carried, changed, running []string) (string, []CarriedPart) {
	var b strings.Builder
	b.WriteString(plainMarks(content))
	var marks []CarriedPart
	skills := false
	for _, p := range kept {
		switch {
		case p.kind == carriedLeftOut:
			continue
		case p.kind == carriedPlan:
			b.WriteString("\n\nThe plan that the user approved, word for word. The summary says what of it is done.\n\n<approved-plan>\n")
		case !skills:
			skills = true
			b.WriteString("\n\nThe skills and commands used before the summary. What they say still holds for the work they were used for; do not load them again, unless one is cut.")
			fallthrough
		default:
			folder := ""
			if p.dir != "" {
				folder = fmt.Sprintf(" folder=%q", p.dir)
			}
			fmt.Fprintf(&b, "\n\n<used-skill name=%q%s>\n", p.name, folder)
		}
		marks = append(marks, CarriedPart{Kind: p.kind, Name: p.name, Dir: p.dir, At: b.Len(), Bytes: len(p.text)})
		b.WriteString(p.text)
		if p.kind == carriedPlan {
			b.WriteString("\n</approved-plan>")
		} else {
			b.WriteString("\n</used-skill>")
		}
	}
	marks = append(marks, leftOutLines(&b, kept)...)
	list := func(kind, head string, lines []string) {
		if len(lines) == 0 {
			return
		}
		b.WriteString("\n\n" + head)
		at := b.Len()
		for _, line := range lines {
			b.WriteString("\n- " + line)
		}
		marks = append(marks, CarriedPart{Kind: kind, At: at, Bytes: b.Len() - at})
	}
	list(carriedChanged, "The files changed last, the newest at the end. Only their names are here: read what you need of them again.", changed)
	list(carriedRunning, "Still running in the background when the summary was made. You will be told when each ends; do not start it again.", running)
	return b.String(), marks
}

// withoutCarried is an earlier summary as the next one reads it: what stays
// after the summary again is not to be summarised.
func withoutCarried(e *TranscriptEntry) string {
	text := e.Content
	for _, p := range slices.Backward(e.Carried) {
		if e.carriedText(p) == "" {
			continue
		}
		what := "[stays after the summary]"
		if p.Kind == carriedRunning || p.Kind == carriedChanged || p.Kind == carriedLeftOut {
			what = "" // it is said anew
		}
		text = text[:p.At] + what + text[p.At+p.Bytes:]
	}
	return text
}

// StillRunning names what of a session runs in the background, a line for each
// command and each agent.
func (r *Shells) StillRunning(sessionID string) []string {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	var lines []string
	for _, sh := range r.shells {
		if sh.info.SessionID != sessionID || !sh.info.Background || sh.info.State != ShellRunning || sh.info.Monitor != "" {
			continue
		}
		line := "command " + sh.info.ID + ": " + truncateRunes(sh.info.Command, 200)
		if sh.info.Description != "" {
			line += " (" + sh.info.Description + ")"
		}
		lines = append(lines, line)
	}
	slices.Sort(lines)
	names := r.agentNames[sessionID]
	for _, n := range names {
		lines = append(lines, "agent "+n)
	}
	if n := r.agents[sessionID] - len(names); n > 0 {
		lines = append(lines, fmt.Sprintf("%d more in the background: agents, teammates or workflows", n))
	}
	return lines
}

// named keeps the name of a background agent until the returned function runs.
func (r *Shells) named(sessionID, desc, name string) (ended func()) {
	if r == nil || sessionID == "" {
		return func() {}
	}
	line := fmt.Sprintf("%s: %s", name, desc)
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.agentNames == nil {
		r.agentNames = map[string][]string{}
	}
	r.agentNames[sessionID] = append(r.agentNames[sessionID], line)
	return func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		left := r.agentNames[sessionID]
		if i := slices.Index(left, line); i >= 0 {
			left = slices.Delete(left, i, i+1)
		}
		if r.agentNames[sessionID] = left; len(left) == 0 {
			delete(r.agentNames, sessionID)
		}
	}
}
