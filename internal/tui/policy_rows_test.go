package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/client"
)

// Card #464, issue #48: /status says what happens when a model fails.
func TestStatusShowsThePolicy(t *testing.T) {
	for _, c := range []struct {
		name, settings, flag string
		remote               bool
		retries              *client.Retries
		want, not            []string
	}{
		{name: "nothing set", settings: `{}`, retries: &client.Retries{Requests: 9, Streams: 4, MaxWaitMS: 300000},
			want: []string{"Retries: 9 of a refused request, 4 of a broken answer · at most 5m 0s of waiting", "Fallback models: none · setting fallbackModel", "Budget: none · setting defaultSessionBudgetUsd"}},
		{name: "set", settings: `{"model":"m","fallbackModel":["b","default","b","c","d"],"defaultSessionBudgetUsd":2.5}`, retries: &client.Retries{},
			want: []string{"Retries: none", "Fallback models: b, then m, then c · setting fallbackModel", "Budget: $2.50 for each conversation"}},
		{name: "the flag, an older server", settings: `{"fallbackModel":["b"]}`, flag: "x, y",
			want: []string{"Fallback models: x, then y · --fallback-model"}, not: []string{"Retries"}},
		{name: "another machine", settings: `{"fallbackModel":["b"]}`, remote: true, retries: &client.Retries{Requests: 1},
			want: []string{"Retries: 1 of"}, not: []string{"Fallback models", "Budget"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("ONLYBASH_HOME", home)
			if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(c.settings), 0o600); err != nil {
				t.Fatal(err)
			}
			m := newModel(plainOpts())
			m.width, m.height = 100, 60
			m.opts.FallbackModel, m.opts.RemoteServer = c.flag, c.remote
			m.openInfo("Status")
			m = update(t, m, retriesMsg{c.retries})
			got := strings.Join(strings.Fields(stripANSI(strings.Join(m.statusTab(), "\n"))), " ")
			for _, want := range c.want {
				if !strings.Contains(got, want) {
					t.Errorf("no %q in:\n%s", want, got)
				}
			}
			for _, not := range c.not {
				if strings.Contains(got, not) {
					t.Errorf("%q in:\n%s", not, got)
				}
			}
		})
	}
}
