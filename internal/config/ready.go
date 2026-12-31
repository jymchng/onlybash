package config

import (
	"fmt"
	"os"
	"strings"

	"github.com/jymchng/onlybash/internal/auth"
)

// chooseProvider picks the provider when neither the settings nor
// ONLYBASH_PROVIDER name one: anthropic when it has a key, else the only one
// `onlybash auth login` stored, else the only one whose key variable is set.
// With several there is no guess: c.withKey lists them. No key helper runs.
func (c *Config) chooseProvider() {
	if p := hostedByEnv(); p != "" {
		c.Provider, c.unchosen = p, false
		return
	}
	c.unchosen = true
	st := c.Settings()
	if os.Getenv("ONLYBASH_API_KEY") != "" || os.Getenv("ONLYBASH_BASE_URL") != "" || st.APIKeyHelper != "" {
		return // they describe the default provider
	}
	var stored, other []string
	for _, name := range st.ProviderNames() {
		_, ps, _ := st.LookupProvider(name)
		found := ps.APIKey != "" || ps.APIKeyHelper != ""
		for _, e := range ps.APIKeyEnv {
			found = found || os.Getenv(e) != ""
		}
		_, inStore, _ := c.Credentials().Get(name)
		if name == c.Provider && (found || inStore) {
			return
		}
		switch {
		case inStore:
			stored = append(stored, name)
		case found:
			other = append(other, name)
		}
	}
	if len(stored) == 0 {
		stored = other
	}
	if len(stored) == 1 {
		c.Provider = stored[0]
	} else {
		c.withKey = stored
	}
}

// NothingSetUp reports that no provider was chosen and none can be used.
func (c *Config) NothingSetUp() bool { return c.unchosen && !c.Configured(c.Provider) }

// NoSignIn reports that nobody signed in to any provider and none has a key: the
// first start asks how to. With several keys the question is which one counts.
func (c *Config) NoSignIn() bool { return c.NothingSetUp() && len(c.withKey) == 0 }

// KeyFound is a provider with a key: one that was stored, or the one of the
// environment variable Env.
type KeyFound struct{ Provider, Env string }

// WithKey lists the providers with a key when several have one and nothing
// says which counts.
func (c *Config) WithKey() []KeyFound {
	var out []KeyFound
	for _, name := range c.withKey {
		k := KeyFound{Provider: name}
		if _, stored, _ := c.Credentials().Get(name); !stored {
			_, ps, _ := c.LookupProvider(name)
			for _, e := range ps.APIKeyEnv {
				if os.Getenv(e) != "" {
					k.Env = e
					break
				}
			}
		}
		out = append(out, k)
	}
	return out
}

// ProviderProblem says what a provider lacks and the command that adds it, or
// "" when it can be used. Every place that reports it uses these words.
func (c *Config) ProviderProblem(name string) string {
	return c.ProviderProblemIn(name, asIs)
}

func asIs(text string) string { return text }

// ProviderProblemIn is ProviderProblem with each of its formats passed
// through say, which may translate them.
func (c *Config) ProviderProblemIn(name string, say func(string) string) string {
	key, ps, ok := c.LookupProvider(name)
	switch {
	case !ok:
		return fmt.Sprintf(say("There is no provider %s. To see them: onlybash config providers"), auth.Shown(name))
	case c.Configured(key):
		return ""
	case key == c.Provider && c.unchosen && len(c.withKey) > 0:
		return fmt.Sprintf(say("Several providers have a key (%s). Choose one: onlybash config set provider %s"), strings.Join(c.withKey, ", "), c.withKey[0])
	case key == c.Provider && c.unchosen:
		return say("No model provider is set up. Sign in with ChatGPT: onlybash auth login codex · or store an API key: onlybash auth login anthropic · or see all providers: onlybash config providers")
	case strings.EqualFold(ps.Auth, "chatgpt-oauth"):
		return say("ChatGPT is not signed in. Sign in: onlybash auth login codex")
	case ps.InCloud():
		_, needs := CloudNeeds(ps.Auth)
		return say(needs)
	case ps.BaseURL == "":
		return fmt.Sprintf(say("%[1]s has no address. Set it: onlybash config set providers.%[1]s.baseUrl URL"), key)
	}
	if len(ps.APIKeyEnv) > 0 {
		return fmt.Sprintf(say("%[1]s has no API key. Store one: onlybash auth login %[1]s · or set the variable %[2]s"), key, ps.APIKeyEnv[0])
	}
	return fmt.Sprintf(say("%[1]s has no API key. Store one: onlybash auth login %[1]s"), key)
}
