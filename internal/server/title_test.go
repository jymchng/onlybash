package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/store"
)

// A conversation gets a title after its first prompt: from the small Claude
// model of its own provider, or from the prompt's first words where nobody
// agreed to a request.
func TestConversationTitle(t *testing.T) {
	const prompt = "please repair the login button, it does nothing on phones"
	words := "please repair the login button, it"
	asked := map[string]string{InteractiveKey: "true", core.MetaTitle: "true"}
	for name, c := range map[string]struct {
		own, env, extra, reply string
		meta                   map[string]string
		fail                   bool
		want, by               string
	}{
		"a Claude model":          {own: "claude-opus-5-5", reply: "\"Login \x1b]0;x\abutton bug\"\n", want: "Login button bug", by: "claude-haiku-5-5"},
		"another model":           {own: "fake-1", reply: "x", want: words},
		"a model of the person's": {own: "fake-1", env: "small", reply: "Login", want: "Login", by: "small"},
		"no request":              {own: "claude-opus-5-5", env: "none", reply: "x", want: words},
		"not allowed":             {own: "claude-opus-5-5", extra: `,"availableModels":["claude-opus-5-5"]`, reply: "x", want: words},
		"it fails":                {own: "claude-opus-5-5", fail: true, want: words, by: "claude-haiku-5-5"},
		"it answers the prompt":   {own: "claude-opus-5-5", reply: "I cannot see the button. " + strings.Repeat("Tell me more. ", 9), want: words, by: "claude-haiku-5-5"},
		"nobody asked":            {own: "claude-opus-5-5", reply: "x", meta: interactive},
	} {
		t.Run(name, func(t *testing.T) {
			var mu sync.Mutex
			by, seen := "", ""
			w := newWakeHarness(t, func(_ context.Context, req model.Request) (*model.Response, error) {
				if req.System != titleSystem {
					return say("ok")
				}
				mu.Lock()
				by, seen = req.Model, req.Messages[0].Content
				mu.Unlock()
				if c.fail {
					return nil, errors.New("overloaded")
				}
				out, err := say(c.reply)
				out.Usage = model.Usage{InputTokens: 40, OutputTokens: 5}
				return out, err
			})
			t.Setenv(envvar.TitleModel, c.env)
			writeSettings(t, config.Home(), `{"provider":"fake","model":"`+c.own+`","providers":{"fake":{"api":"openai","auth":"none","baseUrl":"http://127.0.0.1:1/v1","discoverModels":false,"models":["fake-1","small","claude-opus-5-5","claude-haiku-4-5","claude-haiku-5-5"]}}`+c.extra+`}`)
			cfg, err := config.Load()
			if err != nil {
				t.Fatal(err)
			}
			cfg.Executor, cfg.DataDir, cfg.MachineID = "local", w.srv.Config.DataDir, w.srv.Config.MachineID
			w.srv.Config = cfg
			w.srv.providers = newProviderSet(w.srv)
			a := *w.agent
			a.Model = c.own
			if err := w.srv.Store.UpdateAgent(context.Background(), &a, a.Version); err != nil {
				t.Fatal(err)
			}
			if c.meta == nil {
				c.meta = asked
			}
			k := waitTask(t, w.srv, w.mustSubmit("", prompt, c.meta))
			get := func() *core.Session {
				s, err := w.srv.Store.GetSession(context.Background(), k.SessionID)
				if err != nil {
					t.Fatal(err)
				}
				return s
			}
			if c.want == "" {
				time.Sleep(50 * time.Millisecond)
				if s := get(); s.Title != "" || by != "" {
					t.Errorf("%q by %q", s.Title, by)
				}
				return
			}
			eventually(t, "the title", func() bool { return get().Title != "" })
			mu.Lock()
			defer mu.Unlock()
			if s := get(); s.Title != c.want || !s.TitleAuto || by != c.by || by != "" && !strings.Contains(seen, prompt) {
				t.Errorf("%q (auto %v) by %q, want %q by %q", s.Title, s.TitleAuto, by, c.want, c.by)
			}
			w.srv.ledger.flush()
			rows, err := w.srv.Store.(store.SpendingStore).ListSpending(context.Background(), "")
			if err != nil {
				t.Fatal(err)
			}
			if counted := slices.ContainsFunc(rows, func(s core.Spending) bool { return s.Model == c.by && s.InputTokens == 40 }); counted != (by != "" && !c.fail) {
				t.Errorf("counted: %v", rows)
			}
		})
	}
}

// A name that the person gave stays, also one that comes while the request
// runs, and it is no generated one any more.
func TestTitleYieldsToAName(t *testing.T) {
	var w *wakeHarness
	named := make(chan struct{})
	w = newWakeHarness(t, func(_ context.Context, req model.Request) (*model.Response, error) {
		if req.System == titleSystem {
			<-named
			return say("Generated")
		}
		return say("ok")
	})
	t.Setenv(envvar.TitleModel, "small")
	k := waitTask(t, w.srv, w.mustSubmit("", "hello", map[string]string{InteractiveKey: "true", core.MetaTitle: "true"}))
	rename := func(title string) *core.Session {
		rec := httptest.NewRecorder()
		w.h.ServeHTTP(rec, httptest.NewRequest("PATCH", "/v1/sessions/"+k.SessionID, strings.NewReader(`{"title":"`+title+`"}`)))
		s := new(core.Session)
		if err := json.Unmarshal(rec.Body.Bytes(), s); err != nil || rec.Code != 200 {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		return s
	}
	rename("mine")
	close(named)
	w.srv.budgetCommands.wg.Wait()
	if s, _ := w.srv.Store.GetSession(context.Background(), k.SessionID); s.Title != "mine" || s.TitleAuto {
		t.Errorf("%q, auto %v", s.Title, s.TitleAuto)
	}
	w.srv.executor.changeSession(context.Background(), k.SessionID, func(s *core.Session) { s.Title, s.TitleAuto = "Generated", true })
	if s := rename("again"); s.Title != "again" || s.TitleAuto {
		t.Errorf("renamed: %q, auto %v", s.Title, s.TitleAuto)
	}
}

// A conversation knows the branch its folder was on, also one that the turn
// changed to.
func TestConversationBranch(t *testing.T) {
	dir := t.TempDir()
	head := func(branch string) {
		if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, ".git", "HEAD"), []byte("ref: refs/heads/"+branch+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	head("main")
	during := ""
	var w *wakeHarness
	w = newWakeHarness(t, func(context.Context, model.Request) (*model.Response, error) {
		all, _ := w.srv.Store.ListSessions(context.Background(), store.SessionFilter{})
		during = all[0].Branch
		head("feature/login")
		return say("ok")
	})
	sid := w.session(map[string]string{InteractiveKey: "true", ProjectDirKey: dir})
	eventually(t, "the new branch", func() bool {
		s, _ := w.srv.Store.GetSession(context.Background(), sid)
		return s.Branch == "feature/login"
	})
	if during != "main" {
		t.Errorf("during the turn: %q", during)
	}
}
