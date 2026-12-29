package config

import (
	"context"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/auth"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/shell"
)

// Provider resolution is data-driven: every provider, built-in or not, is a
// ProviderSettings entry in the merged settings (see settings.go). The
// ONLYBASH_PROVIDER/MODEL/API_KEY/BASE_URL variables override the active
// provider only.

// Settings returns the merged settings this config was loaded from.
//
//go:noinline
func (c *Config) Settings() *Settings {
	if c.settings == nil {
		return BuiltinSettings()
	}
	return c.settings
}

// SecretEnv names the variables the settings read a key or token from.
func (c *Config) SecretEnv() []string {
	var names []string
	for _, p := range c.Settings().Providers {
		names = append(names, p.APIKeyEnv...)
	}
	for _, h := range c.Settings().RemoteHosts {
		if h.TokenEnv != "" {
			names = append(names, h.TokenEnv)
		}
	}
	return names
}

// Credentials is the credential store, ~/.onlybash/auth.json.
func (c *Config) Credentials() *auth.Store { return auth.NewStore(Home()) }

// ProviderNames lists the visible providers.
func (c *Config) ProviderNames() []string { return c.Settings().ProviderNames() }

// LookupProvider resolves a name or alias to its key and definition.
func (c *Config) LookupProvider(name string) (string, ProviderSettings, bool) {
	return c.Settings().LookupProvider(name)
}

// resolveProvider fills the active provider's fields.
func (c *Config) resolveProvider() error {
	key, ps, ok := c.LookupProvider(c.Provider)
	if !ok {
		return errs.Errorf("provider %s is not defined; see `onlybash config providers`, or add it under \"providers\" in %s",
			auth.Shown(c.Provider), SettingsPath())
	}
	c.Provider = key
	c.Wire = ps.API
	c.AuthHeader = ps.AuthHeader
	c.Headers = ps.Headers
	c.BaseURL = pick("ONLYBASH_BASE_URL", "", "")
	c.baseFromEnv = c.BaseURL != ""
	if c.BaseURL == "" {
		c.BaseURL = ps.BaseURL
	} else {
		c.Wire = ps.apiAt(c.BaseURL)
	}
	c.Model = pick("ONLYBASH_MODEL", c.Settings().Model, ps.Model)
	if v := os.Getenv("ONLYBASH_API_KEY"); v != "" {
		c.APIKey, c.KeySource = v, "ONLYBASH_API_KEY"
	} else {
		c.APIKey, c.KeySource = c.resolveKey(key, ps)
	}
	return nil
}

const fromStore = "auth.json (onlybash auth login)"

// resolveKey finds a provider's key: settings apiKey, apiKeyHelper, the
// apiKeyEnv variables, then `onlybash auth login`. The source is returned
// for display; it never contains the key.
func (c *Config) resolveKey(key string, ps ProviderSettings) (string, string) {
	if ps.APIKey != "" {
		return ps.APIKey, "settings providers." + key + ".apiKey"
	}
	helper := ps.APIKeyHelper
	if helper == "" && key == c.Provider && !ps.InCloud() {
		helper = c.Settings().APIKeyHelper // Claude Code's top-level apiKeyHelper
	}
	if helper != "" {
		if v, err := runKeyHelper(helper); err == nil && v != "" {
			return v, "apiKeyHelper"
		}
	}
	for _, e := range ps.APIKeyEnv {
		if v := os.Getenv(e); v != "" {
			return v, "$" + e
		}
	}
	if v := c.Credentials().APIKey(key); v != "" {
		return v, fromStore
	}
	return "", ""
}

// currentKey is the active provider's key. A daemon loads its Config once; a
// key that `onlybash auth login` stored later counts at once.
func (c *Config) currentKey() (key, source string) {
	if c.APIKey == "" || c.KeySource == fromStore {
		if v := c.Credentials().APIKey(c.Provider); v != "" {
			return v, fromStore
		}
	}
	return c.APIKey, c.KeySource
}

// KeyRequired reports whether the active provider needs an API key.
func (c *Config) KeyRequired() bool {
	_, ps, ok := c.LookupProvider(c.Provider)
	return ok && ps.KeyRequired()
}

// ProviderConfig is the model-layer configuration for the active provider.
func (c *Config) ProviderConfig() model.ProviderConfig {
	_, ps, _ := c.LookupProvider(c.Provider)
	key, source := c.currentKey()
	pc := model.ProviderConfig{
		Name:         c.Provider,
		Wire:         model.Wire(c.Wire),
		Model:        c.Model,
		APIKey:       key,
		KeySource:    source,
		BaseURL:      c.BaseURL,
		ExactBaseURL: !c.baseFromEnv,
		AuthHeader:   c.AuthHeader,
		Headers:      c.Headers,
		PromptCache:  cacheStyle(ps.PromptCache),
		Reasoning:    reasoningConfig(ps.Reasoning),
		KeyOptional:  !ps.KeyRequired(),
		Cloud:        c.cloud(ps, c.BaseURL),
		HTTPClient:   c.headersClient(),
	}
	if strings.EqualFold(ps.Auth, "chatgpt-oauth") {
		pc.TokenSource = c.Credentials().TokenSource()
	}
	return pc
}

// ProviderConfigFor resolves any provider by name or alias. modelID may be
// empty for the provider's default. The ONLYBASH_* overrides apply only to
// the active provider.
func (c *Config) ProviderConfigFor(name, modelID string) (model.ProviderConfig, error) {
	key, ps, ok := c.LookupProvider(name)
	if strings.TrimSpace(name) == "" || (ok && key == c.Provider) {
		pc := c.ProviderConfig()
		if modelID != "" {
			pc.Model = modelID
		}
		return pc, nil
	}
	if !ok {
		return model.ProviderConfig{}, errs.Errorf("provider %s is not defined", auth.Shown(name))
	}
	apiKey, source := c.resolveKey(key, ps)
	pc := model.ProviderConfig{
		Name:         key,
		Wire:         model.Wire(ps.API),
		Model:        firstNonEmpty(modelID, ps.Model),
		APIKey:       apiKey,
		KeySource:    source,
		BaseURL:      ps.BaseURL,
		ExactBaseURL: true,
		AuthHeader:   ps.AuthHeader,
		Headers:      ps.Headers,
		PromptCache:  cacheStyle(ps.PromptCache),
		Reasoning:    reasoningConfig(ps.Reasoning),
		KeyOptional:  !ps.KeyRequired(),
		Cloud:        c.cloud(ps, ps.BaseURL),
	}
	if key == c.Provider {
		pc.HTTPClient = c.headersClient()
	}
	if strings.EqualFold(ps.Auth, "chatgpt-oauth") {
		pc.TokenSource = c.Credentials().TokenSource()
	}
	return pc, nil
}

// Configured reports whether a provider has what it needs to run: a key,
// a ChatGPT sign-in, or nothing at all for local servers.
func (c *Config) Configured(name string) bool {
	key, ps, ok := c.LookupProvider(name)
	if !ok {
		return false
	}
	if strings.EqualFold(ps.Auth, "chatgpt-oauth") {
		_, signedIn, _ := c.Credentials().Get(key)
		return signedIn
	}
	if ps.InCloud() {
		return c.cloudReady(key, ps)
	}
	if ps.BaseURL == "" && !(key == c.Provider && c.BaseURL != "") && ps.API != "fake" {
		return false
	}
	if !ps.KeyRequired() {
		return true
	}
	if key == c.Provider {
		v, _ := c.currentKey()
		return v != ""
	}
	k, _ := c.resolveKey(key, ps)
	return k != ""
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}

// apiKeyHelper results are cached briefly, as Claude Code does, so a slow
// helper (a vault CLI) is not run for every request.
var (
	helperMu    sync.Mutex
	helperCache = map[string]helperResult{}
)

type helperResult struct {
	key string
	at  time.Time
}

const helperTTL = 5 * time.Minute

func runKeyHelper(command string) (string, error) {
	helperMu.Lock()
	defer helperMu.Unlock()
	ttl := helperTTL
	if d, ok := envvar.Millis("ONLYBASH_API_KEY_HELPER_TTL_MS"); ok {
		ttl = d // Claude Code's CLAUDE_CODE_API_KEY_HELPER_TTL_MS
	}
	if r, ok := helperCache[command]; ok && time.Since(r.at) < ttl {
		return r.key, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	out, err := shell.Native(ctx, command).Output()
	if err != nil {
		return "", errs.Errorf("apiKeyHelper: %w", err)
	}
	key := strings.TrimSpace(string(out))
	helperCache[command] = helperResult{key: key, at: time.Now()}
	return key, nil
}

// cacheStyle reads a provider's promptCache setting; an unknown value falls
// back to automatic.
func cacheStyle(s string) model.CacheStyle {
	st, err := model.ParseCacheStyle(s)
	if err != nil {
		return model.CacheAuto
	}
	return st
}

// reasoningConfig reads a provider's reasoning setting; an unknown replay
// style falls back to none.
func reasoningConfig(r *ReasoningSettings) model.ReasoningConfig {
	if r == nil {
		return model.ReasoningConfig{}
	}
	style := model.ReplayStyle("") // the provider's own
	if r.Replay != "" {
		style, _ = model.ParseReplayStyle(r.Replay)
	}
	return model.ReasoningConfig{Replay: style, Efforts: r.Efforts, Off: r.Off}
}

// RunKeyHelper runs a credential helper command (apiKeyHelper, a remote
// host's tokenHelper) and returns its trimmed output, cached for
// ONLYBASH_API_KEY_HELPER_TTL_MS (default 5 minutes).
func RunKeyHelper(command string) (string, error) { return runKeyHelper(command) }
