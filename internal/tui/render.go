// Package tui implements the OnlyBash terminal client, styled after Claude Code's
// terminal interface. See docs/tui.md for the visual language.
package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/term"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/termtext"
)

// Plain is true when output must be free of ANSI styling.
type Plain bool

// Options configure a chat session.
type Options struct {
	Execution     core.ExecutionConfig
	InitialPrompt string
	// Keep is for a conversation that keeps the flags it was started with.
	Keep *Keeping
	// GoalFlow starts a goal-max run once the TUI is up (onlybash
	// --goal-max, PRD-026).
	GoalFlow *GoalFlowStart
	// RestartDaemon restarts the per-user daemon (/restart-daemon,
	// PRD-052); nil when the session talks to a named server.
	RestartDaemon func(ctx context.Context) error
	// DebugLog is the debug log this client writes, "" while there is none;
	// OpenDebug starts one (/debug). DaemonLog is the per-user daemon's log.
	DebugLog, DaemonLog string
	OpenDebug           func() (path string, err error)
	// AskToMove asks, for /cd, whether the person trusts dir. With no in it
	// says yes only when there is nothing to ask. CameFrom is the client that
	// moved the conversation here.
	AskToMove func(dir string, in io.Reader, w io.Writer) (ok bool, done func(), err error)
	CameFrom  *MovedError
	// Opening is asked before another session is opened (switch.go).
	Opening Opening
	// NewProgram reports that another onlybash stands where this one was
	// started from: an update came in between (/restart).
	NewProgram func() bool
	// TrySandbox runs a command in the sandbox and says why it cannot.
	TrySandbox   func(ctx context.Context) error
	OutputFormat string // with PrintResult: "text" (default), "json" or "stream-json"
	InputFormat  string // with PrintResult: "stream-json" reads user messages from stdin
	// SystemPrompt replaces OnlyBash's system prompt for this conversation;
	// AppendSystemPrompt is added after it (Claude Code's flags).
	SystemPrompt       string
	AppendSystemPrompt string
	Agents             string // --agents, as JSON
	MainAgent          string // the agent file the conversation runs as, "" for none
	MaxTurns           int    // with PrintResult: the most model turns (0: the agent's limit)
	// AllowedTools and DisallowedTools are permission rules for this
	// conversation (Claude Code's --allowedTools / --disallowedTools).
	AllowedTools, DisallowedTools []string
	FallbackModel                 string   // comma-separated models for a failing turn
	AddDirs                       []string // more folders for the file tools (--add-dir)
	Tools                         string   // --tools: "" all, "none", or the built-in tools to offer
	Effort                        string   // --effort, or /effort: reasoning effort for each turn
	MCPConfig                     string   // --mcp-config: JSON object of extra MCP servers
	Channels                      string   // --channels: MCP servers that may send messages into the conversation, with spaces between
	PluginDirs                    []string // --plugin-dir: absolute plugin folders for this conversation
	FileSuggestion                string   // the command of fileSuggestion
	Announcements                 []string // companyAnnouncements
	Betas                         string   // --betas: beta features for the model requests
	AppendSubagentPrompt          string   // --append-subagent-system-prompt
	Setup                         string   // --init, --maintenance: the trigger of the Setup hooks
	PermissionPromptTool          string   // --permission-prompt-tool: MCP tool answering permission prompts
	Settings                      string   // --settings, as config.TaskFlag writes it
	SettingSources                string   // --setting-sources: user,project,local
	// SavedEffort are the levels in the settings files.
	Ultracode      *bool // --effort or /effort ultracode; nil: as the settings say
	SavedEffort    *config.EffortSettings
	PromptArgument string                // the part of InitialPrompt that was not piped in
	StatusLine     config.StatusLine     // its command's output shows under the footer
	Worktree       *StatusWorktree       // --worktree
	InWorktree     *core.SessionWorktree // the one the conversation went into
	// Quit is called when the person has quit, with the terminal restored.
	Quit         func(Quit)
	Screen       *config.Settings // the settings of the screen (screen_settings.go)
	DataDir      string           // the local server's, "" for another computer's
	NotifChannel string           // preferredNotifChannel setting (PRD-072)
	ScreenReader string           // screen reader mode, by what it was turned on: flag, env or settings
	EditorMode   string           // editorMode setting: "vim" for vim keys in the prompt
	VimRemaps    map[string]string
	PromptColor  string        // /color: the prompt bar's ANSI colour ("" dim)
	sent         *printMessage // print mode's message, nil before the first
	lines        *lineWriter   // of a run whose output a program reads (lineOut)
	JSONSchema   string        // with PrintResult: the result's JSON Schema (--json-schema)
	MaxCost      float64
	spentUSD     float64 // by the messages that print mode has sent
	SessionTitle string
	SessionStart string // how the conversation opened goes on: resume, fork; "" for a new one
	ResumeTask   string
	Client       *client.Client
	AgentID      string
	HubDirectory string
	SessionID    string
	History      []map[string]any
	// HistoryEarlier is how many entries came before History and were not
	// fetched yet: a resume draws the newest first and loads the rest after
	// the first frame (PRD-049).
	HistoryEarlier int
	Model          string
	// Provider is the agent's provider (a settings provider name).
	Provider string
	Mode     core.AutonomyMode
	// Permission is the permission mode shift+tab cycles (empty: auto).
	Permission core.PermissionMode
	// AllowBypass adds "bypass permissions" to the cycle
	// (--dangerously-skip-permissions).
	AllowBypass bool
	// DontAskPlan: plan mode was turned on in dontAsk mode.
	DontAskPlan bool
	// NoAuto takes auto mode out of it (permissions.disableAutoMode).
	NoAuto bool
	// PipedInput says that InitialPrompt has text from standard input.
	PipedInput bool
	// SkipCriticalRm and SkipMountedRm turn off questions about removals
	// (PRD-075); they come from the environment onlybash was started in.
	SkipCriticalRm, SkipMountedRm bool
	Version                       string
	// UpdatedFrom is the version before the last update ("" when not known);
	// JustUpdated is true at the first start since.
	UpdatedFrom string
	// Workspace is shown in the header block.
	Workspace string
	// HistoryFile keeps the input history ↑ recalls (HistoryPath());
	// empty keeps it in memory only.
	HistoryFile string
	// RemoteServer is true when the user supplies a server instead of the local daemon.
	RemoteServer bool
	// Plain disables styling; it is forced when stdout is not a TTY or NO_COLOR
	// is set.
	Plain bool
	// Out is where rendered output goes.
	Out io.Writer
	// Err is where print mode writes its notes; nil is os.Stderr.
	Err io.Writer
	// Warning is a launch-time warning shown in the conversation (e.g. the
	// active provider has no key); it warns, it does not block.
	Warning string

	// headerDir is the directory the header shows when Workspace is empty:
	// the working directory captured once when the TUI model is built, so
	// RenderHeader does not call os.Getwd on every frame (PRD-006).
	headerDir string

	// Side by side, so that eight take the room of one (TestModelCopySize).
	PrintResult     bool
	Verbose         bool // with PrintResult and text output: running commands' new output lines on Err
	NewSession      bool // SessionID names a session to create (--session-id)
	PartialMessages bool // stream-json: also print text deltas (--include-partial-messages)
	// SaidUnconfined: the start has said that commands run without the sandbox.
	SaidUnconfined         bool
	NoPersistence          bool // --no-session-persistence: the daemon deletes the session after the run
	DisableSlashCommands   bool // --disable-slash-commands: no commands or skills
	StrictMCPConfig        bool // --strict-mcp-config: only the MCPConfig servers
	Bare                   bool // --bare: minimal mode
	RequireHooks           bool // --require-hooks: fail unless every configured hook can run
	MentionIgnored         bool // respectGitignore: false
	Restricted             bool // --restricted
	Suggestions            bool // suggest a next prompt; with PrintResult: --prompt-suggestions
	Recap                  bool // recap the conversation for a person who was away
	EffortPicked           bool // Effort is /effort's choice, not the flag's
	ExcludeDynamicSections bool // --exclude-dynamic-system-prompt-sections
	SafeMode               bool // --safe-mode: the person's own additions stay off
	SetupOnly              bool // --init-only: run the hooks, then end
	NoPrompt               bool // -p without a prompt: a SessionStart hook supplies it
	HookEvents             bool // --include-hook-events
	ForwardSubagents       bool // --forward-subagent-text
	RefusePrompts          bool // --permission-prompts none
	HostAnswers            bool // --permission-prompts host, given with stream-json input: the program is asked
	NoThinking             bool // alt+t
	MentionsOff            bool // @file names a file and does not bring it along
	NoLocalModels          bool // localModelDetection: false
	ReduceMotion           bool // prefersReducedMotion setting
	ReplayUserMessages     bool // stream-json input: echo each user line (--replay-user-messages)
	Attached               bool // opened with onlybash attach; Ctrl+Z detaches the client
	TitleAuto              bool // SessionTitle is not a name the person gave
	AgentHub               bool
	FromClaudeCode         bool // a first start beside Claude Code: names /import
	LanguageNote           bool // say that the interface has the locale's language
	JustUpdated            bool
}

// isTTY reports whether f is a terminal.
func isTTY(out io.Writer) bool {
	file, ok := termtext.File(out)
	return ok && file != nil && term.IsTerminal(file.Fd())
}

// plainForced controls styling independently of interactive input.
func plainForced(out io.Writer) bool {
	return os.Getenv("NO_COLOR") != "" || !isTTY(out)
}

// style is a lipgloss.Style behind a pointer. The struct has some 700 bytes,
// and Render takes it by value: hundreds of calls would each copy it, which
// takes time and room in the binary (PRD-036).
type style struct{ of *lipgloss.Style }

func styleOf(s lipgloss.Style) style { return style{&s} }

//go:noinline
func (s style) lipgloss() lipgloss.Style {
	if s.of == nil {
		return lipgloss.Style{}
	}
	return *s.of
}

//go:noinline
func (s style) Render(text ...string) string { return s.lipgloss().Render(text...) }

// styles holds the colour palette from docs/tui.md.
type styles struct {
	clean  *styles // set in a copy that marks the rows a click can choose (clicks.go)
	plain  bool
	goal   style
	accent style
	dim    style
	body   style
	cyan   style
	green  style
	yellow style
	red    style
	bold   style
	// user is the background band behind the person's messages; userFg
	// the ❯ glyph on it.
	user, userFg, userSent style
	// find marks search matches in the transcript: the current match with
	// the accent background, the others subtly.
	find, findOther style
	*accents
}

// newStyles returns the shared, immutable style set for plain output or for
// the active theme. Sets are built once per (plain, theme) and cached
// (PRD-006): renderers call it on every block, so it must not construct
// lipgloss styles. Callers must not modify the returned set.
//
//go:noinline
func newStyles(plain bool) *styles {
	if plain {
		return plainStyles
	}
	return themedStyles()
}

// stylesFor is the cached style set for o's plain flag.
//
//go:noinline
func stylesFor(o *Options) *styles { return newStyles(o.Plain) }

// plainStyles is the no-op style set used for plain output.
var plainStyles = func() *styles {
	noop := styleOf(lipgloss.NewStyle())
	return &styles{plain: true, accent: noop, dim: noop, body: noop, cyan: noop,
		green: noop, yellow: noop, red: noop, bold: noop, goal: noop}
}()

// logoLines is the "onlyBash" wordmark: box-drawing letters, the capital B
// in double lines.
var logoLines = []string{
	"┌─┐┌┐┌┬  ┬ ┬╔╗ ┌─┐┌─┐┬ ┬",
	"│ ││││││  └┬┘╠╩╗├─┤└─┐├─┤",
	"└─┘┘└┘┴─┘ ┴ ╚═╝┴ ┴└─┘┴ ┴",
}

// bannerLines is the start-up banner: the block-letter ONLYBASH logo, with
// bannerTagline centred beneath it. Narrow windows get logoLines instead.
var bannerLines = []string{
	" ██████╗ ███╗   ██╗██╗  ██╗   ██╗██████╗  █████╗ ███████╗██╗  ██╗",
	"██╔═══██╗████╗  ██║██║  ╚██╗ ██╔╝██╔══██╗██╔══██╗██╔════╝██║  ██║",
	"██║   ██║██╔██╗ ██║██║   ╚████╔╝ ██████╔╝███████║███████╗███████║",
	"██║   ██║██║╚██╗██║██║    ╚██╔╝  ██╔══██╗██╔══██║╚════██║██╔══██║",
	"╚██████╔╝██║ ╚████║███████╗██║   ██████╔╝██║  ██║███████║██║  ██║",
	" ╚═════╝ ╚═╝  ╚═══╝╚══════╝╚═╝   ╚═════╝ ╚═╝  ╚═╝╚══════╝╚═╝  ╚═╝",
}

const bannerTagline = "── THE BASH-POWERED WORKSPACE ──"

// bannerWidth is the banner's width in cells.
var bannerWidth = lipgloss.Width(bannerLines[0])

// logoColumn is the display column at which header facts begin: the
// wordmark plus a three-cell gap.
const logoColumn = 27

// padLogo pads a logo rune to logoColumn display cells.
func padLogo(line string) string {
	w := lipgloss.Width(line)
	if w >= logoColumn {
		return line
	}
	return line + strings.Repeat(" ", logoColumn-w)
}

// RenderHeader renders the start-of-session block: logo, product + version,
// a dim session-facts line, the workspace path and a trailing blank line.
func RenderHeader(o *Options, width int) string {
	st := stylesFor(o)
	var b textBuilder

	product := "OnlyBash"
	if o.Version != "" {
		product = "OnlyBash " + versionLabel(o.Version)
	}
	// The header names the model only; the mode lives in the footer.
	meta := withEffort(o)
	if o.MainAgent != "" {
		meta += " · @" + o.MainAgent
	}

	ws := o.Workspace
	if ws == "" {
		ws = o.headerDir
	}
	if ws == "" {
		// Only one-shot callers outside the TUI model get here.
		ws, _ = os.Getwd()
	}

	ws, meta = termtext.Printable(ws), termtext.Printable(meta)
	if o.ScreenReader != "" {
		return product + ", " + meta + ", in " + ws + "\n"
	}
	rows := []string{product, meta, ws}
	// Wide enough: the full banner, the tagline, then the facts beneath.
	if width <= 0 || width >= bannerWidth+2 {
		for _, line := range bannerLines {
			if o.Plain {
				b.WriteString(line + "\n")
			} else {
				b.WriteString(st.accent.Render(line) + "\n")
			}
		}
		pad := strings.Repeat(" ", max(0, (bannerWidth-lipgloss.Width(bannerTagline))/2))
		b.WriteString("\n" + pad + st.dim.Render(bannerTagline) + "\n\n")
		// "OnlyBash v0.8.25 · model", then the folder.
		first := product
		if !o.Plain {
			first = st.bold.Render(product)
		}
		if meta != "" {
			first += st.dim.Render(" · " + meta)
		}
		b.WriteString(first + "\n" + st.dim.Render(ws) + "\n")
		b.WriteString("\n")
		return b.String()
	}
	// Too narrow for the wordmark and the facts side by side: stack them.
	if width > 0 && width < logoColumn+24 {
		for _, line := range logoLines {
			if o.Plain {
				b.WriteString(line + "\n")
			} else {
				b.WriteString(st.accent.Render(line) + "\n")
			}
		}
		for i, r := range rows {
			switch {
			case o.Plain:
				b.WriteString(r)
			case i == 0:
				b.WriteString(st.bold.Render(r))
			default:
				b.WriteString(st.dim.Render(r))
			}
			b.WriteString("\n")
		}
		b.WriteString("\n")
		return b.String()
	}
	for i, line := range logoLines {
		right := ""
		if i < len(rows) {
			right = rows[i]
		}
		pad := padLogo(line)
		if width > 0 {
			right = fitWidth(right, width-logoColumn)
		}
		switch {
		case o.Plain:
			b.WriteString(pad)
			b.WriteString(right)
		case i == 0:
			b.WriteString(st.accent.Render(pad) + st.bold.Render(right))
		default:
			b.WriteString(st.accent.Render(pad) + st.dim.Render(right))
		}
		b.WriteString("\n")
	}
	b.WriteString("\n")
	return b.String()
}

func versionLabel(v string) string {
	if v == "" || v == "dev" {
		return "v0.1.0-dev"
	}
	if strings.HasPrefix(v, "v") {
		return v
	}
	return "v" + v
}

// RenderUserTurn renders a submitted prompt.
func RenderUserTurn(o *Options, text string) string { return renderUserTurn(o, text, false) }

// renderUserTurn draws one that the model has not started on in gray.
func renderUserTurn(o *Options, text string, gray bool) string {
	st := stylesFor(o)
	body, mark := st.user, st.userFg
	if gray {
		body, mark = st.userSent, st.userSent
	}
	if o.Plain {
		return "❯ " + text + "\n\n"
	}
	// A dark band behind the message, as in Claude Code: every line of it
	// padded to the widest, one cell past the text.
	// Lines after the first already carry wrapPrompt's two-space indent.
	lines := strings.Split(text, "\n")
	cells := func(i int) int {
		if i == 0 {
			return 2 + lipgloss.Width(lines[0])
		}
		return lipgloss.Width(lines[i])
	}
	w := 0
	for i := range lines {
		w = max(w, cells(i))
	}
	var b textBuilder
	for i, l := range lines {
		pad := strings.Repeat(" ", w-cells(i)+1)
		if i == 0 {
			b.WriteString(mark.Render("❯ ") + body.Render(l+pad))
		} else {
			b.WriteString(body.Render(l + pad))
		}
		b.WriteString("\n")
	}
	return b.String() + "\n"
}

// CostVerbs cycles deterministically per turn, mirroring the playful Claude
// Code vocabulary. The order is fixed; callers index by turn number.
var CostVerbs = []string{i18n.Mark("Brewed"), i18n.Mark("Pondered"), i18n.Mark("Noodled"), i18n.Mark("Brewed"), i18n.Mark("Marinating"), i18n.Mark("Simmering"), i18n.Mark("Cogitating")}

// CostVerb returns the deterministic verb for a zero-based turn index.
func CostVerb(turn int) string {
	if len(CostVerbs) == 0 {
		return "Brewed"
	}
	if turn < 0 {
		turn = 0
	}
	return CostVerbs[turn%len(CostVerbs)]
}

func plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}

// RenderStatus renders the dim "what happened" line above an answer.
func RenderStatus(o *Options, verb string, elapsed time.Duration, toolCalls int) string {
	st := stylesFor(o)
	line := fmt.Sprintf("%s for %s, %s", verb, shortDuration(elapsed), plural(toolCalls, "tool call", "tool calls"))
	if o.Plain {
		return line + "\n\n"
	}
	return st.dim.Render(line) + "\n\n"
}

// thoughtFor and ranFor are what RenderStatusSummary makes of its verbs.
var (
	thoughtFor = i18n.Mark("Thought for %s")
	_          = i18n.Mark("Ran for %s")
)

// RenderStatusSummary renders the dim status line with a precomputed summary,
// e.g. RenderStatusSummary(o, "Thought", 4*time.Second, "read 1 file").
func RenderStatusSummary(o *Options, verb string, elapsed time.Duration, summary string) string {
	st := stylesFor(o)
	line := fmt.Sprintf(i18n.Look(verb+" for %s"), shortDuration(elapsed))
	if summary != "" {
		line += ", " + summary
	}
	if o.Plain {
		return line + "\n\n"
	}
	// As in Claude Code, a failure count closes the line in red.
	_, failed, _ := strings.Cut(i18n.T(" · %d failed"), "%d")
	if i := strings.LastIndex(line, " · "); i >= 0 && strings.HasSuffix(line, failed) {
		return st.dim.Render(line[:i+len(" · ")]) + st.red.Render(line[i+len(" · "):]) + "\n\n"
	}
	return st.dim.Render(line) + "\n\n"
}

// RenderAssistant renders the assistant message body with a hanging indent.
func RenderAssistant(o *Options, text string, width int) string {
	if o.ScreenReader != "" {
		return replyLabel + strings.TrimSpace(flatTables(text)) + "\n"
	}
	if !o.Plain {
		return markdownEntry(o, text, width)
	}
	return plainAnswer(o, text, width)
}

// answerMark starts an answer's first line.
func answerMark(o *Options) string {
	if o.Plain {
		return "● "
	}
	return stylesFor(o).accent.Render("● ")
}

// toolPreview extracts a short argument preview from a tool.start event so the
// conversation line reads "Write(main.py)" or "Bash(go test ./...)".
func toolPreview(tool string, data map[string]any) string { return toolPreviewN(tool, data, 60) }

// toolPreviewN is toolPreview clipped to n cells, ending in "…" when cut.
func toolPreviewN(tool string, data map[string]any, n int) string {
	// A delegation reads "Agent(<description>)" like the reference; the
	// description lives in the raw arguments, not the command preview.
	if t := strings.ToLower(tool); t == "task" || t == "delegate" {
		if raw, ok := data["arguments"].(string); ok {
			var args struct {
				Description string `json:"description"`
				AgentID     string `json:"agent_id"`
			}
			if json.Unmarshal([]byte(raw), &args) == nil {
				if args.Description != "" {
					return truncate(previewOneLine(args.Description), n)
				}
				if args.AgentID != "" {
					return truncate(previewOneLine(args.AgentID), n)
				}
			}
		}
	}
	keys := previewKeys[tool]
	if strings.HasPrefix(tool, "mcp__") {
		keys = []string{"command"} // the runtime's key: value preview
	}
	for _, key := range keys {
		if v, ok := data[key].(string); ok && v != "" {
			first := previewOneLine(v)
			if first != v && tool == "bash" {
				// "python3 - <<'PY'" alone does not say what the script is for.
				first += scriptPurpose(data)
			}
			return truncate(first, n)
		}
	}
	return ""
}

// previewKeys lists the argument keys worth showing per tool, in order. The
// runtime packs the primary argument into "command" (see commandPreview in the
// runtime loop), so that key is the universal fallback.
var previewKeys = map[string][]string{
	"bash":           {"command"},
	"write":          {"path", "command"},
	"edit":           {"path", "command"},
	"read":           {"path", "command"},
	"view_image":     {"path", "command"},
	"transcript":     {"action", "command"},
	"task":           {"agent_id", "command"},
	"mcp":            {"command"},
	"lsp":            {"symbol", "path", "command"},
	"skill":          {"command"},
	"web_fetch":      {"url", "command"},
	"web_search":     {"query", "command"},
	"workflow":       {"command"},
	"send_message":   {"to", "command"},
	"spawn_session":  {"command"},
	"session_status": {"command"},
	"task_create":    {"subject"},
	"task_get":       {"task_id"},
	"task_update":    {"task_id"},
	"reminder":       {"action", "command"},
}

// previewOneLine collapses a multi-line value to its first line.
//
//go:noinline
func previewOneLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return s
}

// RenderTool renders a tool call as part of the conversation flow, matching
// the captured reference: an accent bullet, the tool name and an argument
// preview, e.g. "● Write(main.py)".
func RenderTool(o *Options, name, preview string) string {
	st := stylesFor(o)
	call := toolDisplayName(name)
	if preview != "" {
		call += "(" + preview + ")"
	}
	if o.ScreenReader != "" {
		return i18n.T("tool: ") + call + "\n"
	}
	if o.Plain {
		return "● " + call + "\n"
	}
	// The reference renders the call as an accent bullet plus plain text; only
	// the parenthesised argument is dimmed.
	if preview != "" {
		return st.accent.Render("● ") + toolDisplayName(name) + st.dim.Render("("+preview+")") + "\n"
	}
	return st.accent.Render("● ") + toolDisplayName(name) + "\n"
}

// toolDisplayName maps a runtime tool id to the capitalised label the reference
// uses (Write, Read, Edit, Bash, Task, Transcript).
func toolDisplayName(name string) string {
	switch strings.ToLower(name) {
	case "write", "write_file":
		return "Write"
	case "read", "read_file", "view":
		return "Read"
	case "edit", "str_replace":
		return "Edit"
	case "bash", "shell", "exec", "command", "run":
		return "Bash"
	case "task", "delegate":
		return "Agent"
	case "auto_memory":
		return "Auto Memory"
	case "transcript":
		return "Transcript"
	case "shell_output":
		return "BashOutput"
	case "view_image":
		return "View Image"
	case "web_fetch":
		return "Fetch"
	case "send_message":
		return "SendMessage"
	case "spawn_session":
		return "Session"
	case "session_status":
		return "SessionStatus"
	case "todo_write":
		return "TodoWrite"
	case "enter_plan_mode":
		return "EnterPlanMode"
	case "enter_worktree":
		return "EnterWorktree"
	case "exit_worktree":
		return "ExitWorktree"
	case "task_create":
		return "TaskCreate"
	case "task_get":
		return "TaskGet"
	case "task_list":
		return "TaskList"
	case "task_update":
		return "TaskUpdate"
	case "reminder":
		return "Reminder"
	case "web_search":
		return "Web Search"
	case "kill_shell":
		return "KillShell"
	case "finish":
		return "Finish"
	case "mcp":
		return "MCP"
	case "lsp":
		return "LSP"
	case "skill":
		return "Skill"
	}
	// mcp__server__tool reads "server - tool (MCP)", as in Claude Code.
	if rest, ok := strings.CutPrefix(name, "mcp__"); ok {
		if server, tool, ok := strings.Cut(rest, "__"); ok {
			return server + " - " + tool + " (MCP)"
		}
	}
	if name == "" {
		return "Tool"
	}
	return strings.ToUpper(name[:1]) + name[1:]
}

// RenderToolResult renders a tool result line under its call, with the ⎿
// connector used by the reference. Detail lines (if any) get a deeper indent.
func RenderToolResult(o *Options, line string, detail []string) string {
	st := stylesFor(o)
	var b textBuilder
	if o.Plain {
		b.WriteString("  ⎿  " + line + "\n")
	} else {
		b.WriteString("  " + st.dim.Render("⎿ ") + " " + st.dim.Render(line) + "\n")
	}
	for _, d := range detail {
		if o.Plain {
			b.WriteString("      " + d + "\n")
		} else {
			b.WriteString("      " + st.dim.Render(d) + "\n")
		}
	}
	return b.String()
}

// RenderCost renders the dim per-turn summary line.
// running is how many shells still run, and how many of them are workflows
// and calls to MCP servers.
func RenderCost(o *Options, verb string, elapsed time.Duration, tokens int64, cost float64, running ...int) string {
	return renderTurnEnd(o, "", verb, elapsed, tokens, cost, running...)
}

// renderTurnEnd is RenderCost with the time at which the turn ended.
func renderTurnEnd(o *Options, done, verb string, elapsed time.Duration, tokens int64, cost float64, running ...int) string {
	if turnedOff(o.screen().ShowTurnDuration) {
		return ""
	}
	st := stylesFor(o)
	if done != "" {
		done = " · " + i18n.F("done %s", done)
	}
	line := i18n.F("✻ %s for %s%s · %s tokens", i18n.Look(verb), shortDuration(elapsed), done, humanTokens(tokens))
	if cost > 0 {
		// Unpriced models (no modelPricing, no price in /models) show none.
		line += " · " + Dollars(cost)
	}
	if len(running) == 3 && running[0] > 0 {
		line += " · " + shellsLabel(running[0], 0, running[1], running[2], 0) + i18n.T(" still running")
	}
	if o.Plain {
		return "\n" + line + "\n\n"
	}
	return "\n" + st.dim.Render(line) + "\n\n"
}

// RenderInputFrame renders the two rules and the prompt line. While a turn is
// running the footer gains the "esc to interrupt" hint, matching the reference.
func RenderInputFrame(o *Options, input string, width int, mode core.AutonomyMode, running bool, agents int) string {
	return RenderInputFrameLines(o, []string{input}, width, mode, running, agents)
}

// RenderInputFrameLines renders a multi-line input area: one row per line, with
// the prompt glyph only on the first, mirroring the reference's growing input.
func RenderInputFrameLines(o *Options, lines []string, width int, mode core.AutonomyMode, running bool, agents int) string {
	return renderInputFrame(o, lines, width, footerState{Mode: mode, Running: running, Agents: agents}, "")
}

// titledRule renders the prompt's upper rule, carrying title right-aligned
// ("──── Count and list files ─") while an agent is viewed.
func titledRule(o *Options, width int, title string) string {
	ch := "─"
	if o.Plain {
		ch = "-"
	}
	if title == "" {
		return strings.Repeat(ch, width)
	}
	title = fitWidth(title, width/2)
	left := width - lipgloss.Width(title) - 3
	if left < 1 {
		left = 1
	}
	return strings.Repeat(ch, left) + " " + title + " " + ch
}

// renderInputFrame renders the prompt box and footer.
func renderInputFrame(o *Options, lines []string, width int, fs footerState, title string) string {
	st := stylesFor(o)
	if width <= 0 {
		width = 80
	}
	var b textBuilder
	if len(lines) == 0 {
		lines = []string{""}
	}
	rule := titledRule(o, width, "")
	rs := promptRuleStyle(o, st)
	if fs.ShellMode && st.accents != nil {
		rs = st.shellRule
	}
	b.WriteString(rs.Render(titledRule(o, width, title)) + "\n")
	for i, line := range lines {
		if o.Plain {
			line = hitRE.FindString(line) + stripANSI(line)
		}
		if i > 0 {
			// Continuation rows align under the prompt glyph in both modes.
			line = "  " + line
		}
		b.WriteString(line + "\n")
	}
	b.WriteString(rs.Render(rule) + "\n")
	if fs.Shortcuts != "" {
		b.WriteString(fs.Shortcuts)
	} else {
		b.WriteString(renderFooter(o, fs, width))
	}
	for _, row := range fs.Status {
		if row = ansi.Truncate(row, max(1, width-3-2*fs.StatusPad), "…"); strings.Contains(row, "\x1b") {
			row += ansi.ResetStyle
		}
		b.WriteString("  " + strings.Repeat(" ", fs.StatusPad) + row + "\n")
	}
	return b.String()
}

// footerState is everything the two footer lines depend on.
type footerState struct {
	Shortcuts string // expanded guide under the input rule
	Mode      core.AutonomyMode
	// Perm is the permission mode the footer names.
	Perm       core.PermissionMode
	CtxPercent int
	Cost       float64
	Agents     int
	// Remote counts the live sessions among Agents that run on other
	// hosts; RemoteHost names the host when they all run on one.
	Remote     int
	RemoteHost string
	Running    bool
	// Manage adds "↓ to manage" when the agent panel is showing.
	Manage bool
	// EscToStop replaces "esc to interrupt" while viewing a live agent.
	EscToStop bool
	// FlowPauses: the running turn is a goal-max phase, which esc pauses.
	FlowPauses bool
	// Hint, when set, replaces the status line (agent panel focus).
	Hint string
	// ShellMode: a ! command is typed.
	ShellMode bool
	// Shells counts running background shells: "· 1 shell · ↓ to manage".
	Shells int
	// Workflows is how many of them are runs of a workflow script.
	Workflows int
	LargeRun  bool // one of them is large
	// Calls is how many are calls to MCP servers.
	Calls int
	// Monitors is how many are monitors of plugins.
	Monitors int
	// Next says when the next reminder comes.
	Next string
	// Status is the statusLine command's output, shown under the footer, and
	// StatusPad its padding.
	Status    []string
	StatusPad int
	// Ultracode: the model plans workflows without being asked.
	Ultracode bool
	// BgFocus: ↓ focused that count ("enter to view tasks").
	BgFocus bool
	// Vim is vim mode's "-- INSERT --", before the rest.
	Vim string
	// PR is the branch's pull request ("PR #446"), PRState its review.
	PR, PRState string
}

// agentsLabel renders the peer count with the right plural.
func agentsLabel(n int) string {
	if n <= 0 {
		return i18n.T("← for agents") // the reference's wording with nothing else running
	}
	return i18n.N(n, "← %d agent", "← %d agents")
}

// footerAgents is the agents badge with the share on other hosts:
// "← 3 agents · 1 on box" (PRD-015).
func footerAgents(fs footerState) string {
	label := agentsLabel(fs.Agents)
	if fs.Agents <= 0 || fs.Remote <= 0 {
		return label
	}
	if fs.RemoteHost != "" {
		return i18n.F("%s · %d on %s", label, fs.Remote, fs.RemoteHost)
	}
	return i18n.F("%s · %d remote", label, fs.Remote)
}

// FooterAgentsSegment returns the column range of the "← N agents" text within
// the footer's status line, so it can be made clickable.
func FooterAgentsSegment(o *Options, mode core.AutonomyMode, ctxPercent int, cost float64, agents int, running bool) (col, end int) {
	return footerAgentsSpan(footerState{Mode: mode, CtxPercent: ctxPercent, Cost: cost, Agents: agents, Running: running}, 0)
}

func footerAgentsSpan(fs footerState, width int) (col, end int) {
	if fs.Hint != "" {
		return -1, -1
	}
	line := footerLine(fs, width)
	seg := agentsLabel(fs.Agents)
	if fs.Agents > 0 && fs.Remote > 0 {
		seg = footerAgents(fs)
	}
	i := strings.LastIndex(line, seg)
	if i < 0 {
		return -1, -1
	}
	col = lipgloss.Width(line[:i])
	return col, col + lipgloss.Width(seg)
}

func modeGlyph(mode core.AutonomyMode) (string, string) {
	switch mode {
	case core.ModeGuided:
		return "⏸", "guided"
	case core.ModeAdaptive:
		return "⏸", "adaptive"
	}
	return "⏵⏵", "auto"
}

// cycleHint is the first part of the footer to go on a narrow terminal.
func cycleHint() string { return i18n.T(" (shift+tab to cycle)") }

// footerLine is the status line fitted to width (0: unlimited). When it does
// not fit, the cycling hint goes first, so the live facts and the "← N
// agents" affordance stay whole; only then is the line ellipsised.
func footerLine(fs footerState, width int) string {
	line := footerStatusText(fs)
	if fs.Vim != "" {
		line = "  " + fs.Vim + line
	}
	if width <= 0 {
		return line
	}
	if lipgloss.Width(line) > width-1 && fs.Hint == "" {
		line = strings.Replace(line, cycleHint(), "", 1)
	}
	if fs.PR != "" && lipgloss.Width(line) > width-1 {
		line = strings.TrimSuffix(line, " · "+fs.PR)
	}
	return fitWidth(line, width-1)
}

// footerStatusText builds the footer's status line without styling, in the
// reference's order: mode · contextual hints · live facts · ← N agents.
func footerStatusText(fs footerState) string {
	if fs.Hint != "" {
		return "  " + fs.Hint
	}
	label, cycles := permLabel(fs.Perm)
	parts := []string{label + cycleHint()}
	if !cycles {
		// Manual mode, as the reference: no cycling hint, the shortcuts one.
		parts = []string{label, i18n.T("? for shortcuts")}
	}
	if fs.Shells > 0 {
		// As the reference: the count takes the cycling hint's room.
		parts = []string{label, shellsLabel(fs.Shells, 0, fs.Workflows, fs.Calls, fs.Monitors)}
		if fs.BgFocus {
			return "  " + strings.Join(append(parts, i18n.T("enter to view tasks")), " · ")
		}
		if fs.LargeRun {
			parts = append(parts, i18n.T("Large workflow (/workflows)"))
		}
	}
	if fs.Ultracode {
		parts = append(parts, ultracode)
	}
	switch {
	case fs.EscToStop:
		parts = append(parts, i18n.T("esc to stop"))
	case fs.Running && fs.FlowPauses:
		parts = append(parts, i18n.T("esc to interrupt · goal-max pauses"))
	case fs.Running:
		parts = append(parts, i18n.T("esc to interrupt"))
	}
	// As the reference: no context or cost readout, except a warning
	// when the context is nearly full (/usage shows both).
	if fs.CtxPercent >= 80 {
		parts = append(parts, i18n.F("Context left until auto-compact: %d%%", max(0, 100-fs.CtxPercent)))
	}
	if fs.Next != "" {
		parts = append(parts, fs.Next)
	}
	// The peer count is the affordance that opens the agent hub.
	parts = append(parts, footerAgents(fs))
	if fs.Manage || fs.Shells > 0 {
		parts = append(parts, i18n.T("↓ to manage"))
	}
	if fs.PR != "" {
		parts = append(parts, fs.PR)
	}
	return "  " + strings.Join(parts, " · ")
}

// RenderFooter renders the mode chip and status footer. When running, the
// interrupt hint appears exactly as in the reference:
// "... (shift+tab to cycle) · esc to interrupt".
func RenderFooter(o *Options, mode core.AutonomyMode, ctxPercent int, cost float64, agents int, running bool) string {
	return renderFooter(o, footerState{Mode: mode, CtxPercent: ctxPercent, Cost: cost, Agents: agents, Running: running}, 0)
}

// renderFooter renders the status line, ellipsised to width like the
// reference does on narrow terminals. The mode is part of that line
// (⏵⏵ auto mode on / ⏸ adaptive …); there is no separate mode chip.
func renderFooter(o *Options, fs footerState, width int) string {
	st := stylesFor(o)
	if fs.Mode == "" {
		fs.Mode = core.ModeAutonomous
	}
	line := footerLine(fs, width)
	if o.Plain {
		return line + "\n"
	}
	vim := ""
	if rest, ok := strings.CutPrefix(line, "  "+fs.Vim+"  "); fs.Vim != "" && ok {
		vim, line = "  "+st.dim.Render(fs.Vim), "  "+rest
	}
	// The mode is in its colour, the rest dim, as the reference.
	if label, _ := permLabel(fs.Perm); fs.Hint == "" && strings.HasPrefix(line, "  "+label) {
		return vim + "  " + permStyle(st, fs.Perm).Render(label) + footerRest(st, fs, strings.TrimPrefix(line, "  "+label)) + "\n"
	}
	return vim + st.dim.Render(line) + "\n"
}

// footerShellFocus highlights the focused shell count: the cursor leaves
// the input while ↓ is on it, so this is what shows where focus went.
var footerShellFocus = lipgloss.NewStyle().Reverse(true).Bold(true)

// footerRest renders the status line after the mode label: dim, with the
// shell count highlighted while ↓ has focused it.
func footerRest(st *styles, fs footerState, rest string) string {
	if before, ok := strings.CutSuffix(rest, " · "+fs.PR); ok && fs.PR != "" {
		pr := fs.PR
		fs.PR = ""
		return footerRest(st, fs, before+" · ") + renderPR(st, pr, fs.PRState)
	}
	if fs.BgFocus && fs.Shells > 0 {
		seg := shellsLabel(fs.Shells, 0, fs.Workflows, fs.Calls, fs.Monitors)
		if i := strings.Index(rest, seg); i >= 0 {
			return st.dim.Render(rest[:i]) + footerShellFocus.Render(seg) + st.dim.Render(rest[i+len(seg):])
		}
	}
	return st.dim.Render(rest)
}

// permLabel is the footer's name for a permission mode, and whether the
// footer shows the cycling hint with it (not in manual mode).
//
//go:noinline
func permLabel(p core.PermissionMode) (string, bool) {
	switch p {
	case core.PermManual:
		return i18n.T("⏸ manual mode on"), false
	case core.PermAcceptEdits:
		return i18n.T("⏵⏵ accept edits on"), true
	case core.PermPlan:
		return i18n.T("⏸ plan mode on"), true
	case core.PermBypass:
		return i18n.T("⏵⏵ bypass permissions on"), true
	case core.PermDontAsk:
		return i18n.T("⏸ don't ask mode on (refuses what needs permission)"), true
	}
	return i18n.T("⏵⏵ auto mode on"), true
}

// permStyle colours a mode as Claude Code does, in the theme's colours.
func permStyle(st *styles, p core.PermissionMode) style {
	switch p {
	case core.PermManual:
		return st.dim
	case core.PermAcceptEdits:
		if st.accents != nil {
			return st.edits
		}
		return st.accent
	case core.PermPlan:
		if st.accents != nil {
			return st.plan
		}
		return st.cyan
	case core.PermBypass:
		return st.red
	}
	return st.yellow
}

// permOrder is the shift+tab cycle, as Claude Code's.
var permOrder = []core.PermissionMode{core.PermAuto, core.PermManual, core.PermAcceptEdits, core.PermPlan}

// nextPerm is the mode after p; bypass joins the cycle when allowed, and auto
// leaves it when the settings forbid it.
func nextPerm(p core.PermissionMode, allowBypass, noAuto bool) core.PermissionMode {
	order := permOrder
	if noAuto {
		order = order[1:]
	}
	if allowBypass {
		order = append(append([]core.PermissionMode{}, order...), core.PermBypass)
	}
	if p == "" {
		p = core.PermAuto
	}
	for i, x := range order {
		if x == p {
			return order[(i+1)%len(order)]
		}
	}
	return order[0]
}

// RenderEvent turns a streamed core.Event into a printable line.
func RenderEvent(o *Options, ev *core.Event) string {
	st := stylesFor(o)
	switch ev.Type {
	case "tool.start":
		tool, _ := ev.Data["tool"].(string)
		return RenderTool(o, tool, toolPreview(tool, ev.Data))
	case "tool.end":
		return ""
	case "model.delta":
		text, _ := ShownDelta(ev)
		return text
	case "task.completed":
		return st.green.Render("✓ completed") + "\n"
	case "task.failed":
		return st.red.Render("✗ "+i18n.T("failed")) + "\n"
	case "task.cancelled":
		return st.yellow.Render("■ "+i18n.T("cancelled")) + "\n"
	case "approval.required":
		return st.yellow.Render("⚠ "+i18n.T("approval required")) + "\n"
	case "context.compacting":
		return st.dim.Render("✻ "+i18n.T("Compacting conversation")+"…") + "\n"
	case "context.compacted":
		before, _ := ev.Data["tokens_before"].(float64)
		after, _ := ev.Data["tokens_after"].(float64)
		return st.dim.Render(i18n.F("✻ Conversation compacted · %s → %s tokens of messages",
			humanTokens(int64(before)), humanTokens(int64(after)))) + "\n"
	case "model.reasoning_off":
		n, _ := ev.Data["missing"].(float64)
		return st.dim.Render(i18n.N(int(n), "✻ Thinking is off: %d earlier reply has no reasoning to send back · /compact restores it",
			"✻ Thinking is off: %d earlier replies have no reasoning to send back · /compact restores it")) + "\n"
	case "model.fallback":
		return st.yellow.Render("⚠ "+Fallback(ev.Data)) + "\n"
	case "skill.model":
		said, problem := SkillModel(ev.Data)
		if problem {
			return st.yellow.Render("⚠ "+said) + "\n"
		}
		return st.dim.Render("✻ "+said) + "\n"
	case "hook.missed":
		return st.yellow.Render("⚠ "+HookMissed(ev.Data)) + "\n"
	case "model.effort_off":
		return st.yellow.Render("⚠ "+EffortOff(ev.Data)) + "\n"
	case "model.effort_limited":
		return st.yellow.Render("⚠ "+EffortLimited(ev.Data)) + "\n"
	case "model.learned":
		return st.yellow.Render("⚠ "+Learned(ev.Data)) + "\n"
	case "budget.unpriced":
		name, _ := ev.Data["model"].(string)
		limit, _ := ev.Data["max_cost"].(float64)
		return st.yellow.Render("⚠ "+UnpricedBudget(name, limit)) + "\n"
	case "budget.warning":
		return st.yellow.Render("⚠ "+BudgetWarning(ev.Data)) + "\n"
	case "storage.failed":
		return st.yellow.Render("⚠ "+StorageFailed(ev)) + "\n"
	case "permission.unsaved":
		said, _ := ev.Data["message"].(string)
		return st.yellow.Render("⚠ "+stripANSI(said)) + "\n"
	case "snapshot.waiting":
		return st.dim.Render(i18n.T("✻ Saving the project's files for /rewind…")) + "\n"
	case "snapshot.failed":
		why, _ := ev.Data["reason"].(string)
		if ev.Data["turn"] == "last" {
			return st.yellow.Render(i18n.F("⚠ /rewind cannot put the last turn's files back: %s", why)) + "\n"
		}
		return st.yellow.Render(i18n.F("⚠ /rewind cannot put this turn's files back: %s", why)) + "\n"
	case "context.compact_failed":
		msg, _ := ev.Data["error"].(string)
		return st.yellow.Render("  ⚠ "+i18n.F("compaction failed: %s", msg)) + "\n"
	default:
		return ""
	}
}

// StorageFailed words the storage.failed event: what happens is kept in
// memory only.
func StorageFailed(ev *core.Event) string {
	reason, _ := ev.Data["reason"].(string)
	remedy, _ := ev.Data["remedy"].(string)
	return i18n.F("this conversation cannot be saved: %s. It goes on in memory. Please %s; it is then saved by itself. Until then, do not stop OnlyBash or this computer.", reason, remedy)
}

// reviewScope says what a review looks at, from the review.scope event.
func reviewScope(d map[string]any) string {
	what, _ := d["what"].(string)
	files, _ := d["files"].(float64)
	untracked, _ := d["untracked"].(float64)
	said := i18n.N(int(files+untracked), "Reviewing %[2]s · %[1]d file", "Reviewing %[2]s · %[1]d files", stripANSI(what))
	if rules := texts(d["rules"]); len(rules) > 0 {
		from, _ := d["rules_from"].(string)
		said += i18n.F(" · by %s of %s", strings.Join(rules, ", "), stripANSI(from))
	}
	return said
}

func texts(v any) (out []string) {
	list, _ := v.([]any)
	for _, e := range list {
		if s, ok := e.(string); ok {
			out = append(out, stripANSI(s))
		}
	}
	return out
}

// ReviewReused says which choices of an earlier /code-review count, "" for
// none.
func ReviewReused(d map[string]any) string {
	reused := texts(d["reused"])
	if len(reused) == 0 {
		return ""
	}
	return i18n.F("Reusing %s, typed last time (default instead of the value ends that)", strings.Join(reused, i18n.T(" and ")))
}

// ReviewCut says what of a large diff the review.scope event left out; "" for
// nothing.
func ReviewCut(d map[string]any) string {
	said := ""
	if rules := texts(d["rules_left_out"]); len(rules) > 0 {
		said = i18n.F("Too large, so not followed: %s", strings.Join(rules, ", "))
	}
	left, _ := d["left_out"].(float64)
	if left == 0 {
		return said
	}
	if said != "" {
		said += "\n"
	}
	limit, _ := d["limit_bytes"].(float64)
	list := texts(d["left_out_names"])
	if more := int(left) - len(list); more > 0 {
		list = append(list, i18n.F("%d more", more))
	}
	return said + i18n.F("The diff is too large, so the model has to read these files itself: %s (at most %d kB are given)", strings.Join(list, ", "), int(limit)/1000)
}

// reviewNotice is the transcript's lines for a review.scope event.
func (m *model) reviewNotice(d map[string]any) string {
	lines := func(st style, sign, text string) string {
		return st.Render(sign+strings.ReplaceAll(text, "\n", "\n  ")) + "\n"
	}
	out := lines(m.styles.dim, "✻ ", reviewScope(d))
	if reused := ReviewReused(d); reused != "" {
		out += lines(m.styles.dim, "  ", reused)
	}
	if cut := ReviewCut(d); cut != "" {
		out += lines(m.styles.yellow, "⚠ ", cut)
	}
	return out
}

// Fallback words the model.fallback event.
func Fallback(data map[string]any) string {
	from, _ := data["from"].(string)
	to, _ := data["to"].(string)
	if data["restricted"] == true {
		return i18n.F("The settings do not allow the model %s (availableModels, deniedModels). This conversation uses %s", from, to)
	}
	return core.SwitchedModel(from, to)
}

// SkillModel words the skill.model event: the model that a skill asked for, and
// whether it could not be used.
func SkillModel(data map[string]any) (said string, problem bool) {
	text := func(k string) string { s, _ := data[k].(string); return termtext.Printable(s) }
	if why := text("problem"); why != "" {
		return i18n.F("/%s: the model %s %s. This turn uses %s", text("skill"), text("asked"), why, text("model")), true
	}
	return i18n.F("/%s uses %s for this turn", text("skill"), text("model")), false
}

// EffortOff words the model.effort_off event: the provider refused the
// request because of the effort, and gets none for a while.
func EffortOff(data map[string]any) string {
	name, _ := data["provider"].(string)
	id, _ := data["model"].(string)
	effort, _ := data["effort"].(string)
	if text := effortOther(data, name, id, effort); text != "" {
		return text
	}
	return i18n.F("%s takes no effort level for %s, so effort %s is left out for now. To never send one: onlybash config set providers.%s.reasoning.efforts '[]'", name, id, effort, name) + overTheLimit(data)
}

// EffortLimited words the model.effort_limited event: a level of the extra
// body is above the limit.
func EffortLimited(data map[string]any) string {
	id, _ := data["model"].(string)
	effort, _ := data["effort"].(string)
	limit, _ := data["limit"].(string)
	return i18n.F("The effort %s in ONLYBASH_EXTRA_BODY is not sent: the settings allow %s an effort of %s at most (maxEffortLevel).", termtext.Printable(effort), termtext.Printable(id), limit)
}

// UnpricedBudget words the budget.unpriced event: a dollar budget that cannot
// stop the run.
func UnpricedBudget(name string, limit float64) string {
	return i18n.F("the %s budget cannot be enforced: no price for %s (set modelPricing)", i18n.Dollars(limit, 2), name)
}

// stripANSI removes ANSI escape sequences from s.
func stripANSI(s string) string {
	if strings.IndexByte(s, 0x1b) < 0 {
		return s // nothing to strip, no copy
	}
	var b strings.Builder // one write for each byte: no calls here
	for i := 0; i < len(s); {
		if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '[' {
			j := i + 2
			for j < len(s) && !isFinalByte(s[j]) {
				j++
			}
			if j < len(s) {
				j++
			}
			i = j
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

// isFinalByte reports whether b terminates a CSI sequence.
func isFinalByte(b byte) bool { return b >= 0x40 && b <= 0x7e }

// shortDuration formats a duration with a space between units, as Claude
// Code: "4s", "4m 58s", "1h 2m".
func shortDuration(d time.Duration) string {
	d = max(0, d)
	if d < time.Minute {
		return fmt.Sprintf("%ds", int(d.Seconds()))
	}
	if d < time.Hour {
		m := int(d.Minutes())
		s := int(d.Seconds()) % 60
		return fmt.Sprintf("%dm %ds", m, s)
	}
	h := int(d.Hours())
	m := int(d.Minutes()) % 60
	return fmt.Sprintf("%dh %dm", h, m)
}

// humanTokens formats a token count ("950", "12.4k", "1.2M").
func humanTokens(n int64) string {
	switch {
	case n >= 1_000_000:
		return i18n.Number(float64(n)/1e6, 1) + "M"
	case n >= 1_000:
		return i18n.Number(float64(n)/1e3, 1) + "k"
	default:
		return fmt.Sprintf("%d", n)
	}
}

// truncate shortens s to at most n runes, appending "…" when it cut.
//
//go:noinline
func truncate(s string, n int) string {
	if n <= 0 {
		return s
	}
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// wrap hard-wraps text to width columns at word boundaries.
func wrap(text string, width int) string {
	if width <= 0 {
		return text
	}
	var out textBuilder
	for i, para := range strings.Split(text, "\n") {
		if i > 0 {
			out.WriteString("\n")
		}
		line := 0
		first := true
		for _, word := range strings.Fields(para) {
			wl := len(word)
			if line > 0 && line+1+wl > width {
				out.WriteString("\n")
				line = 0
				first = true
			}
			if !first || line > 0 {
				out.WriteString(" ")
				line++
			}
			out.WriteString(word)
			line += wl
			first = false
		}
	}
	return out.String()
}

// blockOpeners start a transcript block: an assistant or tool row (●, or a
// status glyph that replaces it), the user's prompt (❯) and the turn
// summary (✻).
var blockOpeners = []string{"● ", "❯ ", "✻ ", "✗ ", "■ "}

// spaceBlocks puts one blank line before every block that follows other
// text, as Claude Code lays out its transcript. Renderers need not manage
// the gaps themselves: whatever they end with, blocks never touch.
func spaceBlocks(body string) string {
	lines := strings.Split(body, "\n")
	out := make([]string, 0, len(lines)+len(lines)/4)
	for i, line := range lines {
		if i > 0 && needsGap(out[len(out)-1], line) {
			out = append(out, "")
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

// needsGap reports whether spaceBlocks puts a blank line between prev and
// line: line opens a block and prev is not blank. The decision depends on
// the two lines alone, so spaced pieces can be joined with spaceJoin.
func needsGap(prev, line string) bool {
	if strings.TrimSpace(stripANSI(prev)) == "" {
		return false
	}
	plain := stripANSI(line)
	for _, p := range blockOpeners {
		if strings.HasPrefix(plain, p) {
			return true
		}
	}
	return false
}

// spaceJoin concatenates two texts that are each already spaceBlocks'd and
// returns what spaceBlocks(a+b) would: only the lines at the seam are
// examined, so joining a spaced transcript with a short tail does not
// rescan the transcript.
func spaceJoin(a, b string) string {
	if a == "" {
		return b
	}
	if b == "" {
		return a
	}
	i := strings.LastIndexByte(a, '\n')
	if i == len(a)-1 {
		prev := a[strings.LastIndexByte(a[:i], '\n')+1 : i]
		first := b
		if j := strings.IndexByte(b, '\n'); j >= 0 {
			first = b[:j]
		}
		if needsGap(prev, first) {
			return a + "\n" + b
		}
		return a + b
	}
	// a's unterminated last line runs into b's first line: re-space from
	// the line before it.
	start := 0
	if i >= 0 {
		start = strings.LastIndexByte(a[:i], '\n') + 1
	}
	return a[:start] + spaceBlocks(a[start:]+b)
}

// sessionNoticeRow is the transcript row for a spawned session's finished
// turn: "● Session "demo" finished: completed" with the answer's first line
// under it.
func sessionNoticeRow(o *Options, data map[string]any) string {
	st := stylesFor(o)
	name, _ := data["name"].(string)
	if name == "" {
		name, _ = data["session_id"].(string)
	}
	outcome, _ := data["outcome"].(string)
	kind, _ := data["kind"].(string)
	head := core.SessionNotice(kind, name, outcome, "").Text
	if data["held"] == true {
		head += st.dim.Render(i18n.T(" · the agent will hear of it with your next message"))
	}
	row := "● " + head + "\n"
	if !o.Plain {
		row = st.accent.Render("● ") + head + "\n"
	}
	if summary, _ := data["summary"].(string); summary != "" {
		row += RenderToolResult(o, summary, nil)
	}
	return row
}
