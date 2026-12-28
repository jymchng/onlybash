package config

import "testing"

// ANTHROPIC_DEFAULT_MODEL counts only when nothing else chose a model.
func TestAnthropicDefaultModel(t *testing.T) {
	for name, c := range map[string]struct{ saved, provider, env, fallback, want, api string }{
		"nothing chosen":  {fallback: "sonnet-x", want: "sonnet-x", api: "sonnet-x"},
		"a saved model":   {saved: "mine", fallback: "sonnet-x", want: "mine"},
		"the provider's":  {provider: "gw", fallback: "sonnet-x", api: "gw"},
		"ANTHROPIC_MODEL": {saved: "mine", env: "opus-x", fallback: "sonnet-x", want: "opus-x", api: "opus-x"},
		"no model by it":  {fallback: "opusplan"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("ANTHROPIC_MODEL", c.env)
			t.Setenv("ANTHROPIC_DEFAULT_MODEL", c.fallback)
			s := Settings{Provider: "anthropic", Model: c.saved, Providers: map[string]ProviderSettings{"anthropic": {API: "anthropic", Model: c.provider}}}
			s.applyEnvLayer()
			if s.Model != c.want || s.Providers["anthropic"].Model != c.api {
				t.Errorf("model %q, the provider's %q", s.Model, s.Providers["anthropic"].Model)
			}
		})
	}
}
