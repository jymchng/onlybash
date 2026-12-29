package tui

import (
	"context"
	"errors"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/account"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/mcp"
)

// asksSignIn reports whether q asks to sign in to an MCP server for a call.
func asksSignIn(q *core.Question) bool {
	return q.Kind == core.QuestionServer && q.Action == core.ActionMCPSignIn
}

// callSignInMsg reports the end of a sign-in that a call waited for.
type callSignInMsg struct {
	name string
	err  error
	sent error // of the answer
}

var canOpenBrowser = account.CanOpenBrowser // tests replace it

// signInForCall signs in to the server of q in the browser, and answers the
// question afterwards.
func (m *model) signInForCall(q *core.Question, id string, answers map[string]string) tea.Cmd {
	m.history = append(m.history, "  "+m.styles.dim.Render(i18n.F("Signing in to %s in your browser. The call waits.", shownText(q.From)))+"\n\n")
	c, name, address, dir := m.opts.Client, q.From, q.URL, projectDir(&m.opts)
	return func() tea.Msg {
		msg := callSignInMsg{name: name, err: loginForCall(dir, name, address)}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if msg.err != nil {
			msg.sent = c.DecideApproval(ctx, id, core.ApprovalDenied, "user")
		} else {
			msg.sent = c.AnswerQuestions(ctx, id, answers, "")
		}
		return msg
	}
}

// loginForCall signs in to the server that the settings here call name, if it
// is the approved one at address that the person has seen.
func loginForCall(dir, name, address string) error {
	entries, err := config.MCPEntries(dir)
	if err != nil {
		return err
	}
	for i := range entries {
		e := &entries[i]
		if e.Name != name || e.Blocked != "" || e.NeedsApproval || e.Config.Disabled || !e.Config.OAuthEnabled() || e.Shown().URL != address {
			continue
		}
		if !canOpenBrowser() {
			return errs.Errorf("no browser can be opened here; run onlybash mcp login --paste %s in another terminal", name)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		ctx, stop := context.WithCancelCause(ctx)
		defer stop(nil)
		_, err := mcp.Login(ctx, config.Home(), name, e.Config.SignIn(config.Home(), name), e.Config.URL, func(u string) {
			if openLinkWith(u) != nil {
				stop(errs.Errorf("no browser could be started; run onlybash mcp login --paste %s in another terminal", name))
			}
		})
		if err != nil && errors.Is(err, context.Canceled) {
			return context.Cause(ctx)
		}
		return err
	}
	return errs.Errorf("the settings here have no approved server of this name at this address")
}

func (m *model) applyCallSignIn(msg callSignInMsg) {
	name := shownText(msg.name)
	switch {
	case msg.err != nil:
		m.history = append(m.history, m.errorLine(shownText(mcpAuthErrText(mcpAuthMsg{name: msg.name, signIn: true, err: msg.err}, ""))))
	case msg.sent != nil:
		m.history = append(m.history, m.errorLine(i18n.F("Signed in to %s, but the call did not hear of it. ", name)+m.errText(msg.sent, "")))
	default:
		m.history = append(m.history, "  "+m.styles.dim.Render(i18n.F("Signed in to %s. The call goes out once more.", name))+"\n\n")
	}
}
