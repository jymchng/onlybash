package plugins

import (
	"encoding/json"
	"fmt"
	"path"
	"strings"

	"github.com/jymchng/onlybash/internal/mcp"
	"github.com/jymchng/onlybash/internal/skills"
)

// Runs lists every command and address the plugin would use, one line each
// and never shortened. Values are as written, so a ${VARIABLE} it would send
// somewhere is visible.
func (p *Plugin) Runs() []string {
	var out []string
	for _, s := range p.Servers {
		out = append(out, "MCP server "+Clean(s.Name)+": "+serverLine(s.Declared))
	}
	for _, h := range p.Hooks {
		out = append(out, hookLines(h.Hooks)...)
	}
	return out
}

func quoted(words ...string) string {
	out := make([]string, len(words))
	for i, w := range words {
		out[i] = Clean(w)
		if w == "" || strings.ContainsAny(w, " \t\n\"'") {
			b, _ := json.Marshal(w)
			out[i] = Clean(string(b))
		}
	}
	return strings.Join(out, " ")
}

func serverLine(c mcp.ServerConfig) string {
	var b strings.Builder
	extra, label := c.Env, "env"
	if c.Transport() == mcp.TypeStdio {
		b.WriteString("runs " + quoted(append([]string{c.Command}, c.Args...)...))
	} else {
		b.WriteString("connects to " + Clean(c.URL))
		extra, label = c.Headers, "headers"
	}
	if len(extra) > 0 {
		b.WriteString(" (" + label + ":")
		for _, k := range sortedKeys(extra) {
			b.WriteString(" " + quoted(k+"="+extra[k]))
		}
		b.WriteString(")")
	}
	return b.String()
}

func hookLines(raw json.RawMessage) []string {
	var events map[string]json.RawMessage
	if json.Unmarshal(raw, &events) != nil {
		return []string{"hooks (unreadable): " + Clean(string(raw))}
	}
	var out []string
	for _, ev := range sortedKeys(events) {
		var groups []struct {
			Matcher string            `json:"matcher"`
			Hooks   []json.RawMessage `json:"hooks"`
		}
		if json.Unmarshal(events[ev], &groups) != nil {
			out = append(out, "hook on "+Clean(ev)+" (unreadable): "+Clean(string(events[ev])))
			continue
		}
		for _, g := range groups {
			on := "hook on " + Clean(ev)
			if g.Matcher != "" {
				on += "(" + Clean(g.Matcher) + ")"
			}
			for _, h := range g.Hooks {
				var c struct {
					Type    string   `json:"type"`
					Command string   `json:"command"`
					Args    []string `json:"args"`
				}
				if json.Unmarshal(h, &c) == nil && c.Type == "command" && c.Command != "" {
					line := Clean(c.Command)
					if len(c.Args) > 0 {
						line += " " + quoted(c.Args...)
					}
					out = append(out, on+": runs "+line)
					continue
				}
				out = append(out, on+": "+Clean(string(h)))
			}
		}
	}
	return out
}

// passive reports files no program would run: prose and pictures.
func passive(p string) bool {
	switch strings.ToLower(path.Ext(p)) {
	case ".md", ".txt", ".png", ".jpg", ".jpeg", ".gif", ".svg", ".webp", ".ico":
		return true
	}
	return path.Base(p) == "LICENSE"
}

// programs are the files its commands (or the agent) could run.
func programs(t *Tree) []string {
	var out []string
	for _, p := range t.paths() {
		switch strings.ToLower(path.Ext(p)) {
		case ".sh", ".bash", ".py", ".js", ".mjs", ".cjs", ".ts", ".rb", ".pl", ".ps1", ".bat", ".cmd", ".exe", ".php", ".lua":
		default:
			if !t.Files[p].Exec || passive(p) {
				continue
			}
		}
		out = append(out, Clean(p))
	}
	return out
}

func names(list []skills.Skill) string {
	out := make([]string, len(list))
	for i, s := range list {
		out[i] = "/" + s.Name
	}
	return strings.Join(out, ", ")
}

const maxListed = 40

func listed(items []string) string {
	if len(items) > maxListed {
		return strings.Join(items[:maxListed], ", ") + fmt.Sprintf(" and %d more", len(items)-maxListed)
	}
	return strings.Join(items, ", ")
}

// Review is what a person reads before approving: what runs first, then
// everything else the plugin adds.
func Review(p *Plugin, t *Tree) []string {
	var out []string
	if p.Description != "" {
		out = append(out, Clean(p.Description), "")
	}
	if runs := p.Runs(); len(runs) > 0 {
		out = append(out, "It would run or connect to, with your rights:")
		for _, r := range runs {
			out = append(out, "  "+r)
		}
	} else {
		out = append(out, "It starts nothing by itself: no MCP servers and no hooks.")
	}
	if len(p.Hooks) > 0 {
		out = append(out, "  (hooks are not run by this version of OnlyBash; a later one may, and approving covers them)")
	}
	add := func(label, v string) {
		if v != "" {
			out = append(out, label+": "+v)
		}
	}
	out = append(out, "")
	add("Skills", names(p.Skills))
	add("Commands", names(p.Commands))
	var agents []string
	for _, a := range p.Agents {
		agents = append(agents, Clean(p.Name+":"+strings.TrimSuffix(path.Base(strings.ReplaceAll(a.Path, "\\", "/")), ".md")))
	}
	if len(agents) > 0 {
		add("Agents (not used by this version)", strings.Join(agents, ", "))
	}
	add("Programs in the package", listed(programs(t)))
	add("Not supported by OnlyBash", strings.Join(p.Unsupported, "; "))
	var skipped []string
	for _, s := range t.Skipped {
		skipped = append(skipped, Clean(s))
	}
	add("Left out", listed(skipped))
	for _, s := range p.Problems {
		out = append(out, "Problem: "+s)
	}
	var size int64
	for _, f := range t.Files {
		size += f.Size
	}
	out = append(out, fmt.Sprintf("%d files, %d KiB", len(t.Files), (size+1023)>>10))
	return out
}

// Changes compares an approved version with a new one: what runs first,
// then the files.
func Changes(oldP, newP *Plugin, oldT, newT *Tree) []string {
	var out []string
	before, after := map[string]bool{}, map[string]bool{}
	for _, r := range oldP.Runs() {
		before[r] = true
	}
	for _, r := range newP.Runs() {
		after[r] = true
	}
	for _, r := range sortedKeys(before) {
		if !after[r] {
			out = append(out, "  - "+r)
		}
	}
	for _, r := range sortedKeys(after) {
		if !before[r] {
			out = append(out, "  + "+r)
		}
	}
	if len(out) > 0 {
		out = append([]string{"What it runs or connects to changed:"}, out...)
	} else {
		out = append(out, "The commands it runs are the same.")
	}
	var code, prose []string
	all := map[string]bool{}
	for p := range oldT.Files {
		all[p] = true
	}
	for p := range newT.Files {
		all[p] = true
	}
	for _, p := range sortedKeys(all) {
		o, was := oldT.Files[p]
		n, is := newT.Files[p]
		mark := "~ "
		switch {
		case o == n:
			continue
		case !was:
			mark = "+ "
		case !is:
			mark = "- "
		}
		line := "  " + mark + Clean(p)
		if passive(p) && !n.Exec {
			prose = append(prose, line)
		} else {
			code = append(code, line)
		}
	}
	section := func(title string, lines []string) {
		if len(lines) == 0 {
			return
		}
		out = append(out, title)
		if len(lines) > 200 {
			lines = append(lines[:200:200], fmt.Sprintf("  … %d more", len(lines)-200))
		}
		out = append(out, lines...)
	}
	section("Programs and configuration changed:", code)
	section("Instructions and other files changed:", prose)
	return out
}
