package plugins

import (
	"encoding/json"
	"fmt"
	"path"
	"strings"

	"github.com/jymchng/onlybash/internal/calls"
	"github.com/jymchng/onlybash/internal/mcp"
	"github.com/jymchng/onlybash/internal/skills"
)

// Runs lists every command and address the plugin would use, one line each
// and never shortened. Values are as written, so a ${VARIABLE} it would send
// somewhere is visible.
func (p *Plugin) Runs() []string { return p.runs(asIs) }

// asIs says a sentence in English. The review in another language gets a
// function that translates each sentence of the program, with its places for
// what is from the plugin; it also gets texts written elsewhere, whole, and
// may not know them.
func asIs(text string) string { return text }

func (p *Plugin) runs(say func(string) string) []string {
	var out []string
	for _, s := range p.Servers {
		line := fmt.Sprintf(say("MCP server %s: %s"), Clean(s.Name), serverLine(s.Declared, say))
		if s.bundle != "" {
			line += " (" + fmt.Sprintf(say("from the bundle %s"), Clean(s.bundle))
			for _, key := range s.exposed {
				line += fmt.Sprintf(say("; the secret %s stands in its command line, where other programs on this computer can read it"), Clean(key))
			}
			line += ")"
		}
		out = append(out, line)
	}
	for _, l := range p.languages {
		out = append(out, say(l))
	}
	for _, h := range p.Hooks {
		out = append(out, hookLines(h.Hooks, say)...)
	}
	return append(out, p.programLines(say)...)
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

func serverLine(c mcp.ServerConfig, say func(string) string) string {
	var b calls.Builder
	extra, label := c.Env, "env"
	if c.Transport() == mcp.TypeStdio {
		b.WriteString(fmt.Sprintf(say("runs %s"), quoted(append([]string{c.Command}, c.Args...)...)))
	} else {
		b.WriteString(fmt.Sprintf(say("connects to %s"), Clean(c.URL)))
		extra, label = c.Headers, "headers"
	}
	if len(extra) > 0 {
		b.WriteString(" (" + label + ":")
		for _, k := range sortedKeys(extra) {
			b.WriteString(" " + quoted(k+"="+extra[k]))
		}
		b.WriteString(")")
	}
	if c.Cwd != "" {
		b.WriteString(fmt.Sprintf(say(" in %s"), quoted(c.Cwd)))
	}
	if c.HeadersHelper != "" {
		b.WriteString(fmt.Sprintf(say("; runs for its headers: %s"), Clean(c.HeadersHelper)))
	}
	return b.String()
}

// hookLines shows each hook as the runner will read it: by exact key (a
// "Command" beside "command" has no effect there), with everything that
// decides when it runs and what a failure does.
func hookLines(raw json.RawMessage, say func(string) string) []string {
	var events map[string]json.RawMessage
	if json.Unmarshal(raw, &events) != nil {
		return []string{fmt.Sprintf(say("hooks (unreadable): %s"), Clean(string(raw)))}
	}
	var out []string
	for _, ev := range sortedKeys(events) {
		var groups []map[string]json.RawMessage
		if json.Unmarshal(events[ev], &groups) != nil {
			out = append(out, fmt.Sprintf(say("hook on %s (unreadable): %s"), Clean(ev), Clean(string(events[ev]))))
			continue
		}
		for _, g := range groups {
			on := Clean(ev)
			var matcher string
			if m := g["matcher"]; json.Unmarshal(m, &matcher) != nil && set(m) {
				matcher = string(m)
			}
			if matcher != "" {
				on += "(" + Clean(matcher) + ")"
			}
			var list []json.RawMessage
			if json.Unmarshal(g["hooks"], &list) != nil {
				out = append(out, fmt.Sprintf(say("hook on %s (unreadable): %s"), on, Clean(string(g["hooks"]))))
				continue
			}
			for _, h := range list {
				out = append(out, fmt.Sprintf(say("hook on %s: %s"), on, hookLine(h, say)))
			}
		}
	}
	return out
}

func hookLine(raw json.RawMessage, say func(string) string) string {
	whole := Clean(string(raw))
	var f map[string]json.RawMessage
	var kind, command string
	var args []string
	if json.Unmarshal(raw, &f) != nil || json.Unmarshal(f["type"], &kind) != nil || kind != "command" ||
		json.Unmarshal(f["command"], &command) != nil || command == "" || set(f["args"]) && json.Unmarshal(f["args"], &args) != nil {
		return whole
	}
	line := fmt.Sprintf(say("runs %s"), Clean(command))
	if len(args) > 0 {
		line += " " + quoted(args...)
	}
	var more []string
	for _, k := range []string{"if", "timeout", "onFailure", "async"} {
		if set(f[k]) {
			more = append(more, k+" "+Clean(string(f[k])))
		}
	}
	if len(more) > 0 {
		line += " (" + strings.Join(more, ", ") + ")"
	}
	return line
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

func fileNames(plugin string, files []string) string {
	out := make([]string, len(files))
	for i, f := range files {
		out[i] = Clean(plugin + ":" + strings.TrimSuffix(path.Base(f), path.Ext(f)))
	}
	return strings.Join(out, ", ")
}

const maxListed = 40

func listed(items []string, say func(string) string) string {
	if len(items) > maxListed {
		return strings.Join(items[:maxListed], ", ") + fmt.Sprintf(say(" and %d more"), len(items)-maxListed)
	}
	return strings.Join(items, ", ")
}

// Review is what a person reads before approving: what runs first, then
// everything else the plugin adds.
func Review(p *Plugin, t *Tree) []string { return review(p, t, asIs) }

func review(p *Plugin, t *Tree, say func(string) string) []string {
	var out []string
	if p.Description != "" {
		out = append(out, Clean(p.Description), "")
	}
	if runs := p.runs(say); len(runs) > 0 {
		out = append(out, say("It would run or connect to, with your rights:"))
		for _, r := range runs {
			out = append(out, "  "+r)
		}
	} else {
		out = append(out, say("It starts nothing by itself: no MCP servers, hooks or monitors."))
	}
	if len(p.Hooks) > 0 {
		out = append(out, say("  (hooks run by themselves at these points, outside any sandbox; approving the plugin approves them)"))
	}
	if len(p.Monitors) > 0 {
		out = append(out, say("  (monitors run by themselves until the conversation ends, outside any sandbox; the agent is told what they print)"))
	}
	add := func(label, v string) {
		if v != "" {
			out = append(out, say(label)+": "+v)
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
		add("Agents", strings.Join(agents, ", "))
	}
	add("Output styles", fileNames(p.Name, p.Styles))
	add("Themes", fileNames(p.Name, p.Themes))
	add("Workflows, which start agents", listed(p.Workflows, say))
	var asks []string
	for _, o := range p.Options {
		ask := o.Title
		if o.Sensitive {
			ask += say(" (kept secret)")
		}
		asks = append(asks, ask)
	}
	add("Asks you for", strings.Join(asks, ", "))
	var needs []string
	for _, d := range p.Needs {
		needs = append(needs, strings.TrimSpace(Clean(strings.TrimSuffix(d.ID(""), "@")+" "+d.Version)))
	}
	add("Needs the plugins", strings.Join(needs, ", "))
	add("Programs in the package", listed(programs(t), say))
	unsupported := make([]string, len(p.Unsupported))
	for i, s := range p.Unsupported {
		unsupported[i] = say(s)
	}
	add("Not supported by OnlyBash", strings.Join(unsupported, "; "))
	var skipped []string
	for _, s := range t.Skipped {
		skipped = append(skipped, Clean(say(s)))
	}
	add("Left out", listed(skipped, say))
	for _, s := range p.Problems {
		out = append(out, fmt.Sprintf(say("Problem: %s"), say(s)))
	}
	var size int64
	for _, f := range t.Files {
		size += f.Size
	}
	out = append(out, fmt.Sprintf(say("%d files, %d KiB"), len(t.Files), (size+1023)>>10))
	return out
}

// Changes compares an approved version with a new one: what runs first,
// then the files.
func Changes(oldP, newP *Plugin, oldT, newT *Tree) []string {
	return changes(oldP, newP, oldT, newT, asIs)
}

func changes(oldP, newP *Plugin, oldT, newT *Tree, say func(string) string) []string {
	var out []string
	before, after := map[string]bool{}, map[string]bool{}
	for _, r := range oldP.runs(say) {
		before[r] = true
	}
	for _, r := range newP.runs(say) {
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
		out = append([]string{say("What it runs or connects to changed:")}, out...)
	} else {
		out = append(out, say("The commands it runs are the same."))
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
		out = append(out, say(title))
		if len(lines) > 200 {
			lines = append(lines[:200:200], fmt.Sprintf(say("  … %d more"), len(lines)-200))
		}
		out = append(out, lines...)
	}
	section("Programs and configuration changed:", code)
	section("Instructions and other files changed:", prose)
	return out
}
