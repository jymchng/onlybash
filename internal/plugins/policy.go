package plugins

import (
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/errs"
)

// SourceRule is an entry of Claude Code's strictKnownMarketplaces and
// blockedMarketplaces.
type SourceRule struct {
	Source      string `json:"source"`
	Repo        string `json:"repo,omitempty"` // owner/name or owner/*
	URL         string `json:"url,omitempty"`
	Path        string `json:"path,omitempty"`
	Ref         string `json:"ref,omitempty"`
	HostPattern string `json:"hostPattern,omitempty"`
	PathPattern string `json:"pathPattern,omitempty"`
}

// SourcePolicy says from where marketplaces and plugins may be fetched. A
// plugin installed from an address of its own is held to it like a
// marketplace: it would be a way around.
type SourcePolicy struct {
	Listed  bool // Allowed counts, also when it is empty
	Allowed []SourceRule
	Blocked []SourceRule
	From    string // the settings file
}

// check refuses src before anything is fetched from it.
func (p *SourcePolicy) check(src Source) error {
	for _, r := range p.Blocked {
		if yes, err := r.matches(src, true); err != nil {
			return errs.Errorf("nothing is fetched: blockedMarketplaces in %s: %w", p.From, err)
		} else if yes {
			return errs.Errorf("%s is blocked by blockedMarketplaces in %s", src, p.From)
		}
	}
	if p.Listed && !slices.ContainsFunc(p.Allowed, func(r SourceRule) bool { yes, err := r.matches(src, false); return yes && err == nil }) {
		return errs.Errorf("%s is not in strictKnownMarketplaces in %s", src, p.From)
	}
	return nil
}

func (s Store) allowed(src Source) error {
	if s.Policy == nil {
		return nil
	}
	p, err := s.Policy()
	if err != nil {
		return errs.Errorf("nothing is fetched: %w", err)
	}
	return p.check(src)
}

// matches reports whether the rule is about src. One that blocks is about
// every ref and every spelling of an address, one that allows about the ref
// it names.
func (r *SourceRule) matches(src Source, blocks bool) (bool, error) {
	host, repo := address(src.Location)
	if src.Kind == KindFolder || filepath.IsAbs(src.Location) {
		host, repo = "", ""
	}
	ref := src.Ref
	if ref == "" {
		ref = src.SHA
	}
	place := (r.Ref == ref || blocks && r.Ref == "") && (r.Path == "" || r.Path == claudeMarketplace || r.Path == codexMarketplace)
	same := func(a, b string) bool { return a == b || blocks && strings.EqualFold(a, b) }
	switch r.Source {
	case "github":
		if host != "github.com" || !place {
			return false, nil
		}
		if owner, any := strings.CutSuffix(r.Repo, "/*"); any && owner != "" && !strings.ContainsAny(owner, "*/") {
			has, _, _ := strings.Cut(repo, "/")
			return same(owner, has), nil
		}
		return same(strings.TrimSuffix(r.Repo, ".git"), repo), nil
	case "git", "url":
		if host == "" || !place {
			return false, nil
		}
		if r.URL == src.Location {
			return true, nil
		}
		h, p := address(r.URL)
		return blocks && h == host && p != "" && strings.EqualFold(p, repo), nil
	case "directory":
		return host == "" && filepath.Clean(r.Path) == filepath.Clean(src.Location), nil
	case "hostPattern":
		re, err := regexp.Compile(r.HostPattern)
		return err == nil && r.HostPattern != "" && host != "" && re.MatchString(host), err
	case "pathPattern":
		re, err := regexp.Compile(r.PathPattern)
		return err == nil && r.PathPattern != "" && host == "" && re.MatchString(filepath.ToSlash(src.Location)), err
	}
	return false, nil // a file, or a kind OnlyBash fetches nothing from
}

// address is a repository address as host and path, the way git reaches it.
func address(loc string) (host, repo string) {
	if u, err := url.Parse(loc); err == nil && u.Host != "" {
		host, repo = u.Hostname(), u.Path
	} else if at, p, ok := strings.Cut(loc, ":"); ok && scpRE.MatchString(loc) {
		_, host, _ = strings.Cut(at, "@")
		repo = p
	}
	return strings.TrimSuffix(strings.ToLower(host), "."), strings.TrimSuffix(strings.Trim(repo, "/"), ".git")
}
