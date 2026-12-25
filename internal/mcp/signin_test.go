package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// A server that refuses calls until its token is "new".
func TestSignInDuringACall(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		auth        string
		alone, no   bool // nobody at a terminal; the person says no
		never       bool // the server refuses the new token too
		calls       int
		atOnce      bool
		asked, fine int32
	}{
		"yes":                 {auth: "oauth", calls: 2, asked: 1, fine: 2},
		"no":                  {auth: "oauth", no: true, calls: 3, asked: 1},
		"refuses for ever":    {auth: "oauth", never: true, calls: 3, asked: 1},
		"at once":             {auth: "oauth", atOnce: true, calls: 4, asked: 1, fine: 4},
		"nobody there":        {auth: "oauth", alone: true, calls: 1},
		"a server without it": {calls: 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req struct {
					ID, Params json.RawMessage
					Method     string
				}
				_ = json.NewDecoder(r.Body).Decode(&req)
				if req.Method == "tools/call" && (c.never || r.Header.Get("Authorization") != "Bearer new") {
					w.WriteHeader(http.StatusUnauthorized)
					return
				}
				if len(req.ID) == 0 {
					w.WriteHeader(http.StatusAccepted)
					return
				}
				res, _ := handle(req.Method, req.Params)
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": res})
			}))
			defer srv.Close()
			home := t.TempDir()
			store := newAuthStore(home)
			if err := store.put("s", OAuthToken{AccessToken: "old"}); err != nil {
				t.Fatal(err)
			}
			m := &Manager{Home: home, Timeout: 20 * time.Second}
			defer m.Close()
			tools, st := m.Tools(t.Context(), []Entry{{Name: "s", Config: ServerConfig{URL: srv.URL, Auth: c.auth}}}, "")
			if len(tools) == 0 {
				t.Fatalf("%+v", st)
			}
			var asked, fine atomic.Int32
			ctx := WithAsker(t.Context(), func(_ context.Context, f *Form) (map[string]any, bool) {
				if f.SignIn != srv.URL {
					t.Errorf("the question names %q", f.SignIn)
				}
				f.Asked = true
				asked.Add(1)
				if !c.no {
					time.Sleep(10 * time.Millisecond)
					if err := store.put("s", OAuthToken{AccessToken: "new"}); err != nil {
						t.Error(err)
					}
				}
				return nil, !c.no
			})
			if !c.alone {
				ctx = WithSignIn(ctx)
			}
			var wg sync.WaitGroup
			for range c.calls {
				call := func() {
					if _, err := tools[0].Call(ctx, json.RawMessage(`{}`)); err == nil {
						fine.Add(1)
					}
				}
				if c.atOnce {
					wg.Go(call)
				} else {
					call()
				}
			}
			wg.Wait()
			if asked.Load() != c.asked || fine.Load() != c.fine {
				t.Errorf("asked %d times, %d calls went well", asked.Load(), fine.Load())
			}
		})
	}
}
