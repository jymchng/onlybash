package server

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/jymchng/onlybash/internal/api"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/model"
)

// What is asked outside a turn keeps to the limit too: the title, a goal
// check and /compact.
func TestEffortLimitOutsideATurn(t *testing.T) {
	for _, c := range []struct{ settings, side string }{
		{`"maxEffortLevel":"LOW"`, "low/low"},
		{`"maxEffortLevel":"max","modelSettings":{"fake-1":{"maxEffortLevel":"medium"},"small":{"maxEffortLevel":"medium"}}`, "medium/medium"},
		{`"maxEffortLevel":"high"`, "/high"},
		{`"theme":"dark"`, "/"},
	} {
		var mu sync.Mutex
		got := map[string]string{}
		w := newWakeHarness(t, func(_ context.Context, req model.Request) (*model.Response, error) {
			mu.Lock()
			defer mu.Unlock()
			level := req.Effort + "/" + req.EffortCap
			switch text := lastMessage(req); {
			case req.System == titleSystem:
				got["title"] = level
				return say("Login")
			case strings.Contains(req.System, "strict reviewer"):
				got["goal"] = level
				return say(`{"met":true,"reason":"yes"}`)
			case strings.Contains(text, "<summary>"):
				got["compact"] = level
				return say("<summary>short</summary>")
			}
			return say("ok")
		})
		writeSettings(t, config.Home(), `{`+c.settings+`}`)
		t.Setenv(envvar.TitleModel, "small")
		k := waitTask(t, w.srv, w.mustSubmit("", strings.Repeat("do it ", 200), map[string]string{InteractiveKey: "true", core.MetaTitle: "true"}))
		if _, err := w.srv.executor.CheckGoal(t.Context(), k.SessionID, "it works"); err != nil {
			t.Fatal(err)
		}
		if _, err := w.srv.executor.CompactSession(t.Context(), k.SessionID, &api.CompactRequest{}); err != nil {
			t.Fatal(err)
		}
		eventually(t, "the title", func() bool { mu.Lock(); defer mu.Unlock(); return got["title"] != "" })
		mu.Lock()
		for _, what := range []string{"title", "goal", "compact"} {
			if got[what] != c.side {
				t.Errorf("%s: %s is %q, want %q", c.settings, what, got[what], c.side)
			}
		}
		mu.Unlock()
	}
}
