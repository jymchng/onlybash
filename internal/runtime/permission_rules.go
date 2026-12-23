package runtime

// Claude Code's permission rules (settings "permissions": allow, ask,
// deny). A rule is a tool name, optionally with a specifier:
//
//	Bash                        every command
//	Bash(npm run test)          exactly that command
//	Bash(npm run *)             a glob: * matches anything, spaces included
//	Bash(npm run test:*)        Claude Code's older prefix form
//	Read(./.env)  Edit(src/**)  paths, gitignore-style: ./x and x are
//	                            relative to the project, /x too (Claude Code
//	                            reads /x from the project root), //x is
//	                            absolute, ~/x is in the home directory
//	Write(…)                    as Edit, for new files only
//	BashUnsandboxed(git push *) a command outside the sandbox (PRD-061); an
//	                            allow rule covers one simple command only
//	WebFetch(domain:example.com)
//	WebSearch
//	mcp__server  mcp__server__tool  (mcp__server__* also works)
//
// Deny wins over ask, ask over allow. Deny refuses in every mode, bypass
// included; ask prompts in every mode but bypass; allow lets the action
// run without a prompt (plan mode stays read-only).

import (
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	goruntime "runtime"
	"strings"
	"sync"
)

// PermissionRules are the merged allow/ask/deny lists.
type PermissionRules struct {
	Allow, Ask, Deny []string
	// Source says where a deny rule comes from, after "in": a file, or
	// "the agent file …". A rule without one is "in the settings".
	Source map[string]string

	mu    sync.RWMutex // tool calls run at once
	saved []string     // allow rules the person saved during the run
}

// source is where a deny rule comes from, for a refusal.
func (r *PermissionRules) source(rule string) string {
	if s := r.Source[rule]; s != "" {
		return s
	}
	return "the settings"
}

// deniesUnsandboxed reports whether a deny rule refuses every command
// outside the sandbox.
func (r *PermissionRules) deniesUnsandboxed() bool {
	if r == nil {
		return false
	}
	for _, rule := range r.Deny {
		name, spec, _ := strings.Cut(strings.TrimSpace(rule), "(")
		if spec = strings.TrimSuffix(spec, ")"); strings.TrimSpace(name) == ruleUnsandboxed && (spec == "" || spec == "*") {
			return true
		}
	}
	return false
}

// ruleDecision is what the rules say about one action.
type ruleDecision int

const (
	ruleNone ruleDecision = iota
	ruleAllow
	ruleAsk
	ruleDeny
)

// decide applies the rules to a tool call. tool is OnlyBash's tool name;
// detail is the command, path, URL or arguments; root is the project.
func (r *PermissionRules) decide(tool, detail, root string) (ruleDecision, string) {
	if r == nil {
		return ruleNone, ""
	}
	for _, list := range []struct {
		rules []string
		d     ruleDecision
	}{{r.Deny, ruleDeny}, {r.Ask, ruleAsk}, {r.allows(), ruleAllow}} {
		for _, rule := range list.rules {
			if ruleMatches(rule, tool, detail, root, list.d) {
				return list.d, rule
			}
		}
	}
	return ruleNone, ""
}

// ruleMatches reports whether rule covers the call. For a compound
// command, deny and ask match when any part matches; allow only when every
// part is matched or read-only.
func ruleMatches(rule, tool, detail, root string, d ruleDecision) bool {
	name, spec, hasSpec := strings.Cut(strings.TrimSpace(rule), "(")
	if hasSpec {
		spec = strings.TrimSuffix(spec, ")")
	}
	name = strings.TrimSpace(name)
	if strings.HasPrefix(name, "mcp__") {
		return mcpRuleMatches(name, tool)
	}
	if !ruleCovers(name, tool) {
		return false
	}
	if tool == unsandboxedAction && d == ruleAllow && !singleCommand(detail) {
		return false
	}
	if !hasSpec || spec == "" || spec == "*" {
		return true
	}
	switch tool {
	case "bash", unsandboxedAction:
		if d == ruleAllow && tool == unsandboxedAction {
			return commandMatches(spec, detail)
		}
		if d == ruleAllow {
			return allowRuleCovers(spec, detail)
		}
		segs := commandSegments(detail)
		if len(segs) == 0 {
			return false
		}
		if commandMatches(spec, detail) {
			return true
		}
		for _, s := range segs {
			if commandMatches(spec, s) {
				return true
			}
		}
		return false
	case "web_fetch":
		if host, ok := strings.CutPrefix(spec, "domain:"); ok {
			u, err := url.Parse(detail)
			if err != nil {
				return false
			}
			h := strings.ToLower(u.Hostname())
			host = strings.ToLower(host)
			if after, ok := strings.CutPrefix(host, "*."); ok {
				return h == after || strings.HasSuffix(h, "."+after)
			}
			return h == host
		}
		return globMatch(spec, detail)
	case "web_search":
		return globMatch(spec, detail)
	case "read", "write", "edit":
		return pathMatches(spec, detail, root)
	}
	return globMatch(spec, detail)
}

// ruleCovers maps Claude Code's tool names onto OnlyBash's.
func ruleCovers(name, tool string) bool {
	if tool == unsandboxedAction || name == ruleUnsandboxed {
		return tool == unsandboxedAction && name == ruleUnsandboxed
	}
	switch name {
	case "Bash":
		return tool == "bash"
	case "Edit":
		return tool == "edit" || tool == "write" // Edit covers every file change
	case "Write":
		return tool == "write"
	case "Read":
		return tool == "read"
	case "WebFetch":
		return tool == "web_fetch"
	case "WebSearch":
		return tool == "web_search"
	case "TodoWrite":
		return tool == "todo_write"
	}
	return strings.EqualFold(name, tool)
}

func mcpRuleMatches(rule, tool string) bool {
	if rule == tool {
		return true
	}
	if base, ok := strings.CutSuffix(rule, "*"); ok {
		return strings.HasPrefix(tool, base)
	}
	// mcp__server covers all of that server's tools.
	return strings.Count(rule, "__") == 1 && strings.HasPrefix(tool, rule+"__")
}

// commandMatches matches a Bash specifier against one command.
func commandMatches(spec, cmd string) bool {
	cmd = strings.TrimSpace(cmd)
	if prefix, ok := strings.CutSuffix(spec, ":*"); ok {
		return cmd == prefix || strings.HasPrefix(cmd, prefix+" ")
	}
	return globMatch(spec, cmd)
}

// globMatch is * as "anything", newlines included.
func globMatch(pattern, s string) bool {
	re := "(?s)^" + strings.ReplaceAll(regexp.QuoteMeta(pattern), `\*`, ".*") + "$"
	ok, _ := regexp.MatchString(re, s)
	return ok
}

// pathMatches matches a gitignore-style path specifier.
func pathMatches(spec, p, root string) bool {
	abs := p
	if !filepath.IsAbs(abs) {
		abs = filepath.Join(root, p)
	}
	abs = filepath.Clean(abs)
	var base string
	switch {
	case strings.HasPrefix(spec, "//"):
		base, spec = "/", spec[2:]
		if goruntime.GOOS == "windows" {
			// //c/Users/x and //C:/Users/x, or any drive without a letter.
			base = filepath.VolumeName(abs) + `\`
			if drive, rest, ok := strings.Cut(spec, "/"); ok && len(strings.TrimSuffix(drive, ":")) == 1 {
				base, spec = drive[:1]+`:\`, rest
			}
		}
	case strings.HasPrefix(spec, "~/"):
		home, _ := os.UserHomeDir()
		base, spec = home, spec[2:]
	case strings.HasPrefix(spec, "./"):
		base, spec = root, spec[2:]
	case strings.HasPrefix(spec, "/"):
		base, spec = root, spec[1:]
	default:
		// No anchor: matches at any depth, as in .gitignore.
		base = root
		if !strings.HasPrefix(spec, "**/") {
			spec = "**/" + spec
		}
	}
	rel, err := filepath.Rel(base, abs)
	if err != nil || strings.HasPrefix(rel, "..") {
		return false
	}
	return pathGlob(filepath.ToSlash(spec), filepath.ToSlash(rel))
}

// pathGlob: * within a segment, ** across segments, a trailing / or /**
// for a directory's contents.
func pathGlob(pattern, rel string) bool {
	pattern = strings.TrimSuffix(pattern, "/")
	var b strings.Builder
	if goruntime.GOOS == "windows" || goruntime.GOOS == "darwin" {
		b.WriteString("(?i)") // .ENV opens .env there
	}
	b.WriteString("^")
	for i := 0; i < len(pattern); i++ {
		switch c := pattern[i]; {
		case c == '*' && i+1 < len(pattern) && pattern[i+1] == '*':
			i++
			if i+1 < len(pattern) && pattern[i+1] == '/' {
				i++
				b.WriteString("(?:.*/)?")
			} else {
				b.WriteString(".*")
			}
		case c == '*':
			b.WriteString("[^/]*")
		case c == '?':
			b.WriteString("[^/]")
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	b.WriteString("(?:/.*)?$") // a directory covers what is inside it
	ok, _ := regexp.MatchString(b.String(), rel)
	return ok
}
