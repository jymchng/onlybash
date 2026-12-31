package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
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
	// ExcludedCommands run outside the sandbox, with the usual permissions:
	// patterns as in Bash(…). AllowManagedExcludedCommandsOnly, read in the
	// managed settings alone, leaves only theirs.
	ExcludedCommands                 []string `json:"excludedCommands,omitempty"`
	AllowManagedExcludedCommandsOnly bool     `json:"allowManagedExcludedCommandsOnly,omitempty"`

	implied bool // nobody wrote this false ("enabled" stands for it), or the mode "off"
	// Filesystem adds paths, absolute or starting with ~/.
	Filesystem SandboxFilesystem `json:"filesystem,omitzero"`
	// Credentials is Claude Code's key of that name.
	Credentials SandboxCredentials `json:"credentials,omitzero"`
	Network     SandboxNetwork     `json:"network,omitzero"`
}

// SandboxFilesystem is settings "sandbox.filesystem".
type SandboxFilesystem struct {
	AllowWrite []string `json:"allowWrite,omitempty"`
	DenyWrite  []string `json:"denyWrite,omitempty"`
	DenyRead   []string `json:"denyRead,omitempty"`
	// AllowRead opens a path inside DenyRead or a login hidden by default.
	AllowRead []string `json:"allowRead,omitempty"`
	// Ask closes paths until the person allows them. Read it with Close,
	// which looks into a project's files too.
	Ask []AskEntry `json:"ask,omitempty"`
	// Closed is what Close found, without what the person allowed.
	Closed []ClosedPath `json:"-"`
}

// SandboxCredentials is settings "sandbox.credentials".
type SandboxCredentials struct {
	// Preset is standard (default: sandbox.Logins are hidden) or none.
	Preset string `json:"preset,omitempty"`
	// Files and EnvVars are hidden besides: see sandbox_credentials.go.
	Files   []HiddenFile `json:"files,omitempty"`
	EnvVars []HiddenVar  `json:"envVars,omitempty"`
}

const (
	presetStandard = "standard"
	presetNone     = "none"
)

// HidesLogins reports whether the usual places of keys and sign-ins are
// hidden from sandboxed commands.
func (s *SandboxSettings) HidesLogins() bool { return s.Credentials.Preset != presetNone }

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
	if s.Credentials.Preset != "" {
		oneOf("credentials.preset", s.Credentials.Preset, presetStandard, presetNone)
	}
	found = append(found, s.Credentials.check()...)
	for key, list := range map[string][]string{"allowedDomains": s.Network.AllowedDomains, "deniedDomains": s.Network.DeniedDomains} {
		for _, e := range list {
			if _, _, _, ok := hostEntry(e); !ok {
				found = append(found, errs.Errorf("sandbox.network.%s: %q is not valid (want a host such as example.com, *.example.com or an address, with :PORT for one port)", key, e))
			}
		}
	}
	for i := range s.Filesystem.Ask {
		if err := s.Filesystem.Ask[i].check(); err != nil {
			found = append(found, err)
		}
	}
	for key, paths := range map[string][]string{"allowWrite": s.Filesystem.AllowWrite, "denyWrite": s.Filesystem.DenyWrite, "denyRead": s.Filesystem.DenyRead, "allowRead": s.Filesystem.AllowRead} {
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
	out.requiredBy(s, m)
	out.ExcludedCommands = m.ExcludedCommands
	// An administrator who lets nothing leave means these too.
	if !m.AllowManagedExcludedCommandsOnly && (m.AllowUnsandboxed == nil || *m.AllowUnsandboxed) {
		out.ExcludedCommands = appendNew(slices.Clone(s.ExcludedCommands), m.ExcludedCommands...)
	}
	stricter(&out.AllowUnsandboxed, m.AllowUnsandboxed)
	stricter(&out.AutoAllow, m.AutoAllow)
	if len(m.Filesystem.AllowWrite) > 0 {
		out.Filesystem.AllowWrite = m.Filesystem.AllowWrite
	}
	out.Filesystem.DenyWrite = appendNew(append([]string{}, s.Filesystem.DenyWrite...), m.Filesystem.DenyWrite...)
	out.Filesystem.DenyRead = appendNew(append([]string{}, s.Filesystem.DenyRead...), m.Filesystem.DenyRead...)
	out.hides(s, m)
	out.opens(s, m)
	out.Network.AllowedDomains = m.Network.AllowedDomains
	if !m.Network.AllowManagedDomainsOnly {
		out.Network.AllowedDomains = appendNew(slices.Clone(s.Network.AllowedDomains), m.Network.AllowedDomains...)
	}
	out.Network.closeAs(&s.Network, &m.Network)
	out.Network.DeniedDomains = appendNew(slices.Clone(s.Network.DeniedDomains), m.Network.DeniedDomains...)
	return &out
}

// opens sets what s and over, whose word goes before, let commands read
// although it is hidden. Where over hides something itself, only it opens.
func (s *SandboxSettings) opens(a, over *SandboxSettings) {
	s.Filesystem.AllowRead = over.Filesystem.AllowRead
	if len(over.HiddenPaths()) == 0 {
		s.Filesystem.AllowRead = appendNew(slices.Clone(a.Filesystem.AllowRead), over.Filesystem.AllowRead...)
	}
	s.Credentials.Preset = a.Credentials.Preset
	if over.Credentials.Preset == presetStandard || a.Credentials.Preset == "" {
		s.Credentials.Preset = over.Credentials.Preset
	}
}

// requiredBy takes the stricter FailIfUnavailable of the two that are on: true,
// then unset, then false. A false is implied when it is in one of them.
func (s *SandboxSettings) requiredBy(a, b *SandboxSettings) {
	s.FailIfUnavailable = requiredBy(a, b)
	s.implied = a.On() && a.implied || b.On() && b.implied
}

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
// none. Without one every host is open: where the settings close the hosts, only a
// false that was written allows that. It is asked of the merged settings, as
// the hosts may be closed in another file than the one that turns the sandbox on.
func (s *SandboxSettings) MayBeMissing() bool {
	return s.On() && s.FailIfUnavailable != nil && !*s.FailIfUnavailable && !(s.implied && s.Network.Closed())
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
	return SandboxSettingIn(nil, flag...)
}

// SandboxSettingIn is SandboxSetting for a run that belongs to the folders
// dirs, where the person's choices with /sandbox count too. Those also only
// make it stricter.
func SandboxSettingIn(dirs []string, flag ...*Settings) (*SandboxSettings, error) {
	return sandboxSetting(settleTries, dirs, flag...)
}

func sandboxSetting(tries int, dirs []string, flag ...*Settings) (*SandboxSettings, error) {
	out, err := mergedSandbox(tries, dirs, flag...)
	if err != nil || !out.On() {
		return nil, err
	}
	return out, nil
}

// mergedSandbox is sandboxSetting also when the sandbox is off.
func mergedSandbox(tries int, dirs []string, flag ...*Settings) (*SandboxSettings, error) {
	own, managed, err := sandboxLayers(tries)
	if err != nil {
		return nil, err
	}
	out := own
	if managed != nil {
		out = own.under(managed)
	}
	choice, err := SandboxChoice(dirs...)
	if err != nil {
		return nil, errs.Errorf("cannot tell whether commands must be sandboxed: %w", err)
	}
	more := []*SandboxSettings{choice.settings()}
	if f := flagLayer(flag); f != nil && f.Sandbox != nil {
		s := *f.Sandbox
		s.Network.readFrom("--settings", nil)
		more = append(more, &s)
	}
	for _, f := range more {
		if f == nil {
			continue
		}
		off := !out.On()
		if out = out.tightened(f); off && managed != nil {
			out = out.under(managed) // it had nothing to restrict before
		}
	}
	return out, nil
}

// sandboxLayers are the sandboxes of the user's and of the managed settings.
func sandboxLayers(tries int) (user, managed *SandboxSettings, err error) {
	for _, path := range []string{SettingsPath(), ManagedSettingsPath()} {
		var own *SandboxSettings
		err := readSettled(path, tries, func(data []byte) error {
			var s Settings
			own = nil
			data, _ = readable(path, data)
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
				if path == SettingsPath() {
					s.Sandbox.Network.readFrom(path, nil)
				} else {
					s.Sandbox.Network.readFrom(path, &s)
				}
			}
			own = s.Sandbox
			return nil
		})
		switch {
		case err != nil:
			return nil, nil, err
		case path == SettingsPath():
			user = own
		default:
			managed = own
		}
	}
	return user, managed, nil
}

// sandboxRequested errs towards yes. It is asked at every read of the
// settings, so it does not wait for a file that is being saved.
func sandboxRequested(flag ...*Settings) bool {
	s, err := sandboxSetting(1, []string{"."}, flag...)
	return err != nil || s != nil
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
		s, err := readKnown(p)
		if err != nil || s.Sandbox == nil {
			continue
		}
		rest := *s.Sandbox
		rest.Filesystem.Ask = nil // it closes paths there too, see Close
		if !reflect.DeepEqual(rest, SandboxSettings{}) {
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
