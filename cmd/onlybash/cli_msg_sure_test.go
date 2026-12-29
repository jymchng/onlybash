package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/client"
)

// `onlybash msg box:demo` reported an error when only the answer was lost, and
// the script that sent it once more had the work done twice.
func TestMsgToAHostIsSentAgain(t *testing.T) {
	f, p := msgSureFor, msgPause
	msgSureFor, msgPause = 400*time.Millisecond, 10*time.Millisecond
	defer func() { msgSureFor, msgPause = f, p }()
	for name, c := range map[string]struct {
		running, once bool
		lost          int
		code, sent    int
		says          string
	}{
		"idle":                    {lost: 2, sent: 3, says: "message started"},
		"running":                 {running: true, once: true, lost: 2, sent: 3, says: "message queued"},
		"running, an older host":  {running: true, lost: 1, code: 1, sent: 1, says: "may have arrived"},
		"no answer all the while": {lost: 1 << 30, code: 1, says: "may have arrived"},
	} {
		t.Run(name, func(t *testing.T) {
			keys := map[string]bool{}
			sent := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				path := strings.TrimPrefix(r.URL.Path, "/v1/remote/hosts/box")
				answer := func(v any) { _ = json.NewEncoder(w).Encode(v) }
				state, able := "COMPLETED", []string{}
				if c.running {
					state = "RUNNING"
				}
				if c.once {
					able = append(able, "messages.once")
				}
				switch {
				case r.Method == http.MethodPost:
					var body struct{ ID string }
					_ = json.NewDecoder(r.Body).Decode(&body)
					keys[r.Header.Get("Idempotency-Key")+body.ID] = true
					if sent++; sent <= c.lost {
						w.WriteHeader(http.StatusBadGateway)
						answer(map[string]any{"error": map[string]string{"code": "remote_host", "message": "timed out"}})
						return
					}
					answer(map[string]string{"task_id": "tsk_2", "status": "queued"})
				case strings.HasSuffix(path, "/runtime/info"):
					answer(map[string]any{"capabilities": able})
				case strings.HasSuffix(path, "/tasks"):
					answer(map[string]any{"tasks": []any{map[string]string{"task_id": "tsk_1", "session_id": "ses_1", "state": state}}})
				case strings.HasSuffix(path, "/sessions"):
					answer(map[string]any{"sessions": []any{map[string]string{"session_id": "ses_1", "agent_id": "agt_1"}}})
				case strings.HasSuffix(path, "/agents"):
					answer(map[string]any{"agents": []any{}})
				default:
					answer(map[string]string{"session_id": "ses_1", "agent_id": "agt_1"})
				}
			}))
			defer srv.Close()
			var out, errs bytes.Buffer
			code := msgRemote(t.Context(), client.New(srv.URL).Rebase("/v1/remote/hosts/box"), "box", "ses_1", "script", "deploy", false, time.Second, false, &out, &errs)
			if code != c.code || c.sent != 0 && sent != c.sent || len(keys) != 1 || keys[""] {
				t.Errorf("code %d, sent %d times with the keys %v", code, sent, keys)
			}
			if said := out.String() + errs.String(); !strings.Contains(said, c.says) {
				t.Errorf("%s", said)
			}
		})
	}
}
