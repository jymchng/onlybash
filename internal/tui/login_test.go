package tui

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/account"
	"github.com/jymchng/onlybash/internal/account/accounttest"
	"github.com/jymchng/onlybash/internal/account/accounttest/standin"
	"github.com/jymchng/onlybash/internal/config"
)

func loginModel(t *testing.T) (model, *account.Login) {
	t.Helper()
	site, stop := standin.Start()
	loginSite = site
	t.Cleanup(stop)
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	was, wasPage := startLogin, loginPage
	flow := account.Start(account.Person)
	startLogin, loginPage = func() *account.Login { return flow }, func(*account.Login) bool { return true }
	t.Cleanup(func() { startLogin, loginPage = was, wasPage; flow.Close() })
	m := newModel(plainOpts())
	m.width, m.height, m.running = 60, 40, true
	return m, flow
}

// openedLogin is m after /login, with the page open.
func openedLogin(t *testing.T, m model) (model, tea.Cmd) {
	t.Helper()
	next, wait := m.Update(m.runCommand("/login", "")())
	return next.(model), wait
}

// A website that cannot sign anybody in: no browser opens, and why is shown.
func TestLoginPanelNotSetUp(t *testing.T) {
	m, _ := loginModel(t)
	loginSite.Set(func(s *accounttest.Site) { s.NotSetUp = true })
	loginPage = func(*account.Login) bool { t.Error("a browser opened"); return true }
	m, _ = openedLogin(t, m)
	if view := strings.Join(strings.Fields(m.renderLogin(60)), " "); !strings.Contains(view, "Google and GitHub are not set up there") || !strings.Contains(view, "Enter to try again") {
		t.Error(view)
	}
	loginSite.Set(func(s *accounttest.Site) { s.NotSetUp = false })
	loginPage = func(*account.Login) bool { return true }
	next, cmd := m.Update(kEnter)
	m = next.(model)
	next, _ = m.Update(m.loginResult(cmd))
	if m = next.(model); !strings.Contains(m.renderLogin(60), "Paste code here") {
		t.Errorf("enter did not try again:\n%s", m.renderLogin(60))
	}
}

var loginSite *accounttest.Site

func page(t *testing.T, address string) string {
	t.Helper()
	resp, err := http.Get(address)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return string(b)
}

// /login while a turn runs: the browser brings the sign-in, the turn goes on.
func TestLoginPanel(t *testing.T) {
	m, flow := loginModel(t)
	m, wait := openedLogin(t, m)
	view := m.renderLogin(60)
	if !strings.Contains(strings.ReplaceAll(view, "\n", ""), flow.PasteURL) || !strings.Contains(view, "Paste code here if prompted") {
		t.Errorf("the whole address is not there:\n%s", view)
	}
	page(t, flow.BrowserURL)
	next, _ := m.Update(wait())
	m = next.(model)
	if view := m.renderLogin(60); !strings.Contains(view, "Logged in as Test Person (person@example.com)") || !strings.Contains(view, "Login successful") {
		t.Errorf("%s", view)
	}
	m = pressKeys(t, m, kEnter)
	if m.login != nil || !m.running {
		t.Error("the panel is still open, or the turn ended")
	}
	if got := loginLabel(); got != "Test Person (person@example.com) · GitHub account" {
		t.Error(got)
	}
	m.runCommand("/logout", "")
	if _, err := account.Current(config.Home()); err == nil || !m.running {
		t.Error("still signed in, or the turn ended")
	}
	if got := loginLabel(); got != "not signed in to OnlyBash · /login" {
		t.Error(got)
	}
}

func TestLoginPanelPaste(t *testing.T) {
	m, flow := loginModel(t)
	m, _ = openedLogin(t, m)
	paste := func(text string) {
		next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(text), Paste: true})
		m = next.(model)
		if view := m.renderLogin(60); strings.Contains(view, text) {
			t.Errorf("the code is shown:\n%s", view)
		}
		next, cmd := m.Update(kEnter)
		m = next.(model)
		if m.login == nil || !m.login.busy {
			t.Fatal("enter did not send the code")
		}
		deadline := time.Now().Add(10 * time.Second)
		for m.login.busy && time.Now().Before(deadline) {
			next, _ = m.Update(m.loginResult(cmd))
			m = next.(model)
		}
	}
	copied := ""
	was := osc52
	osc52 = func(s string) { copied = s }
	defer func() { osc52 = was }()
	t.Setenv("PATH", "")
	m = pressKeys(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("c")})
	if copied != flow.PasteURL || !strings.Contains(m.renderLogin(60), "(copied)") {
		t.Errorf("c copied %q", copied)
	}
	paste("wrong-code")
	if view := m.renderLogin(60); !strings.Contains(view, "invalid_code") || !strings.Contains(view, "Paste code here") {
		t.Errorf("%s", view)
	}
	paste(page(t, flow.PasteURL))
	if m.login.who == nil {
		t.Errorf("%s", m.renderLogin(60))
	}
}

func TestLoginPanelEsc(t *testing.T) {
	m, _ := loginModel(t)
	m, wait := openedLogin(t, m)
	m = pressKeys(t, m, kEsc)
	if h := strings.Join(m.history, ""); m.login != nil || !m.running || !strings.Contains(h, "Login interrupted") {
		t.Errorf("%s", h)
	}
	next, _ := m.Update(wait())
	if m = next.(model); m.login != nil {
		t.Error("a late answer opened it again")
	}
}

// loginResult finds the login's answer among what cmd returns.
func (m *model) loginResult(cmd tea.Cmd) tea.Msg {
	if cmd == nil {
		return nil
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, c := range batch {
			if c == nil {
				continue
			}
			got := make(chan tea.Msg, 1)
			go func() { got <- c() }()
			select {
			case r := <-got:
				if l, ok := r.(loginMsg); ok {
					return l
				}
			case <-time.After(5 * time.Second):
			}
		}
	}
	return msg
}
