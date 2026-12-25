package config

import (
	"os"
	"reflect"
	"strings"
	"sync"

	"github.com/jymchng/onlybash/internal/auth"
)

// Live is a server's Config with the provider settings as the files have
// them now, so that a provider added, changed or removed while the server
// runs counts from the next turn on (card #320). What a server needs to
// start (NeedsRestart) stays as it was.
type Live struct {
	start *Config

	mu     sync.Mutex
	cur    *Config
	choice string // what choose said last, when nobody named a provider
}

// NewLive follows the settings c was loaded from. A Config that was not
// loaded from files stays as it is.
func NewLive(c *Config) *Live {
	l := &Live{start: c, cur: c}
	if c != nil && c.settings != nil {
		l.choice = c.choose()
	}
	return l
}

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
	choice := l.cur.choose()
	if reflect.DeepEqual(st, l.cur.settings) && choice == l.choice {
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
	l.cur, l.choice = &next, next.choose()
	return l.cur, nil
}

// choose is what chooseProvider makes of the keys there are now, "" when a
// provider is named. No key helper runs.
func (c *Config) choose() string {
	if !c.unchosen {
		return ""
	}
	n := *c
	n.Provider, n.withKey = "anthropic", nil
	n.chooseProvider()
	return n.Provider + " " + strings.Join(n.withKey, " ")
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
	msg := "provider " + auth.Shown(name) + " is not defined in " + SettingsPath() + ". Define it there: onlybash config add-provider " + shownOr(name, "NAME") +
		" --api ... --base-url ... · or pick another with /model"
	if wd, err := os.Getwd(); err == nil && samePath(wd, Home()) {
		msg += " · the per-user daemon does not read the settings in a project's folder"
	}
	return msg
}

// shownOr is name for a command to copy, or other when it could be a key.
func shownOr(name, other string) string {
	if auth.Shown(name) == auth.Hidden {
		return other
	}
	return name
}
