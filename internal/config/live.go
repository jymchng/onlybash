package config

import (
	"os"
	"reflect"
	"strings"
	"sync"
)

// Live is a server's Config with the provider settings as the files have
// them now, so that a provider added, changed or removed while the server
// runs counts from the next turn on (card #320). What a server needs to
// start (NeedsRestart) stays as it was.
type Live struct {
	start *Config

	mu  sync.Mutex
	cur *Config
}

// NewLive follows the settings c was loaded from. A Config that was not
// loaded from files stays as it is.
func NewLive(c *Config) *Live { return &Live{start: c, cur: c} }

// Config is the configuration in effect; the caller must not change it. It
// reads the settings files. When one cannot be read, the error says which,
// and the last good settings go on.
func (l *Live) Config() (*Config, error) {
	if l.start == nil || l.start.settings == nil {
		return l.start, nil
	}
	st, err := LoadSettings()
	l.mu.Lock()
	defer l.mu.Unlock()
	if err != nil {
		return l.cur, err
	}
	if reflect.DeepEqual(st, l.cur.settings) && !l.choosesAnother() {
		return l.cur, nil
	}
	next := *l.start
	next.settings, next.unchosen, next.withKey = st, false, nil
	next.Provider = strings.ToLower(pick("ONLYBASH_PROVIDER", st.Provider, "anthropic"))
	next.Model, next.APIKey, next.KeySource, next.BaseURL, next.baseFromEnv = "", "", "", "", false
	next.Wire, next.AuthHeader, next.Headers = "", "", nil
	if pick("ONLYBASH_PROVIDER", st.Provider, "") == "" {
		next.chooseProvider()
	}
	// An undefined provider is the turn's error, not this one's: another
	// one may be asked for.
	_ = next.resolveProvider()
	l.cur = &next
	return l.cur, nil
}

// choosesAnother reports that nobody named a provider and the keys stored
// since then make it another one (chooseProvider).
func (l *Live) choosesAnother() bool {
	if !l.cur.unchosen {
		return false
	}
	c := *l.cur
	c.Provider, c.withKey = "anthropic", nil
	c.chooseProvider()
	return c.Provider != l.cur.Provider || len(c.withKey) != len(l.cur.withKey)
}

// restartKeys are the settings a running daemon has read once, at its start.
var restartKeys = map[string]bool{
	"env": true, "dataDir": true, "transport": true, "natsUrl": true, "dbUrl": true,
	"executor": true, "sandboxImage": true, "sandboxNetwork": true, "logLevel": true, "logFormat": true,
	"daemonIdleMinutes": true, "agentRetentionDays": true, "goalFlow": true,
}

// NeedsRestart reports whether a running daemon takes a change of the
// setting key ("env.NAME" counts as "env") over only when it starts again.
func NeedsRestart(key string) bool {
	parts := splitKey(key)
	return len(parts) > 0 && restartKeys[parts[0]]
}

// NotDefined says that a server knows no provider of that name, and where it
// looks for one.
func NotDefined(name string) string {
	msg := "provider \"" + name + "\" is not defined in " + SettingsPath() + ". Define it there: onlybash config add-provider " + name +
		" --api ... --base-url ... · or pick another with /model"
	if wd, err := os.Getwd(); err == nil && samePath(wd, Home()) {
		msg += " · the per-user daemon does not read the settings in a project's folder"
	}
	return msg
}
