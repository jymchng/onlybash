package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// MAX_THINKING_TOKENS goes before alwaysThinkingEnabled, for one conversation.
func TestThinkingVariable(t *testing.T) {
	home := t.TempDir()
	t.Chdir(t.TempDir())
	t.Setenv("ONLYBASH_HOME", home)
	got := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/tasks"):
			var body struct{ Metadata map[string]string }
			_ = json.NewDecoder(r.Body).Decode(&body)
			got = body.Metadata["thinking"]
			fmt.Fprint(w, `{"task_id":"tsk_1"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/agents":
			fmt.Fprint(w, `{"agents":[]}`)
		default:
			fmt.Fprint(w, `{"id":"x_1","model":"gpt-5.6","provider":"openai"}`)
		}
	}))
	defer srv.Close()
	for _, c := range [][3]string{ // the setting, the variable, what is sent
		{`{}`, "", ""}, {`{}`, "0", "off"}, {`{}`, "8000", "on"}, {`{}`, "many", ""},
		{`{"alwaysThinkingEnabled":false}`, "", "off"}, {`{"alwaysThinkingEnabled":false}`, "8000", "on"},
	} {
		if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(c[0]), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("MAX_THINKING_TOKENS", c[1])
		got = "nothing"
		if code, out, errOut := run("--server", srv.URL, "--bg", "--json", "a task"); code != 0 || got != c[2] {
			t.Errorf("%v: sent %q (exit %d, %s %s)", c, got, code, out, errOut)
		}
	}
}
