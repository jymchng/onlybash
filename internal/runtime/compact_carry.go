package runtime

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/lazyregexp"
	"github.com/jymchng/onlybash/internal/model"
)

// What stays after a summary word for word, as Claude Code documents it for a
// compaction: the approved plan, the skills that were used, and what still
// runs in the background. The files changed last: compact_changed.go.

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
	At    int    `json:"at"`
	Bytes int    `json:"bytes"`
}

// PlanPrompt begins the prompt of a conversation that carries out a plan
// approved in another one.
const PlanPrompt = "Implement the following plan:\n\n"

type carried struct{ kind, name, text string }

// carriedFrom collects the parts of the entries that a summary replaces: the
// newest approved plan, and the newest text of each skill, the newest last.
func carriedFrom(entries []TranscriptEntry) []carried {
	plan := ""
	var used []carried
	use := func(name, text string) {
		used = slices.DeleteFunc(used, func(c carried) bool { return c.name == name })
		used = append(used, carried{carriedSkill, name, text})
	}
	plans := map[string]string{} // by the id of the call
	for _, e := range entries {
		for _, p := range e.Carried {
			text := e.carriedText(p)
			switch {
			case text == "":
			case p.Kind == carriedPlan:
				plan = text
			case p.Kind == carriedSkill:
				use(p.Name, text)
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
				Instructions string `json:"instructions"`
			}
			if json.Unmarshal([]byte(e.Content), &res) == nil && res.Instructions != "" {
				use(res.Name, res.Instructions)
			}
		case e.Role == model.RoleUser:
			text := e.Content
			if e.Shown != nil {
				text = e.Shown.Text
			}
			if p, ok := strings.CutPrefix(text, PlanPrompt); ok {
				plan = strings.TrimSpace(p)
			}
			if rest, ok := strings.CutPrefix(e.Content, "<command-name>/"); ok {
				if name, text, ok := strings.Cut(rest, "</command-name>\n"); ok && text != "" {
					use(name, text)
				}
			}
		}
	}
	if plan != "" {
		used = append([]carried{{carriedPlan, "", plan}}, used...)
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

// withCarried adds the parts to a summary's text, within room bytes: the plan
// first, then the skills from the newest to the oldest. running are lines about
// what still runs, changed the files that changed last.
func withCarried(content string, parts []carried, changed, running []string, room int) (string, []CarriedPart) {
	var kept []carried
	for _, p := range slices.Backward(parts) {
		if p.kind == carriedPlan {
			room -= min(len(p.text), maxCarriedPart)
		}
	}
	for _, p := range slices.Backward(parts) {
		p.text = plainMarks(p.text)
		if len(p.text) > maxCarriedPart {
			p.text = truncateBytes(p.text, maxCarriedPart) + "\n[cut here]"
		}
		if p.kind == carriedSkill {
			if len(p.text) > room {
				continue
			}
			room -= len(p.text)
		} else if room < 0 {
			continue
		}
		kept = append(kept, p)
	}
	slices.Reverse(kept)
	var b strings.Builder
	b.WriteString(plainMarks(content))
	var marks []CarriedPart
	skills := false
	for _, p := range kept {
		switch {
		case p.kind == carriedPlan:
			b.WriteString("\n\nThe plan that the user approved, word for word. The summary says what of it is done.\n\n<approved-plan>\n")
		case !skills:
			skills = true
			b.WriteString("\n\nThe skills and commands used before the summary. What they say still holds for the work they were used for; do not load them again.")
			fallthrough
		default:
			fmt.Fprintf(&b, "\n\n<used-skill name=%q>\n", p.name)
		}
		marks = append(marks, CarriedPart{Kind: p.kind, Name: p.name, At: b.Len(), Bytes: len(p.text)})
		b.WriteString(p.text)
		if p.kind == carriedPlan {
			b.WriteString("\n</approved-plan>")
		} else {
			b.WriteString("\n</used-skill>")
		}
	}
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
		if p.Kind == carriedRunning || p.Kind == carriedChanged {
			what = "" // it is said anew
		}
		text = text[:p.At] + what + text[p.At+p.Bytes:]
	}
	return text
}

// carriedNote tells the summarizer what stays.
func carriedNote(parts []carried) string {
	if len(parts) == 0 {
		return ""
	}
	what := []string{}
	if parts[0].kind == carriedPlan {
		what = append(what, "the plan the user approved")
	}
	if parts[len(parts)-1].kind == carriedSkill {
		what = append(what, "the instructions of the skills that were used")
	}
	return "\n\nAfter the summary " + strings.Join(what, " and ") + " will stand word for word; do not repeat them, but say what of them is done and what is left."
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
