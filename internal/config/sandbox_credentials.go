package config

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/errs"
)

// HiddenFile is an entry of settings "sandbox.credentials.files": a file or
// folder that sandboxed commands cannot read.
type HiddenFile struct {
	Path string `json:"path"`
	Mode string `json:"mode"`
}

// HiddenVar is an entry of settings "sandbox.credentials.envVars": a variable
// that sandboxed commands do not get.
type HiddenVar struct {
	Name string `json:"name"`
	Mode string `json:"mode"`
}

// Claude Code's modes. Masking hands the real value to a proxy that opens TLS;
// there is none here, so a masked entry is a denied one, as there where a file
// cannot be masked.
const (
	modeDeny = "deny"
	modeMask = "mask"
)

// HiddenPaths are the paths that s hides from commands by name.
func (s *SandboxSettings) HiddenPaths() []string {
	out := slices.Clone(s.Filesystem.DenyRead)
	for _, f := range s.Credentials.Files {
		out = appendNew(out, f.Path)
	}
	return out
}

// HiddenVars are the variables that s takes from commands by name.
func (s *SandboxSettings) HiddenVars() (names []string) {
	for _, v := range s.Credentials.EnvVars {
		names = appendNew(names, v.Name)
	}
	return names
}

// hides adds the entries of a and b, those of both.
func (s *SandboxSettings) hides(a, b *SandboxSettings) {
	s.Credentials.Files = slices.Concat(a.Credentials.Files, b.Credentials.Files)
	s.Credentials.EnvVars = slices.Concat(a.Credentials.EnvVars, b.Credentials.EnvVars)
}

func validVar(name string) bool { return name != "" && !strings.ContainsAny(name, "=\x00 \t\n") }

func validHidden(p string) bool {
	return (p == "~" || strings.HasPrefix(p, "~/") || filepath.IsAbs(p)) && !strings.ContainsAny(p, "*?[")
}

func (c *SandboxCredentials) check() (found []error) {
	mode := func(key, v string) {
		if v != modeDeny && v != modeMask {
			found = append(found, errs.Errorf("sandbox.credentials.%s: mode %q is not valid (want deny or mask)", key, v))
		}
	}
	for _, f := range c.Files {
		if mode("files", f.Mode); !validHidden(f.Path) {
			found = append(found, errs.Errorf("sandbox.credentials.files: %q is not valid (want an absolute path or one starting with ~/, no pattern)", f.Path))
		}
	}
	for _, v := range c.EnvVars {
		if mode("envVars", v.Mode); !validVar(v.Name) {
			found = append(found, errs.Errorf("sandbox.credentials.envVars: %q is not the name of a variable", v.Name))
		}
	}
	return found
}

// fit makes Claude Code's entries ones this sandbox takes. It returns those
// that it cannot, and those that are denied although they say mask.
func (c *SandboxCredentials) fit() (not []string) {
	left := func(key, name, mode string, ok bool) bool {
		switch {
		case !ok || mode != modeDeny && mode != modeMask:
			not = append(not, "sandbox.credentials."+key+" "+name)
			return true
		case mode == modeMask:
			not = append(not, "sandbox.credentials."+key+" "+name+": mask")
		}
		return false
	}
	c.Files = slices.DeleteFunc(c.Files, func(f HiddenFile) bool {
		return left("files", f.Path, f.Mode, validHidden(fitPath(f.Path)))
	})
	for i := range c.Files {
		c.Files[i].Path = fitPath(c.Files[i].Path)
	}
	c.EnvVars = slices.DeleteFunc(c.EnvVars, func(v HiddenVar) bool { return left("envVars", v.Name, v.Mode, validVar(v.Name)) })
	return not
}

// fitPath is Claude Code's spelling of a path in OnlyBash's.
func fitPath(p string) string {
	p = strings.TrimSuffix(p, "/**")
	if strings.HasPrefix(p, "//") {
		p = p[1:]
	}
	return p
}
