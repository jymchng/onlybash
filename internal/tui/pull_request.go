package tui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/pullrequest"
	"github.com/jymchng/onlybash/internal/sandbox"
)

// askPR has gh, where there is one, look for the branch's open pull request.
// It runs git in the folder, whose configuration can name programs: only the
// folders the person trusts are asked about.
func (m *model) askPR() tea.Cmd {
	if m.opts.RemoteServer || envvar.Truthy("ONLYBASH_DISABLE_NONESSENTIAL_TRAFFIC") {
		return nil
	}
	dir, err := os.Getwd()
	if err != nil {
		return nil
	}
	return func() tea.Msg {
		if !config.TrustedRepository(dir) {
			return statusPRMsg{}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, "gh", "pr", "view", "--json", "number,url,state,isDraft,reviewDecision")
		cmd.Dir, cmd.Env = dir, append(envvar.WithoutTelemetry(os.Environ()), "GH_PROMPT_DISABLED=1", "GH_NO_UPDATE_NOTIFIER=1", "GIT_TERMINAL_PROMPT=0")
		sandbox.KillAll(cmd)
		out, err := cmd.Output()
		if err == nil {
			return statusPRMsg{pr: openPR(out)}
		}
		hint := ""
		var exit *exec.ExitError
		switch {
		case errors.Is(err, exec.ErrNotFound):
			hint = i18n.T("install gh for PR status")
		case errors.As(err, &exit) && exit.ExitCode() == 4: // gh's code for a missing login
			hint = i18n.T("gh auth login for PR status")
		default:
			return statusPRMsg{}
		}
		host, _ := askGit(ctx, dir).repo["host"].(string)
		if host != "github.com" && (host == "" || host != os.Getenv("GH_HOST")) {
			hint = ""
		}
		return statusPRMsg{hint: hint}
	}
}

func openPR(out []byte) map[string]any {
	var pr struct {
		Number                     int
		URL, State, ReviewDecision string
		IsDraft                    bool
	}
	if json.Unmarshal(out, &pr) != nil || pr.State != "OPEN" {
		return nil
	}
	state := "pending"
	switch {
	case pr.IsDraft:
		state = "draft"
	case pr.ReviewDecision == "APPROVED" || pr.ReviewDecision == "CHANGES_REQUESTED":
		state = strings.ToLower(pr.ReviewDecision)
	}
	return map[string]any{"number": pr.Number, "url": pr.URL, "review_state": state}
}

// prAfter asks again when a command changed the pull request or the branch.
func (m *model) prAfter(command string) tea.Cmd {
	if !pullrequest.Works(command) && !pullrequest.Pushes(command) {
		return nil
	}
	m.status.prAt = time.Now()
	return m.askPR()
}

// prDue asks again after a turn, once a minute at most: somebody may have
// reviewed it, or the branch is another one.
func (m *model) prDue(was *model) tea.Cmd {
	if m.sessTurns == was.sessTurns || time.Since(m.status.prAt) < time.Minute {
		return nil
	}
	m.status.prAt = time.Now()
	return m.askPR()
}

// prBadge is the pull request in the footer, and its review state.
func (m *model) prBadge() (text, state string) {
	n, _ := m.status.pr["number"].(int)
	if n == 0 {
		return m.status.prHint, ""
	}
	state, _ = m.status.pr["review_state"].(string)
	return fmt.Sprintf("PR #%d", n), state
}

// renderPR draws the badge in the colour of the review.
func renderPR(st *styles, text, state string) string {
	s := st.dim
	switch state {
	case "":
		return st.dim.Render(text)
	case "approved":
		s = st.green
	case "pending":
		s = st.yellow
	case "changes_requested":
		s = st.red
	}
	return s.lipgloss().Underline(true).UnderlineSpaces(true).Render(text)
}

// linkPR makes the footer's badge a link. It comes after the filter, which
// lets no link through.
func (m *model) linkPR(screen string) string {
	text, state := m.prBadge()
	link, _ := m.status.pr["url"].(string)
	if state == "" || m.styles.plain || envvar.Falsy("FORCE_HYPERLINK") {
		return screen
	}
	r, ok := pullrequest.Parse(link)
	badge := renderPR(m.styles, text, state)
	at := strings.LastIndex(screen, badge)
	if !ok || at < 0 || strings.ContainsFunc(r.URL, func(c rune) bool { return c <= ' ' || c > '~' }) {
		return screen
	}
	return screen[:at] + "\x1b]8;;" + r.URL + "\x1b\\" + badge + "\x1b]8;;\x1b\\" + screen[at+len(badge):]
}
