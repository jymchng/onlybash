package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

// The caller is looked for once for a connection, and again for the next one.
func TestOriginIsKeptForAConnection(t *testing.T) {
	var kept []*atomic.Pointer[string]
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		at, _ := r.Context().Value(connOrigin{}).(*atomic.Pointer[string])
		if at == nil {
			t.Error("a connection without a place for the answer")
			return
		}
		if len(kept) == 1 && kept[0] == at { // the second request
			mark := "kept"
			at.Store(&mark)
			if why := notAPerson(r); why != mark {
				t.Errorf("looked for again: %q", why)
			}
		} else {
			at.Store(nil)
			why := notAPerson(r)
			if got := at.Load(); why != fromUnknown && (got == nil || *got != why) {
				t.Errorf("the answer %q was not kept", why)
			}
		}
		kept = append(kept, at)
	}))
	srv.Config.ConnContext = rememberOrigin
	srv.Start()
	defer srv.Close()
	get := func() {
		req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, srv.URL, nil)
		res, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
	}
	get()
	get()
	srv.Client().CloseIdleConnections()
	get()
	if len(kept) != 3 || kept[0] != kept[1] || kept[1] == kept[2] {
		t.Fatalf("connections: %v", kept)
	}
}
