package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/errs"
)

// SandboxSettings is settings "sandbox" (PRD-060). Without "mode" the object
// is Claude Code's: it counts when "enabled" is true (ownSandbox). Field
// names under filesystem are Claude Code's.
type SandboxSettings struct {
	// Comment is ignored; it documents the block.
	Comment Comment `json:"$comment,omitempty"`
	// Mode is off (default), read-only or workspace-write.
	Mode string `json:"mode,omitempty"`
	// Backend is auto (default) or landlock.
	Backend string `json:"backend,omitempty"`
	// ProtectGit is hooks (default: .git/hooks and .git/config) or all.
	ProtectGit string `json:"protectGit,omitempty"`
	// AllowUnsandboxed lets the agent ask to run one command outside the
	// sandbox (default true). AutoAllow lets commands inside it run without
	// a prompt (default false). PRD-061.
	AllowUnsandboxed *bool `json:"allowUnsandboxed,omitempty"`
	AutoAllow        *bool `json:"autoAllow,omitempty"`
	// FailIfUnavailable: true stops the start where there is no sandbox,
	// false lets commands run without one. Unset, no command runs there.
	FailIfUnavailable *bool `json:"failIfUnavailable,omitempty"`
	// Filesystem adds paths, absolute or starting with ~/.
	Filesystem SandboxFilesystem `json:"filesystem,omitzero"`
}

// SandboxFilesystem is settings "sandbox.filesystem".
type SandboxFilesystem struct {
	AllowWrite []string `json:"allowWrite,omitempty"`
	DenyWrite  []string `json:"denyWrite,omitempty"`
	DenyRead   []string `json:"denyRead,omitempty"`
}

const (
	sandboxOff            = "off"
	sandboxReadOnly       = "read-only"
	sandboxWorkspaceWrite = "workspace-write"
)

// On reports whether commands are to be confined.
//
//go:noinline
func (s *SandboxSettings) On() bool { return s != nil && s.Mode != "" && s.Mode != sandboxOff }

// UnsandboxedAllowed reports whether the agent may ask to leave the sandbox.
func (s *SandboxSettings) UnsandboxedAllowed() bool {
	return s.On() && (s.AllowUnsandboxed == nil || *s.AllowUnsandboxed)
}

// AutoAllowed reports whether sandboxed commands run without a prompt.
func (s *SandboxSettings) AutoAllowed() bool {
	return s.On() && s.AutoAllow != nil && *s.AutoAllow
}

// ModeName is the mode, "off" when unset.
func (s *SandboxSettings) ModeName() string {
	if !s.On() {
		return sandboxOff
	}
	return s.Mode
}

// hasSandboxMode tells OnlyBash's sandbox object from Claude Code's.
func hasSandboxMode(raw json.RawMessage) bool {
	var obj map[string]json.RawMessage
	if json.Unmarshal(raw, &obj) != nil {
		return false
	}
	_, ok := obj["mode"]
	return ok
}

func (s *SandboxSettings) check() []error {
	var found []error
	oneOf := func(key, val string, want ...string) {
		for _, w := range want {
			if val == w {
				return
			}
		}
		found = append(found, errs.Errorf("sandbox.%s: %q is not valid (want %s)", key, val, strings.Join(want, ", ")))
	}
	oneOf("mode", s.Mode, sandboxOff, sandboxReadOnly, sandboxWorkspaceWrite)
	if s.Backend != "" {
		oneOf("backend", s.Backend, "auto", "landlock")
	}
	if s.ProtectGit != "" {
		oneOf("protectGit", s.ProtectGit, "hooks", "all")
	}
	for key, paths := range map[string][]string{"allowWrite": s.Filesystem.AllowWrite, "denyWrite": s.Filesystem.DenyWrite, "denyRead": s.Filesystem.DenyRead} {
		for _, p := range paths {
			switch {
			case p != "~" && !strings.HasPrefix(p, "~/") && !filepath.IsAbs(p):
				found = append(found, errs.Errorf("sandbox.filesystem.%s: %q is not valid (want an absolute path or one starting with ~/)", key, p))
			case strings.ContainsAny(p, "*?["):
				found = append(found, errs.Errorf("sandbox.filesystem.%s: %q is not valid (patterns are not supported)", key, p))
			case key == "allowWrite" && filepath.Clean(p) == "/":
				found = append(found, errs.Errorf("sandbox.filesystem.%s: %q is not valid (it would turn the sandbox off)", key, p))
			}
		}
	}
	return found
}

// under puts the managed settings m over the user's s. When m turns the
// sandbox on, the user can only make it stricter.
func (s *SandboxSettings) under(m *SandboxSettings) *SandboxSettings {
	if s == nil {
		return m
	}
	out := *s
	if modeRank(m.Mode) > modeRank(out.Mode) {
		out.Mode = m.Mode
	}
	if m.On() || m.Backend != "" {
		out.Backend = m.Backend // landlock protects less, so it is not the user's choice
	}
	if m.ProtectGit == "all" || out.ProtectGit == "" {
		out.ProtectGit = m.ProtectGit
	}
	stricter := func(own **bool, managed *bool) {
		if managed != nil && (*own == nil || **own) {
			*own = managed
		}
	}
	out.FailIfUnavailable = requiredBy(s, m)
	stricter(&out.AllowUnsandboxed, m.AllowUnsandboxed)
	stricter(&out.AutoAllow, m.AutoAllow)
	if len(m.Filesystem.AllowWrite) > 0 {
		out.Filesystem.AllowWrite = m.Filesystem.AllowWrite
	}
	out.Filesystem.DenyWrite = appendNew(append([]string{}, s.Filesystem.DenyWrite...), m.Filesystem.DenyWrite...)
	out.Filesystem.DenyRead = appendNew(append([]string{}, s.Filesystem.DenyRead...), m.Filesystem.DenyRead...)
	return &out
}

// requiredBy is the stricter FailIfUnavailable of the two that are on: true,
// then unset, then false.
func requiredBy(a, b *SandboxSettings) *bool {
	if !a.On() {
		return b.FailIfUnavailable
	}
	if !b.On() || a.FailIfUnavailable != nil && *a.FailIfUnavailable {
		return a.FailIfUnavailable
	}
	if b.FailIfUnavailable == nil || *b.FailIfUnavailable {
		return b.FailIfUnavailable
	}
	return a.FailIfUnavailable
}

// MayBeMissing reports that commands run without the sandbox where there is
// none.
func (s *SandboxSettings) MayBeMissing() bool {
	return s.On() && s.FailIfUnavailable != nil && !*s.FailIfUnavailable
}

func modeRank(mode string) int {
	switch mode {
	case "", sandboxOff:
		return 0
	case sandboxWorkspaceWrite:
		return 1
	}
	return 2 // read-only, and whatever check refuses
}

// SandboxSetting reads the sandbox in force from the user and managed
// settings only, for each run, so that a change applies to the next turn.
// A run's --settings can only make it stricter. Nil means none was asked for. When it cannot be told whether one was, or
// what was asked for is not valid, that is an error and nothing may run.
func SandboxSetting(flag ...*Settings) (*SandboxSettings, error) {
	out, err := sandboxSetting(settleTries)
	f := flagLayer(flag)
	if err != nil || f == nil || f.Sandbox == nil {
		return out, err
	}
	if out = out.tightened(f.Sandbox); !out.On() {
		return nil, nil
	}
	return out, nil
}

func sandboxSetting(tries int) (*SandboxSettings, error) {
	var out *SandboxSettings
	for _, path := range []string{SettingsPath(), ManagedSettingsPath()} {
		var own *SandboxSettings
		err := readSettled(path, tries, func(data []byte) error {
			var s Settings
			own = nil
			err := decodeKnown(data, &s)
			if err == nil { // elsewhere in the file they do not matter here
				err = unknownKeysError(slices.DeleteFunc(slices.Clone(s.unknown), func(k unknownKey) bool {
					top, _, nested := strings.Cut(k.path, ".")
					return !nested || !strings.EqualFold(top, "sandbox")
				}))
			}
			if err != nil {
				if object, has := hasKey(data, "sandbox"); object && !has {
					return nil // whatever is wrong, no sandbox was asked for
				}
				return errs.Errorf("cannot tell whether commands must be sandboxed: %w", err)
			}
			if s.Sandbox != nil {
				if errs := s.Sandbox.check(); len(errs) > 0 {
					return errors.Join(errs...)
				}
			}
			own = s.Sandbox
			return nil
		})
		switch {
		case err != nil:
			return nil, err
		case own == nil:
		case out == nil:
			out = own
		default:
			out = out.under(own)
		}
	}
	if !out.On() {
		return nil, nil
	}
	return out, nil
}

// sandboxRequested errs towards yes. It is asked at every read of the
// settings, so it does not wait for a file that is being saved.
func sandboxRequested(flag ...*Settings) bool {
	s, err := sandboxSetting(1)
	f := flagLayer(flag)
	return err != nil || s != nil || f != nil && f.Sandbox.On()
}

// sandboxEnv are the variables that would change what the sandbox allows or
// which settings it is read from.
var sandboxEnv = []string{"ONLYBASH_SANDBOX_NETWORK", "ONLYBASH_MANAGED_SETTINGS", "ONLYBASH_HOME", "ONLYBASH_CONFIG_DIR", "ONLYBASH_DATA_DIR", "TMPDIR"}

// dropSandboxKeys removes from a project's settings what could loosen or
// enable the sandbox. sandboxNetwork and the variables keep their meaning
// while no sandbox is on; tightening the network is always allowed.
func (s *Settings) dropSandboxKeys(confined bool) {
	s.Sandbox = nil
	if !confined {
		return
	}
	if s.SandboxNetwork != nil && *s.SandboxNetwork {
		s.SandboxNetwork = nil
	}
	for _, k := range sandboxEnv {
		delete(s.Env, k)
	}
}

// ProjectSandboxFiles lists the project settings files whose "sandbox" is
// not used, for `onlybash config`.
func ProjectSandboxFiles() []string {
	var out []string
	for _, p := range SettingsPaths() {
		if p == SettingsPath() || p == ManagedSettingsPath() {
			continue
		}
		if s, err := readKnown(p); err == nil && s.Sandbox != nil {
			out = append(out, p)
		}
	}
	return out
}

// ExpandHome turns a settings path's leading ~ into the home folder.
func ExpandHome(p string) (string, error) {
	if p != "~" && !strings.HasPrefix(p, "~/") {
		return filepath.Clean(p), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, p[1:]), nil
}
