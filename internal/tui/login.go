package tui

import (
	"context"
	"errors"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/account"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/i18n"
)

// The /login panel, after Claude Code's: the browser opens, and the address
// and a line for a code are there for a browser on another computer.

type loginSheet struct {
	_      [0]func()
	flow   *account.Login
	ctx    context.Context
	cancel context.CancelFunc
	asking bool // the website, whether it can sign anybody in
	opened bool
	code   string
	busy   bool // the pasted code is being checked
	err    string
	over   bool // the sign-in ended with err
	copied bool
	who    *account.Account
}

// loginMsg is the end of a sign-in or of a pasted code, or with page set, that
// the website is ready and the browser may be open.
type loginMsg struct {
	flow   *account.Login
	token  string
	err    error
	pasted bool
	page   bool
	opened bool
}

// startLogin begins a sign-in, loginPage opens its page; tests replace them.
var (
	startLogin = func() *account.Login { return account.Start(account.Person) }
	loginPage  = func(l *account.Login) bool {
		return account.CanOpenBrowser() && openInBrowser(l.BrowserURL) == nil
	}
)

func (m *model) openLogin() tea.Cmd {
	flow := startLogin()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	m.login = &loginSheet{flow: flow, ctx: ctx, cancel: cancel, asking: true}
	m.menuOpen, m.mentionOpen = false, false
	return func() tea.Msg {
		if err := flow.Ready(ctx); err != nil {
			return loginMsg{flow: flow, err: err}
		}
		return loginMsg{flow: flow, page: true, opened: loginPage(flow)}
	}
}

func (m *model) closeLogin() {
	s := m.login
	m.login = nil
	s.cancel()
	s.flow.Close()
	if s.who != nil {
		m.sessionReply("/login", strings.TrimSpace(i18n.F("Login successful. Signed in as %s.", s.who)+" "+s.who.Note), false)
	} else {
		m.sessionReply("/login", i18n.T("Login interrupted"), false)
	}
}

func (m *model) applyLogin(msg loginMsg) tea.Cmd {
	s := m.login
	if s == nil || s.flow != msg.flow || s.who != nil {
		return nil // esc was first
	}
	s.asking = false
	if msg.page {
		s.opened = msg.opened
		return func() tea.Msg {
			token, _, err := s.flow.Wait(s.ctx)
			return loginMsg{flow: s.flow, token: token, err: err}
		}
	}
	if msg.pasted {
		s.busy = false
	}
	err := msg.err
	if err == nil {
		if s.who, err = account.Save(config.Home(), msg.token); err == nil {
			s.err = ""
			s.flow.Close()
			return m.authHook("auth_success", "OnlyBash login successful")
		}
	}
	s.code = ""
	s.over = s.over || !msg.pasted
	s.err = capital(err.Error()) + "."
	if errors.Is(err, context.DeadlineExceeded) {
		s.err = i18n.T("Nobody finished the sign-in within 15 minutes.")
	}
	if account.NotSaved(err) {
		return m.authHook("auth_storage_failure", s.err)
	}
	return nil
}

// authHook tells the Notification hooks of the end of a sign-in. Before the
// first prompt there is no conversation to have hooks.
func (m *model) authHook(kind, text string) tea.Cmd {
	if m.opts.Client == nil || m.sessionID == "" {
		return nil
	}
	return m.runSessionHook(m.sessionID, hooks.Notification, kind, text)
}

// capital starts a sentence; an address stays as it is.
func capital(s string) string {
	if strings.HasPrefix(s, "http") {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func (m *model) handleLoginKey(msg tea.KeyMsg) tea.Cmd {
	s := m.login
	key := msg.String()
	switch {
	case key == "esc", key == "ctrl+c", key == "enter" && s.who != nil:
		m.closeLogin()
	case s.who != nil, s.busy, s.asking:
	case key == "enter" && s.over:
		s.cancel()
		s.flow.Close()
		return m.openLogin()
	case s.over:
	case key == "enter":
		if strings.TrimSpace(s.code) == "" {
			return nil
		}
		s.busy, s.err = true, ""
		flow, ctx, code := s.flow, s.ctx, s.code
		return func() tea.Msg {
			token, _, err := flow.Paste(ctx, code)
			return loginMsg{flow: flow, token: token, err: err, pasted: true}
		}
	case key == "c" && s.code == "" && !msg.Paste:
		copyToClipboard(s.flow.PasteURL)
		s.copied = true
	case key == "ctrl+u":
		s.code = ""
	case msg.Type == tea.KeyBackspace:
		s.code = s.code[:max(0, len(s.code)-1)]
	case msg.Type == tea.KeyRunes && len(s.code) < 8<<10:
		for _, r := range msg.Runes {
			if r > ' ' && r <= '~' {
				s.code += string(r)
			}
		}
	}
	return nil
}

func (m *model) renderLogin(width int) string {
	s, st := m.login, m.styles
	var b textBuilder
	b.WriteString(st.dim.Render(strings.Repeat("▔", max(1, width))) + "\n")
	line := indentedLines(&b)
	para := func(text string, style func(...string) string) {
		for _, l := range wrapText(text, max(10, width-4)) {
			line(style(l))
		}
	}
	plain := func(s ...string) string { return strings.Join(s, "") }
	copied := i18n.T("(c to copy)")
	if s.copied {
		copied = i18n.T("(copied)")
	}
	line(st.bold.Render(i18n.T("Login")))
	line("")
	switch {
	case s.who != nil:
		para(i18n.F("Logged in as %s", s.who), plain)
		if s.who.Note != "" {
			para(s.who.Note, plain)
		}
		para(i18n.T("Login successful. Press Enter to continue…"), st.green.Render)
		return b.String()
	case s.over:
		para(s.err, st.red.Render)
		line("")
		line(st.dim.Render(i18n.T("enter to try again · esc to cancel")))
		return b.String()
	case s.asking:
		line(i18n.T("Asking the website…"))
		line("")
		line(st.dim.Render(i18n.T("esc to cancel")))
		return b.String()
	case s.opened:
		line(i18n.T("Opening browser to sign in…"))
		line("")
		para(i18n.T("Browser didn't open? Use the address below to sign in ")+copied, st.dim.Render)
	default:
		para(i18n.T("Open this address in a browser, on any computer, to sign in with Google or GitHub ")+copied, plain)
	}
	b.WriteString("\n" + ansi.Hardwrap(s.flow.PasteURL, max(10, width), true) + "\n\n") // whole lines: they can be marked
	if s.err != "" {
		para(s.err, st.red.Render)
	}
	shown := strings.Repeat("*", min(len(s.code), max(5, width-36)))
	switch {
	case s.busy:
		line(i18n.T("Checking the code…"))
	default:
		line(i18n.T("Paste code here if prompted > ") + shown + "█")
	}
	line("")
	line(st.dim.Render(i18n.T("esc to cancel")))
	return b.String()
}

// logoutCommand is /logout. A turn that runs goes on.
func (m *model) logoutCommand() {
	was, err := account.SignOut(config.Home())
	text := i18n.T("Successfully logged out from your OnlyBash account.")
	switch {
	case err != nil:
		text = capital(err.Error())
	case !was:
		text = i18n.T("You were not signed in on this computer.")
	}
	if len(account.Env()) > 0 {
		text += " " + i18n.F("%s is still set.", account.TokenVar)
	}
	m.sessionReply("/logout", text, err != nil)
}

// loginLabel is /status' line about the account.
func loginLabel() string {
	a, err := account.Current(config.Home())
	if errors.Is(err, account.ErrSignedOut) {
		return i18n.T("not signed in (optional) · /login")
	}
	if err != nil {
		return err.Error() + " · /login"
	}
	label := a.String() + " · " + a.Method()
	if a.FromEnv {
		label += " · " + account.TokenVar
	}
	return label
}
