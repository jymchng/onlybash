// Package mcp connects OnlyBash agents to Model Context Protocol servers, as
// Claude Code does: each configured server's tools are offered to the model
// as mcp__<server>__<tool>. Servers are configured in Claude Code's format,
//
//	{"mcpServers": {
//	  "github": {"type": "http", "url": "https://api.githubcopilot.com/mcp/",
//	             "headers": {"Authorization": "Bearer ${GITHUB_TOKEN}"}},
//	  "files":  {"command": "npx", "args": ["-y", "@modelcontextprotocol/server-filesystem", "."],
//	             "env": {"DEBUG": "${DEBUG:-0}"}}
//	}}
//
// in a settings file (user and local scope) or a project's .mcp.json
// (project scope, shared with Claude Code). Project servers start only once
// approved, because a cloned repository must not be able to run commands on
// its own: see Approved.
//
// The client speaks JSON-RPC 2.0 over stdio (newline-delimited), over
// Streamable HTTP (JSON or SSE responses, Mcp-Session-Id) and over WebSocket,
// standard library only.
package mcp

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/lazyregexp"
)

// ProjectFile is the project-scope server file, as in Claude Code.
const ProjectFile = ".mcp.json"

// Transport types.
const (
	TypeStdio = "stdio"
	TypeHTTP  = "http"
	TypeSSE   = "sse"
	TypeWS    = "ws"
)

// Scope says where a server is configured.
type Scope string

// Scopes, highest precedence first (as in Claude Code: local > project > user).
const (
	ScopeLocal   Scope = "local"
	ScopeProject Scope = "project"
	ScopeUser    Scope = "user"
	// ScopeDynamic is a server given for one conversation (--mcp-config).
	ScopeDynamic Scope = "dynamic"
	// ScopePlugin is a server from an enabled plugin.
	ScopePlugin Scope = "plugin"
)

// ParseConfigArg reads one --mcp-config value: a JSON string, or the path
// of a file holding {"mcpServers": {...}}. Relative paths resolve from dir.
func ParseConfigArg(arg, dir string) (map[string]ServerConfig, error) {
	data := []byte(strings.TrimSpace(arg))
	if len(data) == 0 || data[0] != '{' {
		path := arg
		if !filepath.IsAbs(path) {
			path = filepath.Join(dir, path)
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, errs.Errorf("MCP config file not found: %s", path)
		}
		data = b
	}
	var f struct {
		MCPServers *map[string]ServerConfig `json:"mcpServers"`
	}
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, errs.Errorf("mcpServers: %v", err)
	}
	if f.MCPServers == nil {
		return nil, errs.Errorf("mcpServers: expected an object of servers")
	}
	return *f.MCPServers, nil
}

// ServerConfig is one server entry.
type ServerConfig struct {
	// Type is stdio, http, sse or ws; empty means stdio when Command is set and
	// http when URL is.
	Type    string            `json:"type,omitempty"`
	Command string            `json:"command,omitempty"`
	Args    []string          `json:"args,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
	URL     string            `json:"url,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
	// HeadersHelper is a shell command whose output, a JSON object, is added
	// to Headers at each connection.
	HeadersHelper string `json:"headersHelper,omitempty"`
	// Cwd is where a stdio server starts: the project's folder, or a path
	// from there.
	Cwd string `json:"cwd,omitempty"`
	// Auth is "oauth" for a server that takes a user's OAuth (browser sign-in,
	// token stored in mcp-auth.json); empty means static Headers only.
	Auth string `json:"auth,omitempty"`
	// OAuth configures the sign-in when Auth is "oauth" (all optional).
	OAuth *OAuthConfig `json:"oauth,omitempty"`
	// Disabled keeps an entry without starting it.
	Disabled bool `json:"disabled,omitempty"`
	// ToolLoading is eager (every tool's schema is sent with each request) or
	// on-demand (only the tools' names are). Empty leaves it to AlwaysLoad, the
	// tools and ENABLE_TOOL_SEARCH.
	ToolLoading string `json:"toolLoading,omitempty"`
	// AlwaysLoad is Claude Code's setting for it: true sends every schema,
	// false does not follow a tool's own wish to be sent.
	AlwaysLoad *bool `json:"alwaysLoad,omitempty"`
	// BareElicitationCapability says to the server only that it may ask
	// questions, not of which kinds: Java servers of before 2026 refuse those.
	BareElicitationCapability bool `json:"bareElicitationCapability,omitempty"`
}

// ToolLoading values.
const (
	LoadEager    = "eager"
	LoadOnDemand = "on-demand"
)

// loading says how t is loaded, "" when ENABLE_TOOL_SEARCH decides.
func (e *Entry) loading(t *Tool) string {
	c := &e.Config
	if c.ToolLoading != "" {
		return c.ToolLoading
	}
	var meta map[string]json.RawMessage
	_ = json.Unmarshal(t.Meta, &meta)
	wish := string(meta["anthropic/alwaysLoad"])
	switch {
	case c.AlwaysLoad == nil && wish == "true",
		// As documented, a tool's false counts for these servers only.
		c.AlwaysLoad != nil && *c.AlwaysLoad && (wish != "false" || e.Scope != ScopeDynamic && e.Scope != ScopePlugin):
		return LoadEager
	}
	return ""
}

// OnDemand reports whether the server's tools are always loaded on demand.
func (c ServerConfig) OnDemand() bool { return c.ToolLoading == LoadOnDemand }

// OAuthEnabled reports whether the server uses OAuth.
func (c ServerConfig) OAuthEnabled() bool {
	return strings.EqualFold(strings.TrimSpace(c.Auth), "oauth")
}

// Transport resolves Type.
func (c ServerConfig) Transport() string {
	switch t := strings.ToLower(c.Type); t {
	case "", "local":
		if c.URL != "" && c.Command == "" {
			return TypeHTTP
		}
		return TypeStdio
	case "streamable-http", "streamablehttp", "streamable_http":
		return TypeHTTP
	default:
		return t
	}
}

// Validate reports a config that cannot start.
func (c ServerConfig) Validate() error {
	switch c.ToolLoading {
	case "", LoadEager, LoadOnDemand:
	default:
		return errs.Errorf("unknown toolLoading %q (want eager or on-demand)", c.ToolLoading)
	}
	switch c.Transport() {
	case TypeStdio:
		if c.Command == "" {
			return errors.New("stdio server needs a command")
		}
	case TypeHTTP, TypeSSE:
		if c.URL == "" {
			return errs.Errorf("%s server needs a url", c.Transport())
		}
	case TypeWS:
		switch {
		case c.URL == "":
			return errors.New("ws server needs a url")
		case c.OAuthEnabled():
			return errors.New("a ws server cannot sign in with OAuth: give it a token in headers or by headersHelper, or use its http address")
		}
	default:
		return errs.Errorf("unknown transport %q (want stdio, http, sse or ws)", c.Type)
	}
	return nil
}

// Expanded returns c with ${VAR} and ${VAR:-default} expanded from lookup
// in the command, args, cwd, env values, URL and headers, as Claude Code expands
// .mcp.json. A variable with no value and no default is an error, so a
// missing token is reported rather than sent empty.
func (c ServerConfig) Expanded(lookup func(string) (string, bool)) (ServerConfig, error) {
	var missing []string
	exp := func(s string) string {
		return varRE.ReplaceAllStringFunc(s, func(m string) string {
			sub := varRE.FindStringSubmatch(m)
			if v, ok := lookup(sub[1]); ok && v != "" {
				return v
			}
			if sub[2] != "" {
				return sub[3]
			}
			missing = append(missing, sub[1])
			return ""
		})
	}
	out := c
	out.Command, out.URL, out.Cwd = exp(c.Command), exp(c.URL), exp(c.Cwd)
	out.Args = make([]string, len(c.Args))
	for i, a := range c.Args {
		out.Args[i] = exp(a)
	}
	out.Env = expandMap(c.Env, exp)
	out.Headers = expandMap(c.Headers, exp)
	if len(missing) > 0 {
		return out, errs.Errorf("unset environment variable(s): %s", strings.Join(dedupe(missing), ", "))
	}
	return out, nil
}

var varRE = lazyregexp.New(`\$\{([A-Za-z_][A-Za-z0-9_]*)(:-([^}]*))?\}`)

func expandMap(m map[string]string, exp func(string) string) map[string]string {
	if m == nil {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = exp(v)
	}
	return out
}

func dedupe(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// Hash identifies a config, so a changed entry gets a fresh connection.
func (c ServerConfig) Hash() string {
	b, _ := json.Marshal(c)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:8])
}

// File is the {"mcpServers": {...}} document of .mcp.json.
type File struct {
	MCPServers map[string]ServerConfig `json:"mcpServers"`
}

// ReadProjectFile reads <dir>/.mcp.json; a missing file is no servers.
func ReadProjectFile(dir string) (map[string]ServerConfig, error) {
	if dir == "" {
		return nil, nil
	}
	data, err := os.ReadFile(filepath.Join(dir, ProjectFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var f File
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, errs.Errorf("%s: %w", filepath.Join(dir, ProjectFile), err)
	}
	return f.MCPServers, nil
}

// WriteProjectFile adds (cfg non-nil) or removes a server in <dir>/.mcp.json,
// keeping the other entries.
func WriteProjectFile(dir, name string, cfg *ServerConfig) error {
	path := filepath.Join(dir, ProjectFile)
	doc := map[string]any{}
	if data, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(data, &doc); err != nil {
			return errs.Errorf("%s: %w", path, err)
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	servers, _ := doc["mcpServers"].(map[string]any)
	if servers == nil {
		servers = map[string]any{}
	}
	if cfg == nil {
		if _, ok := servers[name]; !ok {
			return errs.Errorf("no MCP server %q in %s", name, path)
		}
		delete(servers, name)
	} else {
		servers[name] = cfg
	}
	doc["mcpServers"] = servers
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	return disk.Overwrite(path, append(data, '\n'), 0o644)
}

// Approval is the project-server consent policy from settings, named as in
// Claude Code.
type Approval struct {
	EnableAll bool     // enableAllProjectMcpServers
	Enabled   []string // enabledMcpjsonServers
	Disabled  []string // disabledMcpjsonServers
}

// Approved reports whether a project server may start: not disabled, and
// either all project servers are enabled or this one is listed.
func (a Approval) Approved(name string) bool {
	for _, n := range a.Disabled {
		if n == name {
			return false
		}
	}
	if a.EnableAll {
		return true
	}
	for _, n := range a.Enabled {
		if n == name {
			return true
		}
	}
	return false
}

// Entry is a configured server with its scope.
type Entry struct {
	Name   string       `json:"name"`
	Scope  Scope        `json:"scope"`
	Config ServerConfig `json:"config"`
	// NeedsApproval is set for a project server not yet approved.
	NeedsApproval bool `json:"needs_approval,omitempty"`
	// Reason says why a server approved by name needs approval again.
	Reason string `json:"reason,omitempty"`
	// ApprovalHash is what an approval of a project server covers.
	ApprovalHash string `json:"approval_hash,omitempty"`
	// Source is the file it came from.
	Source string `json:"source,omitempty"`
	// Managed is set for one of the managed settings.
	Managed bool `json:"-"`
	// Blocked says why it must not start (Policy).
	Blocked string `json:"blocked,omitempty"`
	// Root is the folder of the plugin it came from.
	Root string `json:"-"`
	// Secrets are values in Config that nobody is to see: a plugin's
	// sensitive options.
	Secrets []string `json:"-"`
	// Agent is the agent whose file has it, in a list to look at: such a
	// server starts with the agent, not for the list.
	Agent string `json:"-"`
	// Holder is the run that an agent's own server is for (Manager.Leave).
	Holder string `json:"-"`
}

// Shown is Config for a person to read, without the secrets.
func (e *Entry) Shown() ServerConfig {
	c := e.Config
	if len(e.Secrets) == 0 {
		return c
	}
	c.Command, c.URL, c.Cwd = e.hide(c.Command), e.hide(c.URL), e.hide(c.Cwd)
	c.Args = slices.Clone(c.Args)
	for i := range c.Args {
		c.Args[i] = e.hide(c.Args[i])
	}
	for _, m := range []*map[string]string{&c.Env, &c.Headers} {
		*m = maps.Clone(*m)
		for k, v := range *m {
			(*m)[k] = e.hide(v)
		}
	}
	return c
}

// hide takes the secrets out of a text about the entry.
func (e *Entry) hide(s string) string {
	for _, x := range e.Secrets {
		s = strings.ReplaceAll(s, x, "***")
	}
	return s
}

// Merge combines the scopes: a name defined in a higher-precedence scope
// hides the same name below it (local > project > user).
func Merge(local, project, user map[string]ServerConfig, approval Approval, projectSource string) []Entry {
	seen := map[string]bool{}
	var out []Entry
	add := func(m map[string]ServerConfig, sc Scope, source string) {
		names := make([]string, 0, len(m))
		for n := range m {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			if seen[n] {
				continue
			}
			seen[n] = true
			e := Entry{Name: n, Scope: sc, Config: m[n], Source: source}
			if sc == ScopeProject && !approval.Approved(n) {
				e.NeedsApproval = true
			}
			out = append(out, e)
		}
	}
	add(local, ScopeLocal, "")
	add(project, ScopeProject, projectSource)
	add(user, ScopeUser, "")
	sort.SliceStable(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// ToolName is the model-facing name of a server's tool:
// mcp__<server>__<tool>, restricted to [A-Za-z0-9_-] and 64 characters,
// which every provider accepts.
func ToolName(server, tool string) string {
	n := "mcp__" + sanitize(server) + "__" + sanitize(tool)
	if len(n) > 64 {
		sum := sha256.Sum256([]byte(n))
		n = n[:55] + "_" + hex.EncodeToString(sum[:4])
	}
	return n
}

var unsafeRE = lazyregexp.New(`[^A-Za-z0-9_-]`)

// SafeName is s with every character a tool name may not have replaced, as
// in ToolName.
func SafeName(s string) string { return sanitize(s) }

func sanitize(s string) string { return unsafeRE.ReplaceAllString(s, "_") }

// ValidName reports whether name is usable as a server name.
func ValidName(name string) bool {
	return name != "" && len(name) <= 48 && !unsafeRE.MatchString(name) && !strings.Contains(name, "__")
}
