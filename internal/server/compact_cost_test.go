package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/model"
)

// A /compact that fails after the model replied reports what the reply used
// and cost; one that never got a reply reports nothing.
func TestFailedCompactReportsCost(t *testing.T) {
	usage := model.Usage{InputTokens: 1_000_000, OutputTokens: 500_000}
	for _, c := range []struct {
		name, prices string
		turn         model.FakeTurn
		status       int
		message      string
		usage        string
	}{
		{"empty summary", `{"fake-1":{"input":2,"output":4}}`, model.FakeTurn{Text: "<summary></summary>", Usage: usage},
			http.StatusInternalServerError, "compact: the model returned an empty summary", `{"cost_usd":4,"tokens":1500000}`},
		{"not smaller", `{"fake-1":{"input":2,"output":4}}`, model.FakeTurn{Text: "<summary>" + strings.Repeat("long ", 2000) + "</summary>", Usage: usage},
			http.StatusConflict, "compact: the summary is not smaller than the conversation", `{"cost_usd":4,"tokens":1500000}`},
		{"no price", `{}`, model.FakeTurn{Text: "<summary></summary>", Usage: usage},
			http.StatusInternalServerError, "compact: the model returned an empty summary", `{"tokens":1500000}`},
		{"no reply", `{"fake-1":{"input":2,"output":4}}`, model.FakeTurn{Err: context.DeadlineExceeded},
			http.StatusInternalServerError, "compact: fake turn 1: context deadline exceeded", `null`},
	} {
		t.Run(c.name, func(t *testing.T) {
			srv, exec := executorHarness(t, []model.FakeTurn{{Text: "all done"}, c.turn})
			home := t.TempDir()
			t.Setenv("ONLYBASH_HOME", home)
			if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(`{"modelPricing":`+c.prices+`}`), 0o600); err != nil {
				t.Fatal(err)
			}
			cfg, err := config.Load()
			if err != nil {
				t.Fatal(err)
			}
			cfg.Provider, cfg.Model, cfg.Executor, cfg.DataDir = "fake", "fake-1", "local", srv.Config.DataDir
			srv.Config = cfg
			srv.providers = newProviderSet(srv)
			_, task := seedAgentAndTask(t, srv, strings.Repeat("do it ", 200))
			if err := exec.Run(context.Background(), task.ID); err != nil {
				t.Fatal(err)
			}
			sid := waitTask(t, srv, task.ID).SessionID
			rec := httptest.NewRecorder()
			srv.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/sessions/"+sid+"/compact", nil))
			var body struct {
				Error struct {
					Message string `json:"message"`
					Usage   any    `json:"usage"`
				} `json:"error"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			got, _ := json.Marshal(body.Error.Usage)
			if rec.Code != c.status || body.Error.Message != c.message || string(got) != c.usage {
				t.Fatalf("%d %s", rec.Code, rec.Body)
			}
		})
	}
}
