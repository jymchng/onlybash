package tui

import (
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/charmbracelet/lipgloss"

	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/importing"
	"github.com/jymchng/onlybash/internal/skills"
)

// slashCommand is one entry in the command menu. It mirrors the two-column
// layout of the reference: name on the left, dim description on the right.
type slashCommand struct {
	Name        string
	Description string
	// Skill marks a skill's command (sent to the model as the turn).
	Skill bool
	// Hint is the command's argument hint (a skill's argument-hint
	// frontmatter, or a builtin's syntax). It shows dim after the prompt
	// once the command name is complete and a space is typed, and completing
	// a skill that takes arguments leaves a space for them.
	Hint string
	// Replaces is set on a project's own command that has a builtin's name.
	Replaces bool
	// Aliases are other names of a builtin; a skill of that name goes first.
	Aliases []string
}

// slashCommands is the command surface exposed by the client. Commands are
// real operations against the Agent API; none are decorative.
var slashCommands = []slashCommand{
	{Name: "/help", Description: i18n.Mark("Show Keyboard Shortcuts and Usage")},
	{Name: "/model", Description: i18n.Mark("Choose a Provider and Model")},
	{Name: "/compact", Description: i18n.Mark("Summarise the Conversation to Free Context"), Hint: "[instructions]"},
	{Name: "/goal", Description: i18n.Mark("Set a Goal OnlyBash Checks Before Stopping"), Hint: "[<condition> | clear]"},
	{Name: "/goal-max", Description: i18n.Mark("Clarify, Plan Goals, Then Implement and Verify Each"), Hint: flowHint},
	{Name: "/status", Description: i18n.Mark("Show Version, Session, Model and Connections")},
	{Name: "/usage", Description: i18n.Mark("Show Context and Session Usage (also /cost)"), Aliases: []string{"/cost"}},
	{Name: "/stats", Description: i18n.Mark("Show on Which Days You Were Active, Streaks, Models and Tool Calls")},
	{Name: "/config", Description: i18n.Mark("Show the Effective Settings, or Save One (also /settings)"), Hint: "[key=value …]", Aliases: []string{"/settings"}},
	{Name: "/autocompact", Description: i18n.Mark("Set How Full the Context Gets Before Auto-Summarizing"), Hint: "[on|off|<tokens>]"},
	{Name: "/hooks", Description: i18n.Mark("Review and Approve Command Hooks")},
	{Name: "/mcp", Description: i18n.Mark("Manage MCP Servers"), Hint: mcpHint},
	{Name: "/memory", Description: i18n.Mark("View and Edit Project and User Memory")},
	{Name: "/plugin", Description: i18n.Mark("Manage Plugins"), Hint: "[install SOURCE | marketplace add SOURCE | configure | enable | disable | update | uninstall NAME]", Aliases: []string{"/plugins"}},
	{Name: "/skills", Description: i18n.Mark("List Available Skills")},
	{Name: "/skill-doctor", Description: i18n.Mark("Show What Each Skill Costs and How Often It Ran")},
	{Name: "/clear", Description: i18n.Mark("Start a New Conversation (also /reset, /new)"), Hint: "[name for this one]", Aliases: []string{"/reset", "/new"}},
	{Name: "/search", Description: i18n.Mark("Search the Conversation"), Hint: "[text]"},
	{Name: "/rename", Description: i18n.Mark("Rename the Current Conversation"), Hint: "[name]"},
	{Name: "/export", Description: i18n.Mark("Save the Conversation to a File or the Clipboard"), Hint: "[--all] [filename]"},
	{Name: "/background", Description: i18n.Mark("Send This Session to the Background and Free the Terminal (also /bg)"), Hint: "[prompt]", Aliases: []string{"/bg"}},
	{Name: "/stop", Description: i18n.Mark("Stop This Session's Work and Leave; the Conversation Is Kept")},
	{Name: "/effort", Description: i18n.Mark("Set the Model's Effort Level"), Hint: "[low|medium|high|xhigh|max|auto|status|ultracode [on|off]] [--session]"},
	{Name: "/context", Description: i18n.Mark("Show What Fills the Context and What Would Help"), Hint: "[all]"},
	{Name: "/btw", Description: i18n.Mark("Ask a Side Question Without Adding It to the Conversation"), Hint: "[question]"},
	{Name: "/recap", Description: i18n.Mark("Recap Where This Conversation Stands")},
	{Name: "/rate-limit-options", Description: i18n.Mark("Show How to Go On After a Rate Limit Stopped the Turn")},
	{Name: "/plan", Description: i18n.Mark("Turn On Plan Mode or View the Plan"), Hint: "[open|description]"},
	{Name: "/workflows", Description: i18n.Mark("Watch and Stop the Workflows of This Session")},
	{Name: "/tasks", Description: i18n.Mark("List This Session's Background Shells and Subagents (also /bashes)"), Aliases: []string{"/bashes"}},
	{Name: "/list-agents", Description: i18n.Mark("List the Agents and Sessions That Can Be Messaged (also /peers)"), Aliases: []string{"/peers"}},
	{Name: "/reload-plugins", Description: i18n.Mark("Say What Changed in Plugins and Load It")},
	{Name: "/reload-skills", Description: i18n.Mark("Pick Up Skills Added or Changed on Disk")},
	{Name: "/debug", Description: i18n.Mark("Turn On the Debug Log and Let the Model Look for the Cause"), Hint: "[what is wrong]"},
	{Name: "/login", Description: i18n.Mark("Sign In to Your OnlyBash Account With Google or GitHub")},
	{Name: "/logout", Description: i18n.Mark("Sign Out of Your OnlyBash Account")},
	{Name: "/doctor", Description: i18n.Mark("Check the Installation and Settings"), Hint: "[fix|prompt-audit [path]]"},
	{Name: "/import", Description: i18n.Mark("Bring Over Your Setup From Claude Code, Codex, Gemini CLI or Cursor"), Hint: importing.Usage},
	{Name: "/schedule", Description: i18n.Mark("List Scheduled Prompts, or Add One (/schedule add …)")},
	{Name: "/restart", Description: i18n.Mark("Start OnlyBash Again on This Conversation, With an Installed Update (also /update)"), Aliases: []string{"/update"}},
	{Name: "/notifications", Description: i18n.Mark("List What Waits for You and What This Window Said in Passing")},
	{Name: "/restart-daemon", Description: i18n.Mark("Restart the Background Daemon on This Build")},
	{Name: "/color", Description: i18n.Mark("Set the Prompt Bar Colour for This Session"), Hint: "[red|blue|green|yellow|purple|orange|pink|cyan|default]"},
	{Name: "/changelog", Description: i18n.Mark("See What Changed in Each Release (also /release-notes)"), Aliases: []string{"/release-notes"}},
	{Name: "/keybindings", Description: i18n.Mark("Create or Reload Your Keybindings File")},
	{Name: "/terminal-setup", Description: i18n.Mark("Make Shift+Enter Break the Line in This Terminal")},
	{Name: "/statusline", Description: i18n.Mark("Show What You Ask For Under the Footer"), Hint: "[what to show|command|delete]"},
	{Name: "/focus", Description: i18n.Mark("Show Only the Last Prompt, One Line for the Tools and the Answer")},
	{Name: "/theme", Description: i18n.Mark("Change the Colour Theme"), Hint: "[name]"},
	{Name: "/scroll-speed", Description: i18n.Mark("Set How Far the Mouse Wheel Scrolls"), Hint: "[lines|default]"},
	{Name: "/output-style", Description: i18n.Mark("List the Output Styles or Switch to One"), Hint: "[style]"},
	{Name: "/rewind", Description: i18n.Mark("Go Back to Before an Earlier Prompt, or Summarize From or Up to It (also /undo, /checkpoint)"), Hint: "[n [conversation|files|both] | undo]", Aliases: []string{"/checkpoint", "/undo"}},
	{Name: "/resume", Description: i18n.Mark("Resume Another Conversation From This Project (also /continue)"), Hint: "[session ID or search term]", Aliases: []string{"/continue"}},
	{Name: "/branch", Description: i18n.Mark("Branch the Conversation Into a New Session and Continue There"), Hint: "[name]"},
	{Name: "/fork", Description: i18n.Mark("Copy the Conversation Into a Background Session and Stay Here"), Hint: "[prompt]"},
	{Name: "/subtask", Description: i18n.Mark("Give a Task to a Subagent That Has This Conversation"), Hint: "<task>"},
	{Name: "/diff", Description: i18n.Mark("Show the Changed Files")},
	{Name: "/init", Description: i18n.Mark("Write an AGENTS.md That Describes This Project")},
	{Name: "/permissions", Description: i18n.Mark("Show the Permission Rules in Effect (also /allowed-tools)"), Hint: "[allow|ask|deny <rule>]", Aliases: []string{"/allowed-tools"}},
	{Name: "/cd", Description: i18n.Mark("Go On With This Conversation in Another Folder"), Hint: "<path>"},
	{Name: "/sandbox", Description: i18n.Mark("Choose Whether This Project's Commands Run in the Sandbox"), Hint: "[auto-allow|regular|off]"},
	{Name: "/add-dir", Description: i18n.Mark("Add a Working Directory"), Hint: "<path>"},
	{Name: "/copy", Description: i18n.Mark("Copy the Last Response to the Clipboard (/copy 2 for the One Before)"), Hint: "[n]"},
	{Name: "/exit", Description: i18n.Mark("Exit OnlyBash")},
	{Name: "/quit", Description: i18n.Mark("Exit OnlyBash")},
}

// slashCommandsWith is the command surface with /model's description naming
// the conversation's current model, as Claude Code shows
// "/model  Switch model (currently Opus 5.5)".
func slashCommandsWith(current string, extra ...slashCommand) []slashCommand {
	all := make([]slashCommand, 0, len(slashCommands)+len(extra))
	for _, c := range slashCommands { // one of the person's own replaces it, as in Claude Code
		if !hasCommand(extra, c.Name) {
			c.Description = i18n.Look(c.Description)
			all = append(all, c)
		}
	}
	all = append(all, extra...)
	if current != "" {
		for i := range all {
			if all[i].Name == "/model" && !all[i].Skill {
				all[i].Description += i18n.F(" (currently %s)", current)
			}
		}
	}
	return all
}

//go:noinline
func hasCommand(list []slashCommand, name string) bool {
	return slices.ContainsFunc(list, func(c slashCommand) bool { return c.Name == name })
}

// slashMenu renders the filtered command list above the input rule, matching
// the captured reference: the selected row carries the ❯ cursor, others are
// indented, and the description sits in a second column.
func slashMenu(filter string, selected int, width int, st *styles, current string, extra ...slashCommand) string {
	matches := filterCommands(slashCommandsWith(current, extra...), filter)
	if len(matches) == 0 {
		return ""
	}
	// Cap the visible rows; the list scrolls with selection.
	const maxRows = 8
	start := 0
	if selected >= maxRows {
		start = selected - maxRows + 1
	}
	end := start + maxRows
	if end > len(matches) {
		end = len(matches)
	}
	rows := matches[start:end]

	// Column alignment: names padded to the longest visible name, capped.
	nameWidth := 0
	for _, c := range rows {
		if w := lipgloss.Width(c.Name); w > nameWidth {
			nameWidth = w
		}
	}
	if nameWidth > 24 {
		nameWidth = 24
	}
	if width > 0 && nameWidth+4 > width {
		nameWidth = width - 4
	}

	var b textBuilder
	for i, c := range rows {
		idx := start + i
		cursor := "  "
		if idx == selected {
			cursor = st.accent.Render("❯ ")
		}
		name := c.Name
		if pad := nameWidth - lipgloss.Width(name); pad > 0 {
			name += strings.Repeat(" ", pad)
		}
		desc := truncate(c.Description, width-nameWidth-8)
		line := fmt.Sprintf("%s%s  %s", cursor, name, desc)
		b.WriteString(st.hit(hitEnter, idx, idx == selected))
		if idx == selected {
			b.WriteString(line)
		} else {
			b.WriteString(st.dim.Render(line))
		}
		b.WriteString("\n")
	}
	return b.String()
}

// filterSlash returns the commands that match the filter (slash_match.go). An
// empty filter returns everything.
func filterSlash(filter string, extra ...slashCommand) []slashCommand {
	return filterCommands(slashCommandsWith("", extra...), filter)
}

// selectedSlash returns the command under the menu cursor, or ok=false when
// nothing matches.
func selectedSlash(filter string, selected int, extra ...slashCommand) (slashCommand, bool) {
	matches := filterSlash(filter, extra...)
	if selected < 0 || selected >= len(matches) {
		return slashCommand{}, false
	}
	return matches[selected], true
}

// parseSlashLine splits typed input such as "/compact focus on the API" into
// a known command and its arguments. ok is false for anything else, so a
// prompt that merely starts with "/" still goes to the model.
func parseSlashLine(text string, extra ...slashCommand) (name, args string, ok bool) {
	text = strings.TrimSpace(text)
	if !strings.HasPrefix(text, "/") {
		return "", "", false
	}
	name, args = skills.CutCommand(text)
	for _, c := range append(append([]slashCommand{}, slashCommands...), extra...) {
		if c.Name == name || c.Skill && slices.Contains(c.Aliases, name) {
			return c.Name, args, true
		}
	}
	if full := fullCommandName(name); full != name {
		return full, args, true
	}
	return "", "", false
}

// fullCommandName is the builtin an alias stands for; other names stay.
//
//go:noinline
func fullCommandName(name string) string {
	for _, c := range slashCommands {
		if slices.Contains(c.Aliases, name) {
			return c.Name
		}
	}
	return name
}

// slashLine is parseSlashLine with the session's skills, or never a command
// under --disable-slash-commands (the text goes to the model as typed).
func (m *model) slashLine(text string) (name, args string, ok bool) {
	if m.opts.DisableSlashCommands {
		return "", "", false
	}
	return parseSlashLine(text, m.skillCmds...)
}

// slashToken finds the /command token that ends at the caret, wherever in the
// prompt it sits: a slash that opens a word (at the start of the draft or
// right after whitespace) with no whitespace between it and the caret.
// Positions are rune offsets, as textinput reports them. A slash inside a
// path or URL (src/agt, https://…) never fires, and neither does one
// followed by a space (a / b): neither is a command being typed. What stands
// behind the caret is the rest of the prompt, not of the name.
func slashToken(value string, pos int) (query string, start, end int, ok bool) {
	r := []rune(value)
	pos = max(0, min(pos, len(r)))
	if pos <= 0 {
		return "", 0, 0, false
	}
	slash := -1
	for i := pos - 1; i >= 0; i-- {
		if r[i] == '/' {
			slash = i
			break
		}
	}
	if slash < 0 {
		return "", 0, 0, false
	}
	if slash > 0 && !unicode.IsSpace(r[slash-1]) {
		return "", 0, 0, false
	}
	for _, c := range r[slash+1 : pos] {
		if unicode.IsSpace(c) {
			return "", 0, 0, false
		}
	}
	return string(r[slash+1 : pos]), slash, pos, true
}

// acceptSlashToken replaces the /token at [start,end) with a command name,
// leaving the rest of the prompt untouched. Text behind it stays, one space
// away, with the caret in front of it. Completing a command that is the whole
// draft adds one trailing space so the next keystroke is its argument (and its
// argument hint shows); a command that ends a sentence does not.
func acceptSlashToken(value string, start, end int, name string, addSpace bool) (string, int) {
	r := []rune(value)
	start = max(0, min(start, len(r)))
	end = max(start, min(end, len(r)))
	nameRunes := []rune(name)
	out := make([]rune, 0, len(r)-(end-start)+len(nameRunes)+1)
	out = append(out, r[:start]...)
	out = append(out, nameRunes...)
	caret := len(out)
	rest := strings.TrimLeft(string(r[end:]), " \t")
	if rest == "" && !(addSpace && start == 0) {
		return string(append(out, r[end:]...)), caret
	}
	return string(out) + " " + rest, caret + 1
}

// menuFilter is the filter the slash menu renders for the token under the
// caret (with its leading slash, which filterSlash strips).
func (m *model) menuFilter() string {
	if q, _, _, ok := slashToken(m.input.Value(), m.input.Position()); ok {
		return "/" + q
	}
	return m.input.Value()
}

// commandArgumentHint is the dim hint shown after the prompt when the input
// is exactly one completed command name followed by a space: its syntax,
// from a skill's argument-hint frontmatter or a builtin's table. It describes
// what comes next, so it disappears as soon as an argument is typed.
func (m *model) commandArgumentHint() string {
	if m.opts.DisableSlashCommands || m.shellMode || m.menuOpen && !m.argumentsOpen() || m.mentionOpen || len(m.pasteHead) > 0 || len(m.pasteTail) > 0 {
		return ""
	}
	v := m.input.Value()
	if !strings.HasSuffix(v, " ") && !strings.HasSuffix(v, "\t") {
		return ""
	}
	name := strings.TrimRight(v, " \t")
	if name == "" || strings.ContainsAny(name, " \t\n") {
		return ""
	}
	for _, c := range append(slices.Clone(m.skillCmds), slashCommands...) {
		if c.Name == name {
			return c.Hint
		}
	}
	return ""
}
