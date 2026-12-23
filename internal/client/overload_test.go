package client

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// Card #290: a busy server is asked again; any other refusal is not.
func TestOverloadedServerIsAskedAgain(t *testing.T) {
	t.Parallel()
	var asked atomic.Int64
	code := "overloaded"
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if n := asked.Add(1); n < 3 || code != "overloaded" {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = io.WriteString(w, `{"error":{"code":"`+code+`","message":"busy","retry_after_ms":1}}`)
			return
		}
		if !strings.Contains(string(body), "hello") {
			t.Errorf("sent again without its body: %q", body)
		}
		_, _ = io.WriteString(w, `{"task_id":"tsk_1"}`)
	}))
	defer ts.Close()
	c := New(ts.URL)
	for _, key := range []string{"", "idem"} {
		asked.Store(0)
		ref, err := c.SubmitTask(context.Background(), "agt_1", TaskSubmit{Input: "hello"}, key)
		if err != nil || ref.TaskID != "tsk_1" || asked.Load() != 3 {
			t.Errorf("key %q: %v, %v after %d requests", key, ref, err, asked.Load())
		}
	}
	code = "other"
	asked.Store(0)
	if _, err := c.GetTask(context.Background(), "tsk_1"); err == nil || !strings.Contains(err.Error(), "busy") || asked.Load() != 1 {
		t.Errorf("another refusal: %v after %d requests", err, asked.Load())
	}
}
