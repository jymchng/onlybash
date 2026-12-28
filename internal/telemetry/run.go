package telemetry

import (
	"context"
	"crypto/sha256"
	"fmt"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/model"
)

const (
	sessionCount = "claude_code.session.count"
	linesOfCode  = "claude_code.lines_of_code.count"
	pullRequests = "claude_code.pull_request.count"
	commits      = "claude_code.commit.count"
	costUsage    = "claude_code.cost.usage"
	tokenUsage   = "claude_code.token.usage"
	activeTime   = "claude_code.active_time.total"
)

// described are the metrics, with Claude Code's names, units and descriptions.
var described = []struct{ name, text, unit string }{
	{sessionCount, "Count of sessions started", ""},
	{linesOfCode, "Count of lines of code modified", ""},
	{pullRequests, "Number of pull requests created", ""},
	{commits, "Number of git commits created", ""},
	{costUsage, "Cost of the session", "USD"},
	{tokenUsage, "Number of tokens used", "tokens"},
	{activeTime, "Total active time", "s"},
}

// What asked for a model request (query_source).
const (
	Main      = "main"
	Subagent  = "subagent"
	Auxiliary = "auxiliary" // titles, summaries, checks
)

// About says which run something belongs to.
type About struct {
	Session    string // the conversation's id, also for its subagents
	Entrypoint string // cli, or sdk-cli for -p and the API
	Subagent   bool
	// Agent is the subagent's type; BuiltinAgent says that OnlyBash named it
	// and not the person.
	Agent        string
	BuiltinAgent bool
	ID           string // of the subagent
	// Prompt stands for the prompt that all this is done for.
	Prompt string
}

// Run counts for one run. A nil one, as every run has while telemetry is off,
// does nothing.
type Run struct {
	x      *Exporter
	source string
	agent  string
	attrs  []Attr // the standard ones
	prompt string // prompt.id
	id     string // agent_id

	mu   sync.Mutex
	from time.Time // what is active since; zero while nobody works
}

// Run returns the counter for a run.
func (x *Exporter) Run(a About) *Run {
	if x == nil {
		return nil
	}
	r := &Run{x: x, source: Main, attrs: x.standard(a), prompt: x.promptID(a.Prompt)}
	if a.Subagent {
		r.source, r.agent, r.id = Subagent, a.Agent, a.ID
		if r.agent != "" && !a.BuiltinAgent && !x.cfg.details {
			r.agent = "custom"
		}
	}
	return r
}

// promptID is a UUID for a prompt, the same for each run that works on it.
func (x *Exporter) promptID(prompt string) string {
	if prompt == "" {
		return ""
	}
	h := sha256.Sum256([]byte(x.user + "\x00" + prompt))
	h[6], h[8] = h[6]&0x0f|0x40, h[8]&0x3f|0x80 // version 4
	return fmt.Sprintf("%x-%x-%x-%x-%x", h[:4], h[4:6], h[6:8], h[8:10], h[10:16])
}

// forKey is the context key of For.
type forKey struct{}

// For says what the requests under ctx are made for, such as compact.
func For(ctx context.Context, what string) context.Context {
	return context.WithValue(ctx, forKey{}, what)
}

// MadeFor is what For said, else Auxiliary.
func MadeFor(ctx context.Context) string {
	if s, _ := ctx.Value(forKey{}).(string); s != "" {
		return s
	}
	return Auxiliary
}

// standard are the attributes that everything has. No e-mail address and no
// account are among them.
func (x *Exporter) standard(a About) []Attr {
	out := []Attr{{"user.id", x.user}}
	if x.cfg.withSession && a.Session != "" {
		out = append(out, Attr{"session.id", a.Session})
	}
	if x.cfg.withVersion {
		out = append(out, Attr{"app.version", x.version})
	}
	if x.cfg.withEntrypoint && a.Entrypoint != "" {
		out = append(out, Attr{"app.entrypoint", a.Entrypoint})
	}
	if x.cfg.withResource {
		for _, r := range x.cfg.resource {
			if !has(out, r.K) {
				out = append(out, r)
			}
		}
	}
	return out
}

func (r *Run) add(metric string, v float64, attrs ...Attr) {
	if r != nil {
		r.x.add(metric, v, append(r.attrs[:len(r.attrs):len(r.attrs)], attrs...))
	}
}

// Started counts a conversation: how is fresh or resume.
func (r *Run) Started(how string) { r.add(sessionCount, 1, Attr{"start_type", how}) }

// Reply is an answer of a model.
type Reply struct {
	Model  string
	Effort string
	Usage  model.Usage
	USD    float64
	// Query is what asked (MadeFor), "" for the conversation itself.
	Query string
	Text  string // of the answer, sent only when the person asks for it
	Took  time.Duration
	// Lost: the answer broke off. Its tokens are paid for; it is no answered
	// request.
	Lost bool
}

// Reply counts tokens and cost, and tells of the request.
func (r *Run) Reply(p Reply) {
	if r == nil {
		return
	}
	r.Working()
	source := r.source
	if p.Query != "" {
		source = Auxiliary
	}
	attrs := []Attr{{"model", p.Model}, {"query_source", source}}
	if p.Effort != "" {
		attrs = append(attrs, Attr{"effort", p.Effort})
	}
	if r.agent != "" {
		attrs = append(attrs, Attr{"agent.name", r.agent})
	}
	r.add(costUsage, p.USD, attrs...)
	for _, k := range []struct {
		kind string
		n    int64
	}{{"input", p.Usage.InputTokens}, {"output", p.Usage.OutputTokens}, {"cacheRead", p.Usage.CacheRead}, {"cacheCreation", p.Usage.CacheWrite}} {
		r.add(tokenUsage, float64(k.n), append(attrs[:len(attrs):len(attrs)], Attr{"type", k.kind})...)
	}
	if !p.Lost {
		r.answered(p)
	}
}

// Changed counts lines that a turn added to files and took out.
func (r *Run) Changed(added, removed int, modelID string) {
	r.add(linesOfCode, float64(added), Attr{"type", "added"}, Attr{"model", modelID})
	r.add(linesOfCode, float64(removed), Attr{"type", "removed"}, Attr{"model", modelID})
}

// Committed and OpenedPR count a git commit and a pull request.
func (r *Run) Committed() { r.add(commits, 1) }
func (r *Run) OpenedPR()  { r.add(pullRequests, 1) }

// Working counts the time since the run began to work, or since the last
// Working, as active. Only a conversation's own runs count: a subagent works
// while its conversation waits for it.
func (r *Run) Working() { r.active(true) }

// Waiting counts up to now; from here on nobody works until Working.
func (r *Run) Waiting() { r.active(false) }

func (r *Run) active(goesOn bool) {
	if r == nil || r.source != Main {
		return
	}
	now := time.Now()
	r.mu.Lock()
	from := r.from
	r.from = time.Time{}
	if goesOn {
		r.from = now
	}
	r.mu.Unlock()
	if !from.IsZero() {
		r.add(activeTime, now.Sub(from).Seconds(), Attr{"type", "cli"})
	}
}
