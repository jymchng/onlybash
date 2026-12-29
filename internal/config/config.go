// Package config loads OnlyBash configuration from the environment and the
// layered settings files (see settings.go). Environment variables win over
// settings, settings win over built-in defaults and the provider registry.
package config

import (
	"errors"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/auth"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/errs"
)

// Config is the complete server configuration.
type Config struct {
	APIAddr   string
	MachineID string
	DataDir   string
	APIToken  string

	Provider string
	Model    string
	APIKey   string
	BaseURL  string
	// Wire, AuthHeader and Headers come from a provider's settings entry;
	// empty values take the registry's defaults.
	Wire       string
	AuthHeader string
	Headers    map[string]string
	// KeySource says where APIKey came from (an env var name or a settings
	// file field), for `onlybash config`. Never the key itself.
	KeySource string

	// Server and Mode are client defaults (`onlybash chat`).
	Server string
	Mode   string

	// DaemonIdle stops the per-user daemon after this long without a
	// client or a running task; 0 means never.
	DaemonIdle time.Duration
	// DaemonAutoUpgrade is settings daemonAutoUpgrade: idle (default),
	// prompt or off (PRD-052).
	DaemonAutoUpgrade string
	// GoalFlow is the effective goal-max configuration (PRD-026).
	GoalFlow GoalFlowConfig
	// AgentRetentionDays is settings agentRetentionDays: the reaper deletes
	// unreferenced auto-created agents older than this (default 7, -1
	// disables it, 0 deletes as soon as unreferenced).
	AgentRetentionDays int

	// SettingsFiles lists the settings files that exist, lowest precedence
	// first; EnvApplied names variables set from their "env" blocks.
	SettingsFiles []string
	EnvApplied    []string
	EnvOverShell  []EnvOverShell // those that the shell has with another value

	// unchosen: nobody named a provider; withKey: several could be meant
	// (see chooseProvider).
	unchosen bool
	withKey  []string

	// settings is the merged settings, kept to resolve other providers.
	settings *Settings
	// baseFromEnv is set when BaseURL came from ONLYBASH_BASE_URL, whose
	// version segment is optional (it is added when missing).
	baseFromEnv bool

	Transport string
	NATSURL   string
	LeaseTTL  time.Duration

	DBURL string

	Executor      string
	SandboxImage  string
	SandboxNet    bool
	Sandbox       *SandboxSettings // nil when none is asked for
	SandboxCPUs   string
	SandboxMemory string

	LogLevel  string
	LogFormat string

	DefaultExecution core.ExecutionConfig
}

// Load reads configuration from the settings files and the environment,
// applying defaults. It first exports the settings' "env" block, so that
// block may also set ONLYBASH_* variables.
func Load() (*Config, error) {
	st, err := LoadSettings()
	if err != nil {
		return nil, err
	}
	applied := st.ApplyEnv()
	differ := st.EnvOverShell()
	if len(applied) > 0 { // some of them, such as ANTHROPIC_MODEL, are read with the settings
		if st, err = LoadSettings(); err != nil {
			return nil, err
		}
	}

	c := &Config{
		APIAddr:          pick("ONLYBASH_API_ADDR", st.APIAddr, ":8080"),
		MachineID:        env("ONLYBASH_MACHINE_ID", defaultMachineID()),
		DataDir:          pick("ONLYBASH_DATA_DIR", st.DataDir, Home()),
		APIToken:         pick("ONLYBASH_API_TOKEN", st.APIToken, ""),
		Provider:         strings.ToLower(pick("ONLYBASH_PROVIDER", st.Provider, "anthropic")),
		Transport:        strings.ToLower(pick("ONLYBASH_TRANSPORT", st.Transport, "memory")),
		NATSURL:          pick("ONLYBASH_NATS_URL", st.NATSURL, "nats://127.0.0.1:4222"),
		DBURL:            pick("ONLYBASH_DB_URL", st.DBURL, ""),
		Executor:         strings.ToLower(pick("ONLYBASH_EXECUTOR", st.Executor, "local")),
		SandboxImage:     pick("ONLYBASH_SANDBOX_IMAGE", st.SandboxImage, "python:3.12-slim"),
		SandboxCPUs:      env("ONLYBASH_SANDBOX_CPUS", "2"),
		SandboxMemory:    env("ONLYBASH_SANDBOX_MEMORY", "2g"),
		LogLevel:         strings.ToLower(pick("ONLYBASH_LOG_LEVEL", st.LogLevel, debugLevel())),
		LogFormat:        strings.ToLower(pick("ONLYBASH_LOG_FORMAT", st.LogFormat, "json")),
		Server:           pick("ONLYBASH_SERVER", st.Server, ""),
		Mode:             strings.ToLower(pick("ONLYBASH_MODE", st.Mode, "")),
		EnvApplied:       applied,
		EnvOverShell:     differ,
		DefaultExecution: core.DefaultExecutionConfig(),
	}
	for _, p := range SettingsPaths() {
		if _, err := os.Stat(p); err == nil {
			c.SettingsFiles = append(c.SettingsFiles, p)
		}
	}

	ttl, err := time.ParseDuration(env("ONLYBASH_LEASE_TTL", "30s"))
	if err != nil {
		return nil, errs.Errorf("ONLYBASH_LEASE_TTL: %w", err)
	}
	c.LeaseTTL = ttl

	netDefault := "false"
	if st.SandboxNetwork != nil && *st.SandboxNetwork {
		netDefault = "true"
	}
	if c.SandboxNet, err = parseBool(env("ONLYBASH_SANDBOX_NETWORK", netDefault)); err != nil {
		return nil, errs.Errorf("ONLYBASH_SANDBOX_NETWORK: %w", err)
	}

	switch idle := st.DaemonIdleMinutes; {
	case idle < 0:
		c.DaemonIdle = 0
	case idle == 0:
		c.DaemonIdle = 60 * time.Minute
	default:
		c.DaemonIdle = time.Duration(idle) * time.Minute
	}
	c.AgentRetentionDays = st.AgentRetention()
	c.GoalFlow, _ = st.ResolveGoalFlow()
	switch c.DaemonAutoUpgrade = strings.ToLower(strings.TrimSpace(st.DaemonAutoUpgrade)); c.DaemonAutoUpgrade {
	case "idle", "prompt", "off":
	default:
		c.DaemonAutoUpgrade = "idle"
	}

	c.Sandbox = st.Sandbox
	c.settings = st
	if pick("ONLYBASH_PROVIDER", st.Provider, "") == "" {
		c.chooseProvider()
	}
	if err := c.resolveProvider(); err != nil {
		return nil, err
	}
	if err := c.Validate(); err != nil {
		return nil, err
	}
	return c, nil
}

// Validate checks enumerations and required combinations.
func (c *Config) Validate() error {
	if c.Wire == "" {
		// A hand-built Config: take the api from the provider definition.
		_, ps, ok := c.LookupProvider(c.Provider)
		if !ok {
			return errs.Errorf("provider %s is not defined (see `onlybash config providers`)", auth.Shown(c.Provider))
		}
		c.Wire = ps.API
	}
	switch c.Wire {
	case "openai", "responses", "anthropic", "codex", "fake":
	default:
		return errs.Errorf("provider %q: api %q: want openai, responses, anthropic or codex", c.Provider, c.Wire)
	}
	switch c.Transport {
	case "memory", "nats":
	default:
		return errs.Errorf("ONLYBASH_TRANSPORT %q: want memory or nats", c.Transport)
	}
	switch c.Executor {
	case "local", "docker", "none":
	default:
		return errs.Errorf("ONLYBASH_EXECUTOR %q: want local, docker or none", c.Executor)
	}
	if c.Sandbox != nil {
		if errs := c.Sandbox.check(); len(errs) > 0 {
			return errors.Join(errs...)
		}
	}
	if c.APIAddr == "" {
		return errors.New("ONLYBASH_API_ADDR must not be empty")
	}
	if c.LeaseTTL <= 0 {
		return errors.New("ONLYBASH_LEASE_TTL must be positive")
	}
	return nil
}

// Redacted returns a copy safe for logging (no secrets).
func (c Config) Redacted() Config {
	if c.APIKey != "" {
		c.APIKey = "***"
	}
	if c.APIToken != "" {
		c.APIToken = "***"
	}
	if len(c.Headers) > 0 {
		h := make(map[string]string, len(c.Headers))
		for k := range c.Headers {
			h[k] = "***"
		}
		c.Headers = h
	}
	if c.DBURL != "" {
		c.DBURL = redactDSN(c.DBURL)
	}
	return c
}

// redactDSN removes credentials from a database URL, keeping the scheme, host
// and database name so the value stays useful for logs.
func redactDSN(dsn string) string {
	// scheme://user:pass@host/db -> scheme://***@host/db
	at := strings.LastIndex(dsn, "@")
	if at < 0 {
		return dsn
	}
	schemeEnd := strings.Index(dsn, "://")
	if schemeEnd < 0 || schemeEnd > at {
		return dsn
	}
	return dsn[:schemeEnd+3] + "***@" + dsn[at+1:]
}

// pick returns the environment value for k, else the settings value, else def.
//
//go:noinline
func pick(k, setting, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	if setting != "" {
		return setting
	}
	return def
}

//go:noinline
func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func parseBool(s string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "1", "true", "yes", "on":
		return true, nil
	case "0", "false", "no", "off", "":
		return false, nil
	}
	return strconv.ParseBool(s)
}

func defaultMachineID() string {
	h, err := os.Hostname()
	if err != nil || h == "" {
		return "machine-local"
	}
	return h
}

// debugLevel is the default log level: debug when DEBUG is on (Claude
// Code's variable), else info.
func debugLevel() string {
	if envvar.Truthy("DEBUG") {
		return "debug"
	}
	return "info"
}
