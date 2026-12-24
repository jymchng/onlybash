package model

import (
	"context"
	"net/http"
	"strings"

	"github.com/jymchng/onlybash/internal/calls"
)

// Session-id headers sent on every model request, so a gateway can tell one
// conversation from another (Command Code's Provider API refuses requests
// without one: error session_id_required). The value is the conversation's
// session id: the same across --resume and --continue, a new one for a new
// or forked session, and the main conversation's for its subagents and
// teammates.
const (
	// HeaderSessionID is OnlyBash's own header.
	HeaderSessionID = "X-OnlyBash-Session-Id"
	// HeaderClaudeCodeSessionID is the header Claude Code sends; gateways
	// built for Claude Code read it. It is not sent to api.anthropic.com.
	HeaderClaudeCodeSessionID = "X-Claude-Code-Session-Id"
	// HeaderGenericSessionID is OpenCode's header.
	HeaderGenericSessionID = "X-Session-Id"
)

type sessionIDKey struct{}

// WithSessionID returns ctx carrying the conversation's session id for the
// model requests made under it. An id already on ctx is kept: a subagent or
// teammate run inside a conversation sends the main conversation's id. An
// empty id leaves ctx unchanged.
func WithSessionID(ctx context.Context, id string) context.Context {
	id = strings.TrimSpace(id)
	if id == "" || SessionIDFrom(ctx) != "" {
		return ctx
	}
	return context.WithValue(ctx, sessionIDKey{}, id)
}

// SessionIDFrom is the session id ctx carries, or "".
//
//go:noinline
func SessionIDFrom(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	id, _ := ctx.Value(sessionIDKey{}).(string)
	return id
}

// setSessionHeaders adds the session-id headers for the id r's context
// carries. Call it before the configured headers are applied, so a header
// the user configures under the same name wins.
func setSessionHeaders(r *http.Request) {
	id := SessionIDFrom(r.Context())
	if id == "" {
		return
	}
	calls.SetHeader(r.Header, HeaderSessionID, id)
	calls.SetHeader(r.Header, HeaderGenericSessionID, id)
	if !isAnthropicHost(r.URL.Hostname()) {
		calls.SetHeader(r.Header, HeaderClaudeCodeSessionID, id)
	}
}

// isAnthropicHost reports whether host is Anthropic's own API, which gets
// no Claude Code identity headers.
func isAnthropicHost(host string) bool {
	return strings.EqualFold(strings.TrimSuffix(host, "."), "api.anthropic.com")
}
