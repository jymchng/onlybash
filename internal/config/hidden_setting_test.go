package config

import (
	"encoding/json"
	"strings"
	"testing"
)

// `config get` shows no secret, wherever in a value it stands.
func TestHiddenSetting(t *testing.T) {
	const providers = `{"gw":{"apiKey":"given-1","baseUrl":"https://me:given-2@gw.example/v1?key=given-3","headers":{"X-Gateway":"given-4","X-Key":"${GW_KEY}"},"apiKeyEnv":["GW_KEY"]}}`
	const servers = `{"db":{"command":"db","args":["--api-key","given-5","--level","info"],"env":{"DB_TOKEN":"given-6","LEVEL":"debug"},"headers":{"Authorization":"Bearer ${DB}"}}}`
	for key, c := range map[string]struct{ value, keeps string }{
		"providers":            {providers, `"X-Key":"${GW_KEY}"`},
		"providers.gw":         {`{"apiKey":"given-1"}`, `apiKey`},
		"providers.gw.headers": {`{"X-Gateway":"given-4"}`, `X-Gateway`},
		"mcpServers":           {servers, `"--level","info"`},
		"mcpServers.db.args":   {`["--api-key","given-5"]`, `--api-key`},
		"env":                  {`{"MY_TOKEN":"given-7","EDITOR":"vim"}`, `"vim"`},
		"env.MY_TOKEN":         {`"given-7"`, `*`},
		"remoteHosts":          {`{"box":{"url":"https://box:1","token":"given-8"}}`, `https://box:1`},
		"dbUrl":                {`"postgres://me:given-9@db/x"`, `@db/x`},
		"hooks.Stop":           {`[{"hooks":[{"type":"http","headers":{"Authorization":"given-10"}}]}]`, `http`},
		"model":                {`"opus"`, `opus`},
		"permissions.allow":    {`["Bash(git status)"]`, `Bash(git status)`},
	} {
		var v any
		if err := json.Unmarshal([]byte(c.value), &v); err != nil {
			t.Fatal(err)
		}
		var b strings.Builder
		enc := json.NewEncoder(&b)
		enc.SetEscapeHTML(false)
		_ = enc.Encode(HiddenSetting(key, v))
		if got := b.String(); strings.Contains(got, "given") || !strings.Contains(got, c.keeps) {
			t.Errorf("%s: %s", key, got)
		}
	}
}
