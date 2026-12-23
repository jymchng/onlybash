package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRecoverer(t *testing.T) {
	serve := func(v any) (code int, got any) {
		defer func() { got = recover() }()
		rec := httptest.NewRecorder()
		recoverer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic(v) })).ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
		return rec.Code, nil
	}
	if code, got := serve("boom"); code != http.StatusInternalServerError || got != nil {
		t.Errorf("status %d, panic %v", code, got)
	}
	if _, got := serve(http.ErrAbortHandler); got != http.ErrAbortHandler {
		t.Errorf("an aborted response: %v", got)
	}
}
