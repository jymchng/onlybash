package tui

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"reflect"
	goruntime "runtime"
	"strings"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/sandbox"
	"github.com/jymchng/onlybash/internal/shell"
	"github.com/jymchng/onlybash/internal/termtext"
)

// statusDebounce joins the changes of a moment into one run of the command.
const statusDebounce = 300 * time.Millisecond

type (
	// statusLineMsg carries the statusLine command's output and what was found
	// out for its input. run says which run it is.
	statusLineMsg struct {
		text string
		run  int
		git  *statusGit
		diff *statusDiff
	}
	statusDueMsg   struct{ change int }
	statusTimerMsg struct{ timer int }
	statusPRMsg    struct {
		pr   map[string]any
		hint string
	}
)

// statusState is what the status line keeps between the runs of its command.
// The copies of the model share it (TestModelCopySize): only the update loop
// touches it, and what statusChanged compares is in the model itself.
type statusState struct {
	run, change, timer int
	cancel             context.CancelFunc // ends the run that is under way
	git                *statusGit
	diff               *statusDiff
	pr                 map[string]any
	prAt               time.Time
	prHint             string             // what is missing to know the pull request
	host               string             // where a reference to an issue leads, "" for no links
	still              bool               // the system asks for less motion
	last               map[string]float64 // the last answer's tokens
	cache              cacheCount
}

// statusGit is what git says about the folder. It is asked once.
type statusGit struct {
	worktree string
	repo     map[string]any
}

// statusDiff are the lines the conversation changed, up to one of its turns.
type statusDiff struct {
	session        string
	turns          int
	added, removed int
	known          bool
}

// StatusWorktree is the worktree of --worktree, as the status line shows it.
type StatusWorktree struct {
	Name           string `json:"name"`
	Path           string `json:"path"`
	Branch         string `json:"branch,omitempty"`
	OriginalCwd    string `json:"original_cwd"`
	OriginalBranch string `json:"original_branch,omitempty"`
}

// statusInput is the session as Claude Code's documentation of the status line
// describes it. What OnlyBash does not know is left out.
func (m *model) statusInput(cwd string) map[string]any {
	l := m.status.last
	size, in := l["context_window"], l["input_tokens"]+l["cache_read_tokens"]+l["cache_write_tokens"]
	window := map[string]any{
		"used_tokens": m.ctxUsed, "autocompact_tokens": m.ctxLimit,
		"total_input_tokens": in, "total_output_tokens": l["output_tokens"],
		"used_percentage": nil, "remaining_percentage": nil, "current_usage": nil,
	}
	if size > 0 {
		window["context_window_size"] = size
	}
	if m.ctxUsed > 0 {
		window["used_percentage"], window["remaining_percentage"] = m.ctxPercent, 100-m.ctxPercent
	}
	if in > 0 {
		window["current_usage"] = map[string]any{"input_tokens": l["input_tokens"], "output_tokens": l["output_tokens"],
			"cache_read_input_tokens": l["cache_read_tokens"], "cache_creation_input_tokens": l["cache_write_tokens"]}
	}
	cost, _ := conversationCost(m)
	session := map[string]any{
		"session_id": m.sessionID,
		"cwd":        cwd,
		"model":      map[string]any{"id": m.opts.Model, "display_name": m.opts.Model},
		"version":    m.opts.Version,
		"cost": map[string]any{"total_cost_usd": cost, "total_duration_ms": time.Since(m.launched).Milliseconds(),
			"total_api_duration_ms": m.sessAPI.Milliseconds()},
		"context_window":      window,
		"exceeds_200k_tokens": in+l["output_tokens"] > 200_000,
		"permission_mode":     string(m.opts.Permission),
		"fast_mode":           false,
		"thinking":            map[string]any{"enabled": !m.opts.NoThinking},
	}
	set := func(name string, value any, is bool) {
		if is {
			session[name] = value
		}
	}
	prompt := firstNonEmptyStr(m.taskID, m.lastTaskID)
	set("session_name", m.opts.SessionTitle, m.opts.SessionTitle != "")
	set("prompt_id", prompt, prompt != "")
	set("transcript_path", filepath.Join(m.opts.DataDir, "sessions", m.sessionID, "memory", "transcript.json"), m.opts.DataDir != "" && m.sessionID != "")
	level := m.effortFor(m.provider, m.opts.Model).taken
	set("effort", map[string]any{"level": level}, level != "")
	tree := m.opts.Worktree
	if in := m.opts.InWorktree; in != nil {
		tree = &StatusWorktree{Name: filepath.Base(in.Path), Path: in.Path, Branch: in.Branch, OriginalCwd: in.From}
	}
	set("worktree", tree, tree != nil)
	set("pr", m.status.pr, m.status.pr != nil)
	if m.vim != nil {
		session["vim"] = map[string]any{"mode": m.vim.mode.String()}
	}
	if style, _, here := m.activeStyle(); here {
		session["output_style"] = map[string]any{"name": style}
	}
	if m.opts.MainAgent != "" {
		session["agent"] = map[string]any{"name": m.opts.MainAgent}
	}
	if m.statusRequests > 0 {
		session["prompt_cache"] = m.statusCache()
	}
	return session
}

func (m *model) statusCache() map[string]any {
	total, cached := m.promptIn+m.promptCacheRead+m.promptCacheWrite, m.promptCacheRead+m.promptCacheWrite
	c := map[string]any{"caching_observed": cached > 0, "requests": m.statusRequests, "cache_write_tokens": m.promptCacheWrite,
		"hit_ratio": nil, "warm": false, "expires_at": nil}
	if total > 0 {
		c["hit_ratio"] = float64(m.promptCacheRead) / float64(total)
	}
	m.status.cache.missFields(c)
	if a := m.answered; a != nil && a.cached > 0 {
		life := cacheLife(switchSettings(), a.provider)
		c["ttl"] = "5m"
		if life >= time.Hour {
			c["ttl"] = fmt.Sprintf("%dh", life/time.Hour)
		}
		c["warm"], c["expires_at"] = time.Since(a.at) < life, a.at.Add(life).Unix()
	}
	return c
}

// noteUsage keeps a context.usage event for the status line.
func (m *model) noteUsage(data map[string]any) {
	last := map[string]float64{}
	m.statusRequests++
	for _, k := range []string{"input_tokens", "output_tokens", "cache_read_tokens", "cache_write_tokens", "context_window"} {
		last[k], _ = data[k].(float64)
	}
	m.status.last = last
}

// refreshStatusLine runs the statusLine command now, as Claude Code does: the
// session as JSON on stdin, its output (colours kept) shown under the footer.
// A run that is under way ends.
func (m *model) refreshStatusLine() tea.Cmd {
	command := m.opts.StatusLine.Command
	if command == "" {
		return nil
	}
	if m.status.cancel != nil {
		m.status.cancel()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	m.status.run++
	m.status.cancel = cancel
	cwd, _ := os.Getwd()
	if in := m.opts.InWorktree; in != nil {
		cwd = in.Dir
	}
	session, msg := m.statusInput(cwd), statusLineMsg{run: m.status.run, git: m.status.git, diff: m.status.diff}
	project, dirs := projectDir(&m.opts), append([]string{}, m.opts.AddDirs...)
	want, c := statusDiff{session: m.sessionID, turns: m.sessTurns}, m.opts.Client
	env := append(envvar.WithoutTelemetry(os.Environ()), fmt.Sprintf("COLUMNS=%d", m.width), fmt.Sprintf("LINES=%d", m.height))
	return func() tea.Msg {
		defer cancel()
		if msg.git == nil {
			msg.git = askGit(ctx, cwd)
		}
		if d := msg.diff; c != nil && want.session != "" && (d == nil || d.session != want.session || d.turns != want.turns) {
			if info, err := c.RewindInfo(ctx, want.session); err == nil {
				want.known = info.FilesOff == ""
				for _, p := range info.Prompts {
					want.added, want.removed = want.added+p.Insertions, want.removed+p.Deletions
				}
				msg.diff = &want
			}
		}
		workspace := map[string]any{"current_dir": cwd, "project_dir": project, "added_dirs": dirs}
		if msg.git.worktree != "" {
			workspace["git_worktree"] = msg.git.worktree
		}
		if msg.git.repo != nil {
			workspace["repo"] = msg.git.repo
		}
		session["workspace"] = workspace
		if d := msg.diff; d != nil && d.known {
			cost := session["cost"].(map[string]any)
			cost["total_lines_added"], cost["total_lines_removed"] = d.added, d.removed
		}
		input, _ := json.Marshal(session)
		cmd := shell.Command(ctx, statusShell(), command)
		cmd.Stdin, cmd.Env = bytes.NewReader(input), env
		sandbox.KillAll(cmd)
		out, err := cmd.Output()
		if err == nil || len(out) > 0 {
			msg.text = strings.TrimRight(strings.ReplaceAll(string(out), "\r", ""), "\n")
		}
		return msg
	}
}

// statusLineSoon runs the command when nothing has changed for a moment.
func (m *model) statusLineSoon() tea.Cmd {
	if m.opts.StatusLine.Command == "" {
		return nil
	}
	m.status.change++
	due := statusDueMsg{m.status.change}
	return tea.Tick(statusDebounce, func(time.Time) tea.Msg { return due })
}

// statusAtStart is statusLineSoon for Init, which cannot change the model.
func (m *model) statusAtStart() tea.Cmd {
	if m.opts.StatusLine.Command == "" {
		return nil
	}
	due := statusDueMsg{m.status.change}
	return func() tea.Msg { return due }
}

// statusTimer waits for the next run of refreshInterval, if one is set.
func (m *model) statusTimer() tea.Cmd {
	l := &m.opts.StatusLine
	if l.Command == "" || l.RefreshInterval < 1 {
		return nil
	}
	next := statusTimerMsg{m.status.timer}
	return tea.Tick(statusInterval(l.RefreshInterval), func(time.Time) tea.Msg { return next })
}

// statusInterval is refreshInterval as a time, a day at most: a number too
// large for one would leave no pause at all.
func statusInterval(seconds float64) time.Duration {
	return time.Duration(min(seconds, 24*60*60) * float64(time.Second))
}

// statusChanged looks after each update whether the status line is due.
func (m *model) statusChanged(was *model) tea.Cmd {
	if m.opts.StatusLine.Command == "" || m.opts.Permission == was.opts.Permission && m.ctxUsed == was.ctxUsed && m.statusRequests == was.statusRequests &&
		m.sessTurns == was.sessTurns && m.sessCost == was.sessCost && m.sessionID == was.sessionID && m.opts.SessionTitle == was.opts.SessionTitle && m.opts.Model == was.opts.Model &&
		m.opts.Effort == was.opts.Effort && m.opts.SavedEffort == was.opts.SavedEffort && m.opts.NoThinking == was.opts.NoThinking && m.width == was.width {
		return nil
	}
	return m.statusLineSoon()
}

// statusMessage takes the status line's own messages.
func (m *model) statusMessage(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case statusDueMsg:
		if msg.change == m.status.change {
			m.readLimits()
			return m.refreshStatusLine()
		}
	case statusTimerMsg:
		if msg.timer == m.status.timer {
			m.readLimits()
			return tea.Batch(m.refreshStatusLine(), m.statusTimer())
		}
	case surroundingsMsg:
		m.status.host, m.status.still = msg.host, msg.still
		m.followMotion()
	case statusPRMsg:
		same := reflect.DeepEqual(m.status.pr, msg.pr)
		if m.status.pr, m.status.prHint = msg.pr, msg.hint; !same {
			return m.statusLineSoon()
		}
	case statusLineMsg:
		if msg.run != m.status.run || m.opts.StatusLine.Command == "" {
			return nil
		}
		m.statusText, m.status.git, m.status.diff = msg.text, msg.git, msg.diff
	}
	return nil
}

// statusRows is the output as it goes under the footer, a third of the screen
// at most.
func (m *model) statusRows() []string {
	if m.statusText == "" {
		return nil
	}
	rows := strings.Split(settled(m.statusText), "\n")
	if m.height > 0 {
		rows = rows[:min(len(rows), max(1, m.height/3))]
	}
	return rows
}

// gitWait is how long the status line waits for git, out of the ten seconds
// that it has: a slow git costs its two fields, not the line.
var gitWait = 3 * time.Second

func askGit(ctx context.Context, dir string) *statusGit {
	ctx, cancel := context.WithTimeout(ctx, gitWait)
	defer cancel()
	run := func(args ...string) string {
		cmd := exec.CommandContext(ctx, "git", args...)
		cmd.Dir, cmd.WaitDelay = dir, 100*time.Millisecond
		out, _ := cmd.Output()
		return strings.TrimSpace(string(out))
	}
	g := &statusGit{repo: repoOf(run("remote", "get-url", "origin"))}
	if d := filepath.ToSlash(run("rev-parse", "--absolute-git-dir")); path.Base(path.Dir(d)) == "worktrees" {
		g.worktree = path.Base(d)
	}
	return g
}

// repoOf reads a remote's address: a URL, or host:path as ssh takes it.
func repoOf(remote string) map[string]any {
	host, name := "", ""
	if u, err := url.Parse(remote); err == nil && u.Host != "" {
		host, name = u.Hostname(), u.Path
	} else if h, p, ok := strings.Cut(remote, ":"); ok && !strings.ContainsAny(h, `/\`) && len(h) > 1 {
		host, name = h[strings.LastIndex(h, "@")+1:], p
	}
	name = strings.TrimSuffix(strings.Trim(name, "/"), ".git")
	i := strings.LastIndex(name, "/")
	if host == "" || i < 1 {
		return nil
	}
	return map[string]any{"host": host, "owner": name[:i], "name": name[i+1:]}
}

// statusLineCommand runs /statusline: a shell command is saved as statusLine in
// the user settings, other words are for the agent, who writes one.
func (m *model) statusLineCommand(args string) tea.Cmd {
	arg := strings.TrimSpace(args)
	command := strings.TrimSpace("/statusline " + args)
	switch strings.TrimSuffix(strings.ToLower(arg), " it") {
	case "":
		if m.opts.StatusLine.Command == "" {
			return m.askStatusLine("") // from the shell's prompt, as Claude Code
		}
		m.sessionReply(command, i18n.F("Status line command: %s · /statusline WHAT TO SHOW changes it, /statusline delete removes it", m.opts.StatusLine.Command), false)
		return nil
	case "off", "none", "remove", "delete", "clear":
		m.opts.StatusLine.Command, m.statusText = "", ""
		if err := saveStatusLine(""); err != nil {
			m.sessionReply(command, i18n.T("Status line off for now, but not saved. ")+m.errText(err, command), true)
		} else {
			m.sessionReply(command, i18n.T("Status line removed."), false)
		}
		return nil
	}
	if !shellLine(arg) {
		return m.askStatusLine(arg)
	}
	m.opts.StatusLine.Command = arg
	text := i18n.T("Status line set. It runs after each answer.")
	if err := saveStatusLine(arg); err != nil {
		text += i18n.T(" Not saved. ") + m.errText(err, "/statusline …")
	}
	m.sessionReply(command, text, false)
	m.status.timer++ // the old one's ends
	if timer := m.statusTimer(); timer != nil {
		return tea.Batch(m.refreshStatusLine(), timer)
	}
	return m.refreshStatusLine()
}

// askStatusLine has the agent write a status line; applyAskedStatus takes it.
func (m *model) askStatusLine(what string) tea.Cmd {
	if m.opts.RemoteServer {
		m.sessionReply(strings.TrimSpace("/statusline "+what), i18n.T("The agent works on another computer and cannot write a status line for this one. Give a command: /statusline COMMAND"), true)
		return nil
	}
	if !m.running {
		m.statusAsked = true
	}
	return m.runSkill("/statusline", what)
}

// applyAskedStatus reads the status line from the settings after a turn that
// was to write one.
func (m *model) applyAskedStatus() tea.Cmd {
	if !m.statusAsked {
		return nil
	}
	st, err := config.LoadSettings()
	if err != nil || st.StatusLine == nil || st.StatusLine.Type != "" && st.StatusLine.Type != "command" || *st.StatusLine == m.opts.StatusLine {
		return nil // perhaps the next turn writes it
	}
	m.statusAsked, m.opts.StatusLine = false, *st.StatusLine
	m.status.timer++
	return tea.Batch(m.refreshStatusLine(), m.statusTimer())
}

// shellLine reports whether text is a command rather than words: it starts
// with a program, a path or something else that no sentence starts with.
func shellLine(text string) bool {
	first, rest, _ := strings.Cut(text, " ")
	if first == "make" {
		next, _, _ := strings.Cut(strings.TrimSpace(rest), " ")
		switch next {
		case "it", "me", "a", "an", "the", "my", "one":
			return false
		}
	}
	for _, r := range first {
		if !unicode.IsLetter(r) && r != ',' && r != ':' {
			return true
		}
	}
	switch first {
	case "echo", "printf", "cd", "if", "for", "while", "test", "read", "eval", "exec", "export", "set":
		return true
	}
	_, err := exec.LookPath(first)
	return err == nil
}

// saveStatusLine writes the statusLine setting (empty removes it).
var saveStatusLine = func(command string) error {
	if command == "" {
		return config.SetSetting("statusLine", "")
	}
	var line config.StatusLine
	if st, err := config.LoadSettings(); err == nil && st.StatusLine != nil {
		line = *st.StatusLine // its other fields stay
	}
	line.Type, line.Command = "command", command
	b, _ := json.Marshal(line)
	return config.SetSetting("statusLine", string(b))
}

// statusShell runs the status line: sh, or on Windows the bash tool's shell.
func statusShell() string {
	if goruntime.GOOS == "windows" {
		return shell.Path()
	}
	return "sh"
}

// applyWorktree follows the conversation into a worktree, and out of it.
func (m *model) applyWorktree(ev *core.Event) {
	var data struct {
		Worktree *core.SessionWorktree `json:"worktree"`
		Message  string                `json:"message"`
	}
	raw, err := json.Marshal(ev.Data)
	if err != nil || json.Unmarshal(raw, &data) != nil {
		return
	}
	m.opts.InWorktree, m.status.git = data.Worktree, nil
	if data.Message != "" {
		m.flushAnswer()
		m.history = append(m.history, m.styles.yellow.Render(termtext.Printable(data.Message))+"\n\n")
	}
}
