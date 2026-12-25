package runtime

// Cd(…) rules, after Claude Code's documentation: which folders the person's
// /cd may move the conversation to. They say nothing about a cd in a command.

import (
	"os"
	"path/filepath"
	"strings"
)

// RefusesCd says why the rules keep /cd from going to target, an absolute
// path, from the folder cwd; "" when it may. A deny rule is compared with
// target and with each folder that its links lead through. One allow rule for
// Cd makes the allow rules the list of all that is allowed; the folder target
// really is must be on it.
func RefusesCd(allow, deny []string, target, cwd string) string {
	target = filepath.Clean(target)
	spellings := linkSpellings(target)
	for _, rule := range deny {
		if spec, ok := cdRule(rule); ok {
			for _, s := range spellings {
				if spec == "" || cdMatches(spec, s, cwd, true) {
					return "the deny rule " + rule + " refuses it"
				}
			}
		}
	}
	real, listed := spellings[len(spellings)-1], false
	for _, rule := range allow {
		if spec, ok := cdRule(rule); ok {
			if spec == "" || cdMatches(spec, real, cwd, false) {
				return ""
			}
			listed = true
		}
	}
	if listed {
		return "no allow rule for Cd covers " + real
	}
	return ""
}

// cdRule is the pattern of a rule for Cd, "" for every folder.
func cdRule(rule string) (spec string, ok bool) {
	name, spec, _ := strings.Cut(strings.TrimSpace(rule), "(")
	if spec = strings.TrimSpace(strings.TrimSuffix(spec, ")")); spec == "*" {
		spec = ""
	}
	return spec, strings.EqualFold(strings.TrimSpace(name), "Cd")
}

// cdMatches compares a pattern with the whole path of a folder: * stays
// within a segment, ** crosses them, and a last /** is also the folder itself.
func cdMatches(spec, dir, cwd string, deny bool) bool {
	base, spec, _ := ruleBase(spec, dir, cwd)
	if base == "" {
		return false
	}
	under := func(base, spec string) bool {
		rel, err := filepath.Rel(base, dir)
		if err != nil || !filepath.IsLocal(rel) {
			return false
		}
		spec, rel = strings.TrimSuffix(filepath.ToSlash(spec), "/"), filepath.ToSlash(rel)
		if rel == "." {
			return spec == "" || spec == "." || spec == "**"
		}
		if root, ok := strings.CutSuffix(spec, "/**"); ok {
			return globAll(root, "(?:/.*)?", rel)
		}
		return globAll(spec, "", rel)
	}
	if under(base, spec) || under(linkTarget(cwd, base), spec) || under(followLinks(base, 0), spec) {
		return true
	}
	if !deny {
		return false
	}
	return under(ruleRealBase(base, spec, cwd))
}

// linkSpellings are path, what it is after each link in it is followed, and
// last the folder it really is.
func linkSpellings(path string) []string {
	out := []string{path}
	for range 40 {
		next := followOne(path)
		if next == "" {
			break
		}
		path = next
		out = append(out, path)
	}
	if real, err := filepath.EvalSymlinks(path); err == nil && real != path {
		out = append(out, real)
	}
	return out
}

// followOne follows the first link in path; "" when there is none.
func followOne(path string) string {
	vol := filepath.VolumeName(path)
	parts := strings.Split(path[len(vol):], string(filepath.Separator))
	at := vol + string(filepath.Separator)
	for i, p := range parts {
		if p == "" {
			continue
		}
		here := filepath.Join(at, p)
		if to, err := os.Readlink(here); err == nil {
			if !filepath.IsAbs(to) {
				to = filepath.Join(at, to)
			}
			return filepath.Join(append([]string{to}, parts[i+1:]...)...)
		}
		at = here
	}
	return ""
}
