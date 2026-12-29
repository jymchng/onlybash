package tui

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/mcp"
)

// In a conversation on another computer the sign-in opened a browser for a
// token on this one, which the call there never sees.
func TestSignInForACallOnAHost(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	opened := false
	openLinkWith = func(string) error { opened = true; return nil }
	defer func() { openLinkWith = openInBrowser }()
	sent := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			body, _ := io.ReadAll(r.Body)
			sent = r.URL.Path + " " + string(body)
		}
		_, _ = io.WriteString(w, "{}")
	}))
	defer srv.Close()
	o := plainOpts()
	o.Client = client.New(srv.URL).Rebase("/v1/remote/hosts/gpu")
	m := newModel(o)
	m.width, m.height, m.running = 70, 40, true
	ask := q("Sign in again?\n\nhttps://mcp.example.com", "Sign in", false, core.AnswerSignIn, "Not now")
	ask["kind"], ask["from"], ask["closed"], ask["action"], ask["url"] = "mcp_server", "linear", true, core.ActionMCPSignIn, "https://mcp.example.com"
	mm, _ := m.handleEvent(questionEvent(ask))
	m = *mm
	view := strings.Join(strings.Fields(stripANSI(m.renderQuestionSheet(70))), " ")
	if !strings.Contains(view, "The sign-in belongs on gpu, which calls this server. Run there: onlybash mcp login --paste linear") || !strings.Contains(view, "1. I have signed in there") {
		t.Error(view)
	}
	m.question.picked[0] = map[int]bool{0: true}
	if cmd := m.submitAnswers(); cmd != nil {
		cmd()
	}
	if opened || !strings.Contains(sent, "/v1/remote/hosts/gpu/v1/approvals/") || !strings.Contains(sent, core.AnswerSignIn) {
		t.Errorf("opened %t, sent %q", opened, sent)
	}
	m.mcpPanel = &mcpSheet{}
	if m.mcpSignIn(mcp.Status{Name: "linear"}) != nil || !strings.Contains(m.mcpPanel.err, "onlybash mcp login --paste linear, then Reconnect") {
		t.Errorf("/mcp: %q", m.mcpPanel.err)
	}
	if m.mcpSignOut(mcp.Status{Name: "linear"}) != nil || !strings.Contains(m.mcpPanel.err, "onlybash mcp logout linear") {
		t.Errorf("/mcp: %q", m.mcpPanel.err)
	}
}
