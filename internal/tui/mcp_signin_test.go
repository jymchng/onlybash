package tui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/mcp"
)

func TestSignInForACall(t *testing.T) {
	canOpenBrowser = func() bool { return true }
	defer func() { openLinkWith = openInBrowser }()
	for name, c := range map[string]struct {
		page   string // where the server has its sign-in page
		other  bool   // the settings have another address
		answer int    // the row
		opened bool
		sent   string
		says   string
	}{
		"yes":             {opened: true, sent: "answer", says: "Signed in to linear"},
		"no":              {answer: 1, sent: "answer"},
		"another address": {other: true, sent: "decision", says: "no approved server"},
		"a program":       {page: "file:///usr/bin/true", sent: "decision", says: "no http address"},
	} {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("ONLYBASH_HOME", home)
			mux := http.NewServeMux()
			srv := httptest.NewServer(mux)
			defer srv.Close()
			page := srv.URL + "/authorize"
			if c.page != "" {
				page = c.page
			}
			mux.HandleFunc("/.well-known/oauth-authorization-server", func(w http.ResponseWriter, _ *http.Request) {
				_ = json.NewEncoder(w).Encode(map[string]string{"authorization_endpoint": page, "token_endpoint": srv.URL + "/token", "registration_endpoint": srv.URL + "/register"})
			})
			mux.HandleFunc("/register", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, `{"client_id":"c"}`) })
			mux.HandleFunc("/token", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, `{"access_token":"new"}`) })
			sent := ""
			mux.HandleFunc("/v1/approvals/apr_1/", func(w http.ResponseWriter, r *http.Request) {
				sent = filepath.Base(r.URL.Path)
				fmt.Fprint(w, "{}")
			})
			opened := false
			openLinkWith = func(u string) error {
				opened = true
				at, _ := url.Parse(u)
				resp, err := http.Get(at.Query().Get("redirect_uri") + "?code=x&state=" + at.Query().Get("state"))
				if err == nil {
					resp.Body.Close()
				}
				return err
			}
			address := srv.URL + "/mcp"
			if c.other {
				address = "https://example.com/mcp"
			}
			settings := fmt.Sprintf(`{"mcpServers":{"linear":{"type":"http","url":%q,"auth":"oauth"}}}`, address)
			if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(settings), 0o600); err != nil {
				t.Fatal(err)
			}
			o := plainOpts()
			o.Client = client.New(srv.URL)
			m := newModel(o)
			m.width, m.height, m.running = 60, 40, true
			ask := q("Sign in again?\n\n"+srv.URL+"/mcp", "Sign in", false, core.AnswerSignIn, "Not now")
			ask["kind"], ask["from"], ask["closed"], ask["action"], ask["url"] = "mcp_server", "linear", true, core.ActionMCPSignIn, srv.URL+"/mcp"
			mm, _ := m.handleEvent(questionEvent(ask))
			m = *mm
			if view := m.renderQuestionSheet(60); !strings.Contains(view, "MCP server linear needs you to sign in") || !strings.Contains(view, srv.URL+"/mcp") || opened {
				t.Errorf("opened %v before an answer:\n%s", opened, view)
			}
			m.question.cursor[0] = c.answer
			m.question.picked[0] = map[int]bool{c.answer: true}
			cmd := m.submitAnswers()
			got, _ := m.Update(cmd())
			m = got.(model)
			if opened != c.opened || sent != c.sent || mcp.HasToken(home, "linear") != c.opened {
				t.Errorf("opened %v, sent %q", opened, sent)
			}
			if h := strings.Join(m.history, "") + fmt.Sprint(m.errTexts); !strings.Contains(strings.Join(strings.Fields(h), " "), c.says) {
				t.Errorf("%s", h)
			}
		})
	}
}
