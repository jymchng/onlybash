package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/mcp"
	"github.com/jymchng/onlybash/internal/model"
)

// Card #408: hooks and env of --settings count in their conversation, with no
// approval, and in no other.
func TestSettingsHooksAndEnv(t *testing.T) {
	h := newHookHarness(t, repeatTurns(20, `echo "command $OB_FLAG_X"`))
	log := filepath.Join(t.TempDir(), "log")
	mine := func(more string) map[string]string {
		b, _ := json.Marshal(map[string]any{
			"env":   map[string]string{"OB_FLAG_X": "mine", "OB_FLAG_LOG": log},
			"hooks": json.RawMessage(`{"UserPromptSubmit":[{"hooks":[{"type":"command","command":"echo \"hook $OB_FLAG_X\" >> \"$OB_FLAG_LOG\""}]}]}`),
		})
		return map[string]string{flagKey: strings.TrimSuffix(string(b), "}") + more + "}"}
	}
	told := func(meta map[string]string) string {
		_ = os.Remove(log)
		h.run(h.project, meta)
		data, _ := os.ReadFile(log)
		reqs := h.fake.Requests()
		for _, m := range reqs[len(reqs)-1].Messages {
			if m.Role == model.RoleTool {
				var out struct{ Stdout string }
				_ = json.Unmarshal([]byte(m.Content), &out)
				data = append(data, out.Stdout...)
			}
		}
		return strings.Join(strings.Fields(string(data)), " ")
	}
	if got := told(mine("")); !strings.HasPrefix(got, "hook mine command mine") {
		t.Fatalf("got %q", got)
	}
	if got := told(nil); !strings.HasPrefix(got, "command") || strings.Contains(got, "mine") || strings.Contains(got, "hook") {
		t.Errorf("another conversation got %q", got)
	}
	for name, c := range map[string]struct {
		managed, user, more string
		runs                bool
	}{
		"managed disableAllHooks":       {managed: `{"disableAllHooks":true}`},
		"managed allowManagedHooksOnly": {managed: `{"allowManagedHooksOnly":true}`},
		"managed beats the flag":        {managed: `{"disableAllHooks":true}`, more: `,"disableAllHooks":false`},
		"user disableAllHooks":          {user: `{"disableAllHooks":true}`},
		"the flag beats the user":       {user: `{"disableAllHooks":true}`, more: `,"disableAllHooks":false`, runs: true},
	} {
		for path, body := range map[string]string{config.ManagedSettingsPath(): c.managed, config.SettingsPath(): c.user} {
			if body == "" {
				body = "{}"
			}
			h.write(path, body)
		}
		if got := told(mine(c.more)); strings.Contains(got, "hook") != c.runs || !strings.Contains(got, "command mine") {
			t.Errorf("%s: %q", name, got)
		}
	}
	h.write(config.ManagedSettingsPath(), "{}")
	h.write(config.SettingsPath(), "{}")
	bare := mine("")
	bare["bare"] = "true"
	if got := told(bare); strings.Contains(got, "hook") || !strings.Contains(got, "command mine") {
		t.Errorf("--bare: %q", got)
	}
}

func TestSettingsEnvOfMCPServers(t *testing.T) {
	in := []mcp.Entry{{Name: "a", Config: mcp.ServerConfig{Command: "srv", Args: []string{"${OB_FLAG_X}"}, Env: map[string]string{"KEEP": "own"}}}}
	out := withEnv(in, map[string]string{"OB_FLAG_X": "mine", "KEEP": "flag"})
	if c := out[0].Config; c.Env["OB_FLAG_X"] != "mine" || c.Env["KEEP"] != "own" || c.Args[0] != "mine" || in[0].Config.Hash() == c.Hash() || len(in[0].Config.Env) != 1 {
		t.Errorf("%+v from %+v", out, in)
	}
	in[0].Config.Args = []string{"${OB_FLAG_X}${OB_FLAG_GONE}"} // one that is not set stays, to be named
	if out := withEnv(in, map[string]string{"OB_FLAG_X": "mine"}); out[0].Config.Args[0] != "mine${OB_FLAG_GONE}" {
		t.Errorf("%+v", out)
	}
}

// The API takes hooks and env of --settings from a person only, for a turn
// and for a workflow.
func TestSettingsHooksAreAPersons(t *testing.T) {
	h := newHookHarness(t, texts(3))
	first := h.turn("", "one", nil)
	why := "it is not"
	h.srv.API.SetPersonCheck(func(*http.Request) string { return why })
	post := func(path, body string) (int, string) {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		h.srv.Handler().ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	settings, _ := json.Marshal(`{"env":{"A_B":"s3cret"},"hooks":{"Stop":[{"hooks":[{"type":"command","command":"true"}]}]}}`)
	for path, body := range map[string]string{
		"/v1/agents/" + first.AgentID + "/tasks":         `{"input":"x","metadata":{"settings":` + string(settings) + `}}`,
		"/v1/sessions/" + first.SessionID + "/workflows": `{"intent":"x","settings":{"settings":` + string(settings) + `}}`,
	} {
		if code, said := post(path, body); code != http.StatusUnprocessableEntity || !strings.Contains(said, "env and hooks") || strings.Contains(said, "s3cret") {
			t.Errorf("%s: %d %s", path, code, said)
		}
	}
	other := `{"input":"x","metadata":{"settings":"{\"webTools\":false}"}}`
	if code, said := post("/v1/agents/"+first.AgentID+"/tasks", other); code != http.StatusAccepted {
		t.Errorf("other keys: %d %s", code, said)
	}
	why = ""
}
