package telemetry

import (
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/jymchng/onlybash/internal/model"
)

const (
	redacted = "<REDACTED>"

	batchEvents = 512
	batchBytes  = 4 << 20
	// What waits for a collector that is away: beyond it the oldest go.
	queueEvents = 2048
	queueBytes  = 16 << 20
)

// record is an event that waits to be sent.
type record struct {
	m    message
	size int
}

// event queues an event of the run.
func (r *Run) event(name string, attrs ...Attr) {
	if r == nil || r.x.cfg.logs == nil {
		return
	}
	now := time.Now()
	all := append(slices.Clone(r.attrs), Attr{"event.name", name}, Attr{"event.timestamp", now.UTC().Format("2006-01-02T15:04:05.000Z")})
	if r.prompt != "" {
		all = append(all, Attr{"prompt.id", r.prompt})
	}
	if r.id != "" {
		all = append(all, Attr{"agent_id", r.id})
	}
	size := 0
	for i := range attrs {
		if s, ok := attrs[i].V.(string); ok {
			s = r.x.cut(s)
			attrs[i].V, size = s, size+len(s)
		}
	}
	x := r.x
	x.mu.Lock()
	all = append(append(all, Attr{"event.sequence", x.sequence}), attrs...)
	x.sequence++
	x.events = append(x.events, record{message{{1, "timeUnixNano", fixed(now.UnixNano())}, {11, "observedTimeUnixNano", fixed(now.UnixNano())},
		{2, "severityNumber", enum(9)}, {3, "severityText", "INFO"}, {5, "body", anyValue("claude_code." + name)}, attributes(6, all),
		{12, "eventName", "claude_code." + name}}, size})
	x.waiting += size
	x.bound()
	full := len(x.events) >= batchEvents || x.waiting >= batchBytes
	x.mu.Unlock()
	if full {
		select {
		case x.wake <- struct{}{}:
		default:
		}
	}
}

// bound drops the oldest of too many events.
func (x *Exporter) bound() {
	n := 0
	for len(x.events)-n > queueEvents || x.waiting > queueBytes && n < len(x.events) {
		x.waiting -= x.events[n].size
		n++
	}
	x.events = slices.Delete(x.events, 0, n)
	x.dropped += n
}

// cut limits a text to so many UTF-16 units, as Claude Code counts.
func (x *Exporter) cut(s string) string {
	if len(s) <= x.cfg.contentMax { // it cannot have more units than bytes
		return s
	}
	n := 0
	for i, r := range s {
		if n += max(1, utf16.RuneLen(r)); n > x.cfg.contentMax {
			return s[:i]
		}
	}
	return s
}

// sendEvents sends all that wait. What a collector that is away did not get
// waits on.
func (x *Exporter) sendEvents() error {
	for {
		x.mu.Lock()
		n, size := 0, 0
		for n < min(len(x.events), batchEvents) && (n == 0 || size+x.events[n].size <= batchBytes) {
			size += x.events[n].size
			n++
		}
		batch := slices.Clone(x.events[:n])
		x.events = slices.Delete(x.events, 0, n)
		x.waiting -= size
		dropped := x.dropped
		x.mu.Unlock()
		if n == 0 {
			return nil
		}
		err := x.post(x.cfg.logs, x.logsRequest(batch))
		if err != nil {
			if !errors.As(err, new(refused)) {
				x.mu.Lock()
				x.events = append(batch, x.events...)
				x.waiting += size
				x.bound()
				x.mu.Unlock()
			}
			return err
		}
		if dropped > 0 {
			x.log.Warn("OpenTelemetry: the oldest events were left out, since the collector was away for too long", "events", dropped)
			x.mu.Lock()
			x.dropped -= dropped
			x.mu.Unlock()
		}
	}
}

func (x *Exporter) logsRequest(batch []record) message {
	records := make([]message, len(batch))
	for i, r := range batch {
		records[i] = r.m
	}
	return message{{1, "resourceLogs", []message{{{1, "resource", x.resource}, {2, "scopeLogs", []message{{
		{1, "scope", message{{1, "name", scope}, {2, "version", x.version}}}, {2, "logRecords", records}}}}}}}}
}

// orRedacted is s if the person asked for it.
func orRedacted(s string, asked bool) string {
	if asked {
		return s
	}
	return redacted
}

// Prompted tells of a prompt. midTurn is one that a running turn took up.
func (r *Run) Prompted(text string, midTurn bool) {
	if r == nil {
		return
	}
	shown := orRedacted(text, r.x.cfg.prompts)
	attrs := []Attr{{"prompt_length", units(text)}, {"prompt", shown}, {"prompt_text", shown}}
	if midTurn {
		attrs = append(attrs, Attr{"delivery.mode", "mid_turn"})
	}
	r.event("user_prompt", attrs...)
}

func units(s string) (n int) {
	for _, r := range s {
		n += max(1, utf16.RuneLen(r))
	}
	return n
}

// answered tells of a reply, and of its text if it has one.
func (r *Run) answered(p Reply) {
	about := r.asked(p.Model, p.Effort, p.Query)
	r.event("api_request", append([]Attr{{"cost_usd", p.USD}, {"cost_usd_micros", int64(p.USD*1e6 + 0.5)}, {"duration_ms", p.Took.Milliseconds()},
		{"input_tokens", p.Usage.InputTokens}, {"output_tokens", p.Usage.OutputTokens}, {"cache_read_tokens", p.Usage.CacheRead},
		{"cache_creation_tokens", p.Usage.CacheWrite}}, about...)...)
	if strings.TrimSpace(p.Text) != "" {
		r.event("assistant_response", Attr{"response_length", units(p.Text)}, Attr{"response", orRedacted(p.Text, r.x.cfg.answers)},
			Attr{"model", p.Model}, Attr{"query_source", r.subsystem(p.Query)})
	}
}

// subsystem is the query_source of an event: compact and the like, the
// subagent's name, or the conversation.
func (r *Run) subsystem(query string) string {
	switch {
	case query != "":
		return query
	case r.source == Subagent && r.agent != "":
		return r.agent
	case r.source == Subagent:
		return Subagent
	}
	return "repl_main_thread"
}

func (r *Run) asked(modelID, effort, query string) []Attr {
	attrs := []Attr{{"model", modelID}, {"speed", "normal"}, {"query_source", r.subsystem(query)}}
	if effort != "" {
		attrs = append(attrs, Attr{"effort", effort})
	}
	if r.agent != "" {
		attrs = append(attrs, Attr{"agent.name", r.agent})
	}
	return attrs
}

// RequestFailed tells of a request that the provider did not answer, by the
// kind of the failure: its text can repeat the conversation or an address.
func (r *Run) RequestFailed(modelID, effort, query string, err error, took time.Duration) {
	if r == nil || err == nil {
		return
	}
	kind := "the request failed"
	for _, k := range []struct {
		err  error
		text string
	}{{model.ErrContextOverflow, "the conversation is too long for the model"}, {model.ErrRateLimited, "rate limited"}, {model.ErrUnavailable, "the model is not available"},
		{model.ErrInvalidRequest, "invalid request"}, {model.ErrTransient, "the connection broke"}} {
		if errors.Is(err, k.err) {
			kind = k.text
			break
		}
	}
	r.event("api_error", append([]Attr{{"error", kind}, {"duration_ms", took.Milliseconds()}}, r.asked(modelID, effort, query)...)...)
}

// Call is a tool call.
type Call struct {
	ID   string
	Tool string // the tool's name; "" for one of an MCP server
	// Server and ServerTool name an MCP server's tool. They are the
	// person's: they go out only with OTEL_LOG_TOOL_DETAILS.
	Server, ServerTool string
	Arguments          string // JSON; the same holds for it
	Mode               string // the permission mode
}

func (r *Run) call(c Call) []Attr {
	name, source := c.Tool, "builtin"
	if name == "" {
		name, source = "mcp_tool", "mcp"
	}
	attrs := []Attr{{"tool_name", name}, {"tool_use_id", c.ID}, {"tool_source", source}}
	if !r.x.cfg.details {
		return attrs
	}
	args := map[string]any{}
	_ = json.Unmarshal([]byte(c.Arguments), &args)
	params := map[string]any{}
	take := func(as, from string) {
		if v, ok := args[from]; ok {
			params[as] = v
		}
	}
	switch {
	case c.Tool == "":
		params["mcp_server_name"], params["mcp_tool_name"] = c.Server, c.ServerTool
	case c.Tool == "Bash":
		take("full_command", "command")
		if s, _ := args["command"].(string); strings.TrimSpace(s) != "" {
			params["bash_command"] = strings.Fields(s)[0]
		}
		take("timeout", "timeout_seconds")
		take("description", "description")
		take("dangerouslyDisableSandbox", "unsandboxed")
	case c.Tool == "skill":
		take("skill_name", "name")
	case c.Tool == "task":
		take("subagent_type", "agent_id")
	}
	if len(params) > 0 {
		b, _ := json.Marshal(params)
		attrs = append(attrs, Attr{"tool_parameters", string(b)})
	}
	return attrs
}

// Decided tells whether a call was let run and who decided that: config, hook,
// user_permanent, user_temporary, user_abort or user_reject.
func (r *Run) Decided(c Call, accepted bool, source string) {
	if r == nil {
		return
	}
	decision := "reject"
	if accepted {
		decision = "accept"
	}
	r.event("tool_decision", append(r.call(c), Attr{"decision", decision}, Attr{"source", source}, Attr{"permission_mode", modeName(c.Mode)})...)
}

// Outcome is what came of a call that ran.
type Outcome struct {
	Failed bool
	Error  string // its text goes out only with OTEL_LOG_TOOL_DETAILS
	Source string // who let it run
	Size   int    // bytes of the result
	Took   time.Duration
}

// Finished tells of a call that ran.
func (r *Run) Finished(c Call, o Outcome) {
	if r == nil {
		return
	}
	success := "true"
	if o.Failed {
		success = "false"
	}
	attrs := append(r.call(c), Attr{"success", success}, Attr{"duration_ms", o.Took.Milliseconds()}, Attr{"decision_type", "accept"}, Attr{"decision_source", o.Source},
		Attr{"tool_input_size_bytes", len(c.Arguments)}, Attr{"tool_result_size_bytes", o.Size})
	if o.Failed {
		kind := "Error"
		if c.Tool == "Bash" {
			kind = "ShellError"
		}
		attrs = append(attrs, Attr{"error_type", kind})
	}
	if r.x.cfg.details {
		if o.Failed && o.Error != "" {
			attrs = append(attrs, Attr{"error", o.Error})
		}
		attrs = append(attrs, Attr{"tool_input", shortened(c.Arguments)})
	}
	r.event("tool_result", attrs...)
}

// shortened is a call's arguments with long values cut, at most about 4 K.
func shortened(arguments string) string {
	var args map[string]any
	if json.Unmarshal([]byte(arguments), &args) != nil {
		return "" // not whole: it says nothing that can be relied on
	}
	const longest, all = 512, 4096
	size := 0
	for _, k := range slices.Sorted(maps.Keys(args)) {
		text, isText := args[k].(string)
		if !isText {
			b, _ := json.Marshal(args[k])
			text = string(b)
		}
		if cut := []rune(text); len(cut) > longest {
			text = string(cut[:longest]) + "…"
			args[k] = text
		}
		if size += len(k) + len(text); size > all {
			delete(args, k)
		}
	}
	b, _ := json.Marshal(args)
	return string(b)
}

func modeName(m string) string {
	if m == "manual" || m == "" {
		return "default"
	}
	return m
}

// ModeChanged tells of another permission mode.
func (r *Run) ModeChanged(from, to string) {
	if r == nil || modeName(from) == modeName(to) {
		return
	}
	r.event("permission_mode_changed", Attr{"from_mode", modeName(from)}, Attr{"to_mode", modeName(to)})
}

// Compacted tells of a conversation that was summarised, or could not be.
func (r *Run) Compacted(auto, failed bool, took time.Duration, before, after int) {
	if r == nil {
		return
	}
	trigger, success := "manual", "true"
	if auto {
		trigger = "auto"
	}
	if failed {
		success = "false"
	}
	attrs := []Attr{{"trigger", trigger}, {"success", success}, {"duration_ms", took.Milliseconds()}}
	if before > 0 {
		attrs = append(attrs, Attr{"pre_tokens", before})
	}
	if failed {
		attrs = append(attrs, Attr{"error", "the conversation could not be summarised"})
	} else {
		attrs = append(attrs, Attr{"post_tokens", after})
	}
	r.event("compaction", attrs...)
}
