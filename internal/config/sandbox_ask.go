package config

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/errs"
)

// AskEntry is an entry of sandbox.filesystem.ask, after Claude Code: a path
// that sandboxed commands cannot use until the person allows it. In a
// settings file it is a string, or an object.
type AskEntry struct {
	Path string `json:"path"`
	// Access "write" closes the path for writing only.
	Access string `json:"access,omitempty"`
	// Reason is shown with the question; a project's is not.
	Reason string `json:"reason,omitempty"`
	// YesLasts "session" offers no yes that is saved.
	YesLasts string `json:"yesLasts,omitempty"`
}

func (a *AskEntry) UnmarshalJSON(data []byte) error {
	*a = AskEntry{}
	if data = bytes.TrimSpace(data); len(data) > 0 && data[0] == '"' {
		return json.Unmarshal(data, &a.Path)
	}
	type plain AskEntry
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode((*plain)(a)); err != nil {
		return errs.Errorf("sandbox.filesystem.ask: want a path, or an object with path, access, reason and yesLasts: %w", err)
	}
	return nil
}

func (a AskEntry) MarshalJSON() ([]byte, error) {
	if a == (AskEntry{Path: a.Path}) {
		return json.Marshal(a.Path)
	}
	type plain AskEntry
	return json.Marshal(plain(a))
}

func (a *AskEntry) check() error {
	_, bad := a.resolve("/")
	switch {
	case bad != "":
		return errs.Errorf("sandbox.filesystem.ask: %q is not valid (%s)", a.Path, bad)
	case a.Access != "" && a.Access != "write":
		return errs.Errorf(`sandbox.filesystem.ask: access %q is not valid (want "write", or none for reading too)`, a.Access)
	case a.YesLasts != "" && a.YesLasts != "session":
		return errs.Errorf(`sandbox.filesystem.ask: yesLasts %q is not valid (want "session", or none)`, a.YesLasts)
	}
	return nil
}

// resolve is the absolute path of a, where a relative one starts in dir, or
// what is wrong with it.
func (a *AskEntry) resolve(dir string) (path, bad string) {
	p := strings.TrimSuffix(a.Path, "/**")
	switch {
	case strings.TrimSpace(p) == "":
		return "", "it names no path"
	case strings.ContainsAny(p, "*?["):
		return "", "patterns are not supported, except /** at the end"
	case strings.HasPrefix(p, "//"):
		p = p[1:]
	}
	p, err := ExpandHome(p)
	if err != nil {
		return "", err.Error()
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(dir, p)
	}
	if p == filepath.Dir(p) {
		return "", "it is the whole file system"
	}
	return p, ""
}

// ClosedPath is a path that sandbox.filesystem.ask keeps commands from.
type ClosedPath struct {
	Path string // absolute
	// Write: only writing is closed.
	Write bool
	// Reason is the person's or the administrator's own, never a project's.
	Reason string
	// File is the settings file that closes it.
	File string
	// Project: a yes gives back what commands could do without the entry. For
	// another one it lets them read and write there.
	Project bool
	// Session: a yes cannot be saved.
	Session bool
}

// Rule is the allow rule that a saved yes is.
func (c *ClosedPath) Rule() string {
	tool := "Edit"
	if c.Project { // not more than the project's own entry took away
		tool = "Read"
	}
	return tool + "(/" + filepath.ToSlash(c.Path) + "/**)"
}

// Close reads what sandbox.filesystem.ask names, in projectDir's files too
// ("" for none), and closes it to the commands of s, but for what the person
// allowed: always, with a rule, or for the session, which allowed says. A
// project's file can close a path and never opens one.
func (s *SandboxSettings) Close(projectDir string, allowed func(path string) bool, flag ...*Settings) error {
	asks, err := sandboxAsks(projectDir, flag...)
	if err != nil || len(asks) == 0 {
		return err
	}
	rules := map[string]bool{}
	for _, r := range PermissionRules("", nil, flag...) { // without the project's
		if r.List == "allow" {
			rules[strings.TrimSuffix(strings.TrimSuffix(r.Rule, ")"), "/**")] = true
		}
	}
	f := &s.Filesystem
	for _, a := range asks {
		edit := "Edit(/" + filepath.ToSlash(a.Path)
		open := rules[edit] || a.Project && rules["Read"+strings.TrimPrefix(edit, "Edit")] || allowed != nil && allowed(a.Path)
		switch {
		case !open:
			f.Closed = append(f.Closed, a)
		case !a.Project:
			f.AllowWrite = append(slices.Clone(f.AllowWrite), a.Path)
			if !a.Write && !slices.ContainsFunc(s.HiddenPaths(), func(d string) bool { return holdsPath(d, a.Path) }) {
				f.AllowRead = append(slices.Clone(f.AllowRead), a.Path)
			}
		}
	}
	return nil
}

func holdsPath(dir, p string) bool {
	d, err := ExpandHome(dir)
	if err != nil {
		return true
	}
	rel, err := filepath.Rel(d, p)
	return err == nil && filepath.IsLocal(rel)
}

// sandboxAsks are the entries of all settings files. One of the person's or
// the administrator's that cannot be read is an error, and nothing may run; a
// project's closes nothing then.
func sandboxAsks(projectDir string, flag ...*Settings) ([]ClosedPath, error) {
	type source struct {
		path    string
		project bool
	}
	files := []source{{SettingsPath(), false}, {ManagedSettingsPath(), false}}
	if projectDir != "" {
		shared, local := projectSettingsPaths(projectDir)
		for _, p := range []string{shared, local} {
			if !samePath(p, SettingsPath()) {
				files = append(files, source{p, true})
			}
		}
	}
	session := ManagedOnly().AllowManagedPermissionRulesOnly // then a rule of the person's counts for nothing
	var out []ClosedPath
	add := func(from source, dir string, asks []AskEntry) error {
		for _, a := range asks {
			path, bad := a.resolve(dir)
			if err := a.check(); err != nil || bad != "" {
				if from.project {
					continue
				}
				return err
			}
			c := ClosedPath{Path: path, Write: a.Access == "write", Reason: a.Reason, File: from.path, Project: from.project, Session: session || a.YesLasts == "session"}
			if c.Project {
				c.Reason = ""
			}
			out = append(out, c)
		}
		return nil
	}
	for _, f := range files {
		var asks []AskEntry
		tries := settleTries
		if f.project {
			tries = 1
		}
		err := readSettled(f.path, tries, func(data []byte) error {
			var s struct {
				Sandbox struct {
					Filesystem struct {
						Ask []AskEntry `json:"ask"`
					} `json:"filesystem"`
				} `json:"sandbox"`
			}
			err := json.Unmarshal(data, &s)
			asks = s.Sandbox.Filesystem.Ask
			return err
		})
		dir := projectDir
		if !f.project {
			dir = Home()
		}
		if err == nil {
			err = add(f, dir, asks)
		}
		if err != nil && !f.project {
			return nil, errs.Errorf("cannot tell what commands may use: %s: %w", f.path, err)
		}
	}
	if s := flagLayer(flag); s != nil && s.Sandbox != nil {
		if err := add(source{path: FlagPath}, Home(), s.Sandbox.Filesystem.Ask); err != nil {
			return nil, err
		}
	}
	return out, nil
}
