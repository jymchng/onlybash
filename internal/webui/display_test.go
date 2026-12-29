//go:build linux

package webui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/test/chrome"
)

// Card #512: the page shows what a MessageDisplay hook made of an answer, also
// nothing, and the text where no hook changed it.
func TestShowsWhatAHookMadeOfAnAnswer(t *testing.T) {
	s, page := newStandIn(), Handler()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/web/") || strings.HasPrefix(r.URL.Path, "/v1/") {
			s.serve(w, r)
			return
		}
		page.ServeHTTP(w, r)
	}))
	t.Cleanup(func() { srv.CloseClientConnections(); srv.Close() })
	p := chrome.Start(t).Phone()
	p.Go(srv.URL + "/#code=standin-code")
	p.Sees(first)
	chrome.Eval[any](p, `(document.querySelector('a.row[href="#/c/ses_retry"]').click(), null)`)
	p.Sees("The client gives up")
	s.mu.Lock()
	for _, d := range []obj{{"text": "Token tok-1.\n", "display": "Token hidden.\n"}, {"text": "Left out.\n", "display": ""}, {"text": "As it is."}} {
		d["turn"] = 2
		s.say("ses_retry", "model.delta", d)
	}
	s.mu.Unlock()
	p.Sees("As it is.")
	p.Sees("Token hidden.")
	p.Gone("tok-1")
	p.Gone("Left out.")
}
