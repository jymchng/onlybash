package runtime_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jymchng/onlybash/internal/model"
)

// The last event of a turn that the provider refused has the HTTP status, for
// the api_error_status of -p.
func TestFailedTurnHasTheStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":{"message":"not for this key"}}`))
	}))
	defer srv.Close()
	p, err := model.NewFromConfig(model.ProviderConfig{Name: "refuses", Wire: model.WireAnthropic, BaseURL: srv.URL, Model: "m", KeyOptional: true})
	if err != nil {
		t.Fatal(err)
	}
	run := newTestRun(t)
	run.cfg.Provider = p
	if _, err := run.engine.Run(context.Background(), run.cfg); err == nil {
		t.Fatal("no error")
	}
	last := run.events[len(run.events)-1]
	if last.Type != "task.failed" || last.Data["status"] != 403 {
		t.Errorf("%s %v", last.Type, last.Data)
	}
}
