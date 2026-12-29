// Package rulecheck finds permission rules that can never match (card #135):
// a deny rule for a misspelt tool looks like protection and gives none.
//
// It only reads rules; what they match is decided in internal/runtime. A
// complaint about a rule that works would be worse than a missed one, so
// whatever is not certain is passed over.
package rulecheck

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// ruleNames are the names that permission rules match in any case, each
// with the spelling to recommend. Names not here that match in any case are
// other built-in tools.
var ruleNames = map[string]string{
	"bash": "Bash", "read": "Read", "view_image": "view_image", "edit": "Edit", "write": "Write",
	"web_fetch": "WebFetch", "web_search": "WebSearch", "todo_write": "TodoWrite",
	"task": "Task", "skill": "Skill", "workflow": "Workflow", "transcript": "transcript", "auto_memory": "auto_memory",
	"send_message": "send_message", "spawn_session": "spawn_session", "session_status": "session_status",
	"exit_plan_mode": "exit_plan_mode", "enter_plan_mode": "enter_plan_mode", "shell_output": "shell_output", "kill_shell": "kill_shell",
	"ask_user_question": "ask_user_question", "finish": "finish", "structured_output": "structured_output",
	"task_create": "task_create", "task_get": "task_get", "task_list": "task_list", "task_update": "task_update",
	"reminder": "reminder", "croncreate": "reminder", "crondelete": "reminder", "cronlist": "reminder", "schedulewakeup": "reminder",
	"mcp": "mcp", "cd": "Cd", "mcp_resources": "mcp_resources", "bash_unsandboxed": "BashUnsandboxed",
	// Claude Code's names.
	"webfetch": "WebFetch", "websearch": "WebSearch", "todowrite": "TodoWrite", "bashunsandboxed": "BashUnsandboxed",
	"taskcreate": "task_create", "taskget": "task_get", "tasklist": "task_list", "taskupdate": "task_update",
	"agent": "Task", "bashoutput": "shell_output", "killshell": "kill_shell",
	"askuserquestion": "ask_user_question", "exitplanmode": "exit_plan_mode", "enterplanmode": "enter_plan_mode",
	"enter_worktree": "enter_worktree", "exit_worktree": "exit_worktree", "enterworktree": "enter_worktree", "exitworktree": "exit_worktree",
}

// checked are the tools whose calls are compared with the rules. A deny rule
// without a pattern takes any other tool away; an ask rule or a pattern for
// one does nothing.
var checked = []string{"Bash", "Read", "Edit", "Write", "WebFetch", "WebSearch", "view_image", "auto_memory", "BashUnsandboxed", "Cd"}

// spawnSession asks before each session, so that a rule of the name alone counts.
const spawnSession = "spawn_session"

// claudeNames are other names Claude Code has or had for tools that OnlyBash
// calls something else, in lower case.
var claudeNames = map[string]string{
	"multiedit": "Edit", "taskoutput": "shell_output", "killbash": "kill_shell", "taskstop": "kill_shell",
}

// claudeOnly are Claude Code's tools that OnlyBash lacks, in lower case. A
// rule for one is right there and harmless here.
var claudeOnly = []string{
	"grep", "glob", "ls", "notebookedit", "notebookread", "slashcommand", "toolsearch", "lsp", "monitor",
	"teamcreate", "teamdelete", "powershell",
	"listmcpresources", "readmcpresource", "listmcpresourcestool", "readmcpresourcetool", "mcpsearch",
	"structuredoutput", "pushnotification", "remotetrigger", "sendusermessage", "sendfile",
	"computer", "artifact", "todoread", "brief", "config", "repl", "sleep",
}

// Check says why rule, from the deny or the ask list, can never match, and
// the likely right spelling where there is one: "matches no tool, so it
// refuses nothing. Did you mean Bash?". "" means that it can, or
// that this is not certain. Allow rules are not judged: a dead one only
// means another question.
func Check(list, rule string) string {
	effect := "it refuses nothing"
	switch list {
	case "deny":
	case "ask":
		effect = "it never asks"
	default:
		return ""
	}
	name, spec, hasSpec := strings.Cut(strings.TrimSpace(rule), "(")
	if hasSpec {
		spec = strings.TrimSuffix(spec, ")")
	}
	name = strings.TrimSpace(name)
	lower := strings.ToLower(name)
	if strings.HasPrefix(lower, "mcp__") || strings.Contains(name, "*") {
		return "" // its server may only not be connected; a glob may be for one
	}
	say := func(why, instead string) string {
		s := why + ", so " + effect + "."
		if instead != "" {
			s += " Did you mean " + instead + "?"
		}
		return s
	}

	tool := ruleNames[lower]
	if tool == "" {
		if slices.Contains(claudeOnly, lower) {
			return ""
		}
		likely, claude := likelyName(name)
		if likely != "" && !slices.Contains(checked, likely) && (list == "ask" && likely != spawnSession || hasSpec) {
			if claude {
				return ""
			}
			likely = "" // that would do nothing either
		}
		if spec = strings.TrimSpace(spec); likely != "" && spec != "" && spec != ":*" && len(spec) <= 80 {
			likely += "(" + spec + ")"
		}
		return say("matches no tool", likely)
	}
	if tool == "Bash" || tool == "BashUnsandboxed" {
		// Commands are compared without the spaces around them.
		switch trimmed := strings.TrimSpace(spec); {
		case spec == "": // every command
		case trimmed == "" || trimmed == ":*":
			return say("matches no command", tool)
		case strings.TrimLeftFunc(spec, unicode.IsSpace) != spec:
			return say("matches no command", tool+"("+trimmed+")")
		}
	}
	return ""
}

// noTool are the tools of Claude Code whose work commands do here: a rule for
// the bare name takes nothing away. Read and Edit rules with a path do count,
// for the files that commands name.
var noTool = map[string]string{
	"edit": "Edit(**)", "write": "Edit(**)", "read": "Read(**)", "notebookedit": "", "multiedit": "Edit(**)", "grep": "", "glob": "", "ls": "",
}

// noParam are the parameters a rule cannot name, by tool, with the form that
// works.
var noParam = map[string]string{
	"Bash command": "Bash(rm *)", "BashUnsandboxed command": "BashUnsandboxed(rm *)", "Read file_path": "Read(./path)", "Edit file_path": "Edit(./path)",
	"Write file_path": "Edit(./path)", "WebFetch url": "WebFetch(domain:host)", "Task run_in_background": "",
}

// Explain is Check, and says also what a rule that is right in Claude Code
// does not do here.
func Explain(list, rule string) string {
	if why := Check(list, rule); why != "" || list != "deny" && list != "ask" {
		return why
	}
	effect := "it refuses nothing"
	if list == "ask" {
		effect = "it never asks"
	}
	name, spec, _ := strings.Cut(strings.TrimSpace(rule), "(")
	spec = strings.TrimSpace(strings.TrimSuffix(spec, ")"))
	lower := strings.ToLower(strings.TrimSpace(name))
	bare := spec == "" || spec == "*"
	if instead, ok := noTool[lower]; ok && bare {
		s := "names a tool that OnlyBash does not have: commands do its work, so " + effect + " there."
		if instead != "" {
			s += " For the files that commands name, use " + instead + "."
		}
		return s
	}
	tool := ruleNames[lower]
	if tool == "" {
		return ""
	}
	if strings.HasPrefix(spec, "!~/") || strings.HasPrefix(spec, "!//") {
		return "leaves nothing out: after ! a path counts from the project's folder, and only rules without ~/, / or // before them can have something left out."
	}
	if tool == "Cd" && list == "ask" {
		return "is about the /cd that you type yourself, so " + effect + "."
	}
	key, _, param := strings.Cut(spec, ":")
	key = strings.ToLower(strings.TrimSpace(key))
	if instead, ok := noParam[tool+" "+key]; ok && param {
		s := "names a parameter that rules do not match, so " + effect + "."
		if instead != "" {
			s += " Use a rule like " + instead + "."
		}
		return s
	}
	byName := tool == "Task" || tool == "Skill"
	if !byName && !slices.Contains(checked, tool) && (list == "ask" && bare && tool != spawnSession || !bare && !param) {
		return "is for a tool whose calls OnlyBash does not compare with such rules, so " + effect + "."
	}
	return ""
}

// NoTool names the words that are no tool of OnlyBash, each with the name
// that was probably meant, for a list of tools such as --tools.
func NoTool(names []string) (out []string) {
	for _, name := range names {
		if ruleNames[strings.ToLower(name)] != "" || strings.HasPrefix(name, "mcp__") {
			continue
		}
		if likely, _ := likelyName(name); likely != "" {
			name += " (did you mean " + likely + "?)"
		}
		out = append(out, name)
	}
	return out
}

// likelyName is the name that name was probably meant to be, or "". claude
// says that it is right in Claude Code.
func likelyName(name string) (likely string, claude bool) {
	plain := func(s string) string {
		return strings.Map(func(r rune) rune {
			if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
				return -1
			}
			return unicode.ToLower(r)
		}, s)
	}
	n := plain(name)
	if to := claudeNames[n]; to != "" {
		return to, true
	}
	limit := 1
	if utf8.RuneCountInString(n) > 5 {
		limit = 2
	}
	best := limit + 1
	add := func(as, to string) {
		switch d := distance(n, plain(as)); {
		case d < best:
			best, likely = d, to
		case d == best && d <= limit && likely != to:
			likely = "" // two are as near: name neither
		}
	}
	for lower, to := range ruleNames {
		if to != "mcp" && to != "Cd" && to != "finish" && to != "structured_output" { // not a person's to refuse
			add(lower, to)
		}
	}
	return likely, false
}

// distance is the number of letters to insert, delete, replace or swap with
// the next to make b of a.
func distance(a, b string) int {
	x, y := []rune(a), []rune(b)
	rows := make([][]int, len(x)+1)
	for i := range rows {
		rows[i] = make([]int, len(y)+1)
		rows[i][0] = i
	}
	for j := range rows[0] {
		rows[0][j] = j
	}
	for i := 1; i <= len(x); i++ {
		for j := 1; j <= len(y); j++ {
			cost := 1
			if x[i-1] == y[j-1] {
				cost = 0
			}
			d := min(rows[i-1][j]+1, rows[i][j-1]+1, rows[i-1][j-1]+cost)
			if i > 1 && j > 1 && x[i-1] == y[j-2] && x[i-2] == y[j-1] {
				d = min(d, rows[i-2][j-2]+1)
			}
			rows[i][j] = d
		}
	}
	return rows[len(x)][len(y)]
}
