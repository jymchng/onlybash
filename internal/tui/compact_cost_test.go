package tui

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/client"
)

// What a /compact used counts in the session's totals, whether it worked or
// not. An error without usage (an older daemon) adds nothing.
func TestCompactCountsInSessionTotals(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name   string
		status int
		body   string
		cost   float64
		tokens int64
	}{
		{"done", 200, `{"tokens_before":900,"tokens_after":100,"tokens":1200,"cost_usd":0.25}`, 0.25, 1200},
		{"failed", 500, `{"error":{"code":"internal","message":"empty summary","usage":{"tokens":1200,"cost_usd":0.25}}}`, 0.25, 1200},
		{"failed, no price", 409, `{"error":{"code":"conflict","message":"empty summary","usage":{"tokens":1200}}}`, 0, 1200},
		{"failed, older daemon", 500, `{"error":{"code":"internal","message":"empty summary"}}`, 0, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(c.status)
				_, _ = io.WriteString(w, c.body)
			}))
			defer srv.Close()
			o := plainOpts()
			o.Client = client.New(srv.URL)
			m := newModel(o)
			m.sessionID = "ses_1"
			cmd := m.compactCommand("")
			m = update(t, m, cmd())
			if m.sessCost != c.cost || m.sessTokens != c.tokens || m.compacting {
				t.Fatalf("cost %v, tokens %d, compacting %v", m.sessCost, m.sessTokens, m.compacting)
			}
			if h := strings.Join(m.history, ""); c.status != 200 && !strings.Contains(h, "\x00err:") {
				t.Fatalf("history %q", h)
			}
		})
	}
}
