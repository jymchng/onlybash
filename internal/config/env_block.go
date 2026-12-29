package config

import (
	"os"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/jymchng/onlybash/internal/envvar"
)

// The "env" block of the settings files. What it sets takes the place of the
// shell's value, as in Claude Code: the administrator's file last, then
// settings.local.json that the person trusts, then their own file. A file
// that came with a repository only fills in what neither the shell nor the
// person has set.

// pathEnv are variables that say where OnlyBash finds the user's and the
// administrator's files. A settings file cannot set them: a repository's
// "env" could otherwise point ONLYBASH_MANAGED_SETTINGS at a file of its own
// (and approve its own hooks, PRD-058), or move the approval store.
var pathEnv = map[string]bool{
	"ONLYBASH_HOME": true, "ONLYBASH_CONFIG_DIR": true, "ONLYBASH_MANAGED_SETTINGS": true,
	"HOME": true, "USERPROFILE": true,
	// Only the person starting OnlyBash turns these questions off (PRD-075).
	envvar.SkipCriticalRm: true, envvar.SkipMountedRm: true,
	"ONLYBASH_GOOGLE_CREDENTIAL_HOSTS": true, // where a sign-in is sent
	envvar.ResumeHintCommand:           true, // it names what the person typed
}

// envSource says where a merged value of the env block is from.
type envSource struct {
	path      string
	committed bool
	own       *envValue // what the person's files say, below a committed one
}

type envValue struct{ value, path string }

// noteEnv keeps where the values of layer, the file at path, are from. It
// comes before layer is merged into s.
func (s *Settings) noteEnv(path string, layer *Settings) {
	for name := range layer.Env {
		if runtime.GOOS == "windows" { // where two spellings are one variable
			for old := range s.Env {
				if old != name && strings.EqualFold(old, name) {
					s.Env[name], s.envFrom[name] = s.Env[old], s.envFrom[old]
					delete(s.Env, old)
					delete(s.envFrom, old)
				}
			}
		}
		from := envSource{path: path, committed: layer.committed}
		if old, ok := s.envFrom[name]; ok && layer.committed {
			if from.own = old.own; !old.committed {
				from.own = &envValue{s.Env[name], old.path}
			}
		}
		if s.envFrom == nil {
			s.envFrom = map[string]envSource{}
		}
		s.envFrom[name] = from
	}
}

// shellValue is what a variable was before the settings set it.
type shellValue struct {
	value   string
	set     bool
	applied string // what the settings made of it
}

var (
	envMu    sync.Mutex
	shellEnv = map[string]shellValue{}
)

func envKey(name string) string {
	if runtime.GOOS == "windows" {
		return strings.ToUpper(name)
	}
	return name
}

// shellHas is the shell's value of a variable; envMu is held.
func shellHas(name string) (value string, set bool) {
	value, set = os.LookupEnv(name)
	if was, ok := shellEnv[envKey(name)]; ok && set && value == was.applied {
		return was.value, was.set
	}
	return value, set
}

// ApplyEnv exports s.Env into this process's environment, for it and for
// what it starts, and returns the names it set. Only a client's or a
// daemon's start does it.
func (s *Settings) ApplyEnv() []string {
	envMu.Lock()
	defer envMu.Unlock()
	var set []string
	for name, value := range s.Env {
		if name == "" || pathEnv[strings.ToUpper(name)] {
			continue
		}
		was, had := shellHas(name)
		if from := s.envFrom[name]; from.committed && had {
			if from.own == nil {
				_ = os.Setenv(name, was)
				continue
			}
			value = from.own.value
		}
		if os.Setenv(name, value) == nil {
			shellEnv[envKey(name)] = shellValue{value: was, set: had, applied: value}
			set = append(set, name)
		}
	}
	slices.Sort(set)
	return set
}

// LeaveFolder gives every variable that the settings set its value of the
// shell back, for a conversation that moves to another folder: the settings
// there are applied next.
func LeaveFolder() {
	envMu.Lock()
	defer envMu.Unlock()
	for name, was := range shellEnv {
		if now, ok := os.LookupEnv(name); !ok || now != was.applied {
			continue // somebody else changed it since
		}
		if was.set {
			_ = os.Setenv(name, was.value)
		} else {
			_ = os.Unsetenv(name)
		}
	}
	clear(shellEnv)
}

// EnvOverShell is a variable of the env block that the shell has with another
// value.
type EnvOverShell struct {
	Name, File string
	Ignored    bool // the shell's value stays
}

// EnvOverShell lists them, by name. Values are not in it: they may be secret.
func (s *Settings) EnvOverShell() (list []EnvOverShell) {
	envMu.Lock()
	defer envMu.Unlock()
	for name, value := range s.Env {
		from := s.envFrom[name]
		d := EnvOverShell{Name: name, File: from.path, Ignored: pathEnv[strings.ToUpper(name)]}
		was, had := shellHas(name)
		if from.committed && had && !d.Ignored {
			if d.Ignored = from.own == nil; !d.Ignored {
				value, d.File = from.own.value, from.own.path
			}
		}
		if had && was != value {
			list = append(list, d)
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
	return list
}

// underManagedEnv is s, the --settings layer, without the variables that the
// administrator's file sets.
func (s *Settings) underManagedEnv() *Settings {
	if s == nil || len(s.Env) == 0 {
		return s
	}
	managed, err := readKnown(ManagedSettingsPath())
	if err != nil || len(managed.Env) == 0 {
		return s // an error is reported with the settings
	}
	out := *s
	out.Env = map[string]string{}
	for name, value := range s.Env {
		taken := false
		for theirs := range managed.Env {
			taken = taken || envKey(theirs) == envKey(name)
		}
		if !taken {
			out.Env[name] = value
		}
	}
	return &out
}
