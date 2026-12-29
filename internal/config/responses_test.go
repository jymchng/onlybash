package config

import "testing"

// Another address than the provider's own is a gateway, which is asked for
// Chat Completions as before, unless the settings name the API.
func TestResponsesOnlyAtItsOwnAddress(t *testing.T) {
	for _, c := range []struct{ settings, env, want string }{
		{`{"provider":"openai"}`, "", "responses"},
		{`{"provider":"openai","providers":{"openai":{"baseUrl":"https://eu.api.openai.com/v1"}}}`, "", "responses"},
		{`{"provider":"openai","providers":{"openai":{"baseUrl":"https://gw.example/v1"}}}`, "", "openai"},
		{`{"provider":"openai","providers":{"openai":{"baseUrl":"https://gw.example/v1","api":"responses"}}}`, "", "responses"},
		{`{"provider":"openai","providers":{"openai":{"api":"openai"}}}`, "", "openai"},
		{`{"provider":"openai"}`, "http://127.0.0.1:9/v1", "openai"},
		{`{"provider":"xai"}`, "", "responses"},
	} {
		cloudHome(t, c.settings)
		t.Setenv("ONLYBASH_BASE_URL", c.env)
		pc, err := cloudConfig(t).ProviderConfigFor("", "m")
		if err != nil || string(pc.Wire) != c.want {
			t.Errorf("%s %s: %q %v", c.settings, c.env, pc.Wire, err)
		}
	}
}
