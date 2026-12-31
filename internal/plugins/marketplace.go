package plugins

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/errs"
)

// Marketplace files: Codex's is tried first by Codex, Claude Code's first
// here, since a repository with both usually keeps the richer list there.
const (
	claudeMarketplace = ".claude-plugin/marketplace.json"
	codexMarketplace  = ".agents/plugins/marketplace.json"
)

// Marketplace is a marketplace.json.
type Marketplace struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Metadata    struct {
		Description string `json:"description"`
		PluginRoot  string `json:"pluginRoot"`
	} `json:"metadata"`
	Plugins []json.RawMessage `json:"plugins"`
	// AllowCross names other marketplaces its plugins may depend on.
	AllowCross []string `json:"allowCrossMarketplaceDependenciesOn"`
}

// Entry is one plugin a marketplace offers.
type Entry struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Version     string          `json:"version"`
	Source      json.RawMessage `json:"source"`

	raw json.RawMessage
}

// Entries are the usable entries; one bad entry does not hide the rest.
func (m *Marketplace) Entries() (list []Entry, problems []string) {
	seen := map[string]bool{}
	for i, raw := range m.Plugins {
		var e Entry
		if err := json.Unmarshal(raw, &e); err != nil {
			problems = append(problems, fmt.Sprintf("plugins[%d]: %v", i, err))
			continue
		}
		if !ValidName(e.Name) || seen[e.Name] {
			problems = append(problems, fmt.Sprintf("plugins[%d]: invalid or repeated name %q", i, Clean(e.Name)))
			continue
		}
		seen[e.Name] = true
		e.raw = raw
		list = append(list, e)
	}
	return list, problems
}

func (m *Marketplace) entry(name string) (Entry, bool) {
	list, _ := m.Entries()
	for _, e := range list {
		if e.Name == name {
			return e, true
		}
	}
	return Entry{}, false
}

// officialNames may only be used by Anthropic's own repositories, as in
// Claude Code, so a familiar id cannot come from somewhere else.
var officialNames = strings.Fields(`claude-code-marketplace claude-code-plugins claude-plugins-official
	anthropic-marketplace anthropic-plugins agent-skills anthropic-agent-skills claude-community
	claude-plugins-community anthropic-plugin-directory claude-plugin-directory openai-curated`)

func checkMarketplaceName(name string, src Source) error {
	if !ValidName(name) || name == DirectMarketplace || name == InlineMarketplace {
		return errs.Errorf("invalid or reserved marketplace name %q", Clean(name))
	}
	for _, o := range officialNames {
		if strings.EqualFold(o, strings.NewReplacer(".", "-", "_", "-").Replace(name)) {
			loc := strings.ToLower(src.Location)
			for _, prefix := range []string{"https://github.com/anthropics/", "https://github.com/openai/", "git@github.com:anthropics/", "git@github.com:openai/"} {
				if strings.HasPrefix(loc, prefix) {
					return nil
				}
			}
			return errs.Errorf("the marketplace name %q is reserved for its owner's own repository", name)
		}
	}
	return nil
}

func parseMarketplace(data []byte) (*Marketplace, error) {
	var m Marketplace
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	if m.Description == "" {
		m.Description = m.Metadata.Description
	}
	return &m, nil
}

//go:noinline
func (s Store) marketplacePath(name string) string {
	return filepath.Join(s.Root, "marketplaces", name+".json")
}

func (s Store) marketplaceFile(name string) (*Marketplace, error) {
	data, err := disk.ReadFile(s.marketplacePath(name))
	if err != nil {
		return nil, err
	}
	return parseMarketplace(data)
}

// Marketplace reads a registered marketplace's list as last fetched.
func (s Store) Marketplace(name string) (*Marketplace, error) {
	if !ValidName(name) {
		return nil, errs.Errorf("no marketplace %q", Clean(name))
	}
	return s.marketplaceFile(name)
}

func (s Store) fetchMarketplace(ctx context.Context, src Source) (*Marketplace, []byte, string, error) {
	if err := s.allowed(src); err != nil {
		return nil, nil, "", err
	}
	dir, err := s.stagingDir()
	if err != nil {
		return nil, nil, "", err
	}
	defer os.RemoveAll(dir)
	commit, root := "", src.Location
	if src.Kind == KindGit {
		if commit, _, err = fetch(ctx, src, dir, claudeMarketplace, codexMarketplace); err != nil {
			return nil, nil, "", err
		}
		root = dir
	}
	r, err := os.OpenRoot(root)
	if err != nil {
		return nil, nil, "", err
	}
	defer r.Close()
	for _, f := range []string{claudeMarketplace, codexMarketplace} {
		st, err := r.Stat(filepath.FromSlash(f))
		if err != nil {
			continue
		}
		if !st.Mode().IsRegular() || st.Size() > 8*maxText {
			return nil, nil, "", errs.Errorf("%s: not a file, or too large", f)
		}
		data, err := r.ReadFile(filepath.FromSlash(f))
		if err != nil {
			return nil, nil, "", err
		}
		m, err := parseMarketplace(data)
		if err != nil {
			return nil, nil, "", errs.Errorf("%s: %w", f, err)
		}
		return m, data, commit, checkMarketplaceName(m.Name, src)
	}
	return nil, nil, "", errs.Errorf("%s has no %s", src, claudeMarketplace)
}

// AddMarketplace fetches a marketplace's list and registers it. It installs
// nothing.
func (s Store) AddMarketplace(ctx context.Context, arg, cwd string) (*Marketplace, error) {
	src, err := ParseSource(arg, cwd)
	if err != nil {
		return nil, err
	}
	m, data, commit, err := s.fetchMarketplace(ctx, src)
	if err != nil {
		return nil, err
	}
	return m, s.saveMarketplace(ctx, m.Name, src, commit, data, true)
}

func (s Store) saveMarketplace(ctx context.Context, name string, src Source, commit string, data []byte, add bool) error {
	return s.update(ctx, func(st *State) error {
		old, ok := st.Marketplaces[name]
		if ok && !old.Source.sameOrigin(src) {
			return errs.Errorf("a marketplace named %q is already registered from %s", name, old.Source)
		}
		if !ok && !add {
			return errs.Errorf("no marketplace %q", name)
		}
		if err := os.MkdirAll(filepath.Dir(s.marketplacePath(name)), 0o700); err != nil {
			return err
		}
		if err := disk.Replace(s.marketplacePath(name), data, 0o600); err != nil {
			return err
		}
		st.Marketplaces[name] = MarketplaceRecord{Source: src, Commit: commit, UpdatedAt: time.Now().UTC().Truncate(time.Second)}
		return nil
	})
}

// UpdateMarketplace fetches a registered marketplace's list again. Installed
// plugins stay as they are.
func (s Store) UpdateMarketplace(ctx context.Context, name string) error {
	st, err := s.State()
	if err != nil {
		return err
	}
	r, ok := st.Marketplaces[name]
	if !ok {
		return errs.Errorf("no marketplace %q", Clean(name))
	}
	m, data, commit, err := s.fetchMarketplace(ctx, r.Source)
	if err != nil {
		return err
	}
	if m.Name != name {
		return errs.Errorf("the marketplace %q now calls itself %q; remove it and add it again", name, Clean(m.Name))
	}
	return s.saveMarketplace(ctx, name, r.Source, commit, data, false)
}

// RemoveMarketplace forgets a marketplace none of whose plugins is installed.
func (s Store) RemoveMarketplace(ctx context.Context, name string) error {
	return s.update(ctx, func(st *State) error {
		if _, ok := st.Marketplaces[name]; !ok {
			return errs.Errorf("no marketplace %q", Clean(name))
		}
		var used []string
		for _, id := range sortedKeys(st.Plugins) {
			if strings.HasSuffix(id, "@"+name) {
				used = append(used, id)
			}
		}
		if len(used) > 0 {
			return errs.Errorf("uninstall its plugins first: %s", strings.Join(used, ", "))
		}
		delete(st.Marketplaces, name)
		return os.Remove(s.marketplacePath(name))
	})
}

// fromMarketplace resolves an entry to a source and the entry's own fields.
func (s Store) fromMarketplace(st *State, name, market string) (Source, json.RawMessage, error) {
	mr, ok := st.Marketplaces[market]
	if !ok {
		return Source{}, nil, errs.Errorf("no marketplace %q; add it with: onlybash plugin marketplace add SOURCE", market)
	}
	if err := s.allowed(mr.Source); err != nil {
		return Source{}, nil, err
	}
	m, err := s.marketplaceFile(market)
	if err != nil {
		return Source{}, nil, err
	}
	e, ok := m.entry(name)
	if !ok {
		return Source{}, nil, errs.Errorf("the marketplace %q does not offer %q", market, name)
	}
	src, err := entrySource(e, m, mr)
	if err != nil {
		return Source{}, nil, errs.Errorf("%s: %w", ID(name, market), err)
	}
	return src, e.raw, nil
}

func entrySource(e Entry, m *Marketplace, mr MarketplaceRecord) (Source, error) {
	inside := func(p string) (Source, error) {
		sub, err := relDir(p)
		if err != nil {
			return Source{}, err
		}
		out := mr.Source
		out.Subdir = sub
		if out.Kind == KindGit { // the commit whose list the person saw
			out.SHA = mr.Commit
		}
		return out, nil
	}
	var p string
	if json.Unmarshal(e.Source, &p) == nil {
		if !strings.HasPrefix(p, "./") && p != "." {
			if m.Metadata.PluginRoot == "" || strings.ContainsAny(p, `/\`) || p == "" {
				return Source{}, errs.Errorf("source %q must start with ./", Clean(p))
			}
			p = "./" + strings.TrimSuffix(strings.TrimPrefix(m.Metadata.PluginRoot, "./"), "/") + "/" + p
		}
		return inside(p)
	}
	var o struct {
		Source, Repo, URL, Path, Ref, SHA string
	}
	if err := json.Unmarshal(e.Source, &o); err != nil {
		return Source{}, errors.New("unreadable source")
	}
	loc := o.URL
	switch o.Source {
	case "local":
		return inside(o.Path)
	case "github":
		if !githubRE.MatchString(o.Repo) {
			return Source{}, errs.Errorf("invalid repository %q", Clean(o.Repo))
		}
		loc = o.Repo
	case "url", "git-subdir":
	case "npm", "archive":
		return Source{}, errs.Errorf("source type %q is not supported: OnlyBash fetches plugins with git or from a folder only", o.Source)
	case "command":
		return Source{}, errors.New("source type \"command\" is not supported: it runs a command before you have seen the plugin")
	default:
		return Source{}, errs.Errorf("source type %q is not supported (github, url, git-subdir or a path)", Clean(o.Source))
	}
	if filepath.IsAbs(loc) {
		// A list from elsewhere has no business naming folders here.
		if !mr.Source.local() {
			return Source{}, errors.New("a marketplace from a repository cannot point at a local folder")
		}
	} else {
		u, err := GitURL(loc)
		if err != nil {
			return Source{}, err
		}
		loc = u
	}
	if err := checkRef(o.Ref); err != nil {
		return Source{}, err
	}
	if o.SHA != "" && !shaRE.MatchString(o.SHA) {
		return Source{}, errs.Errorf("invalid sha %q (want the full commit id)", Clean(o.SHA))
	}
	sub := ""
	if o.Source == "git-subdir" {
		var err error
		if sub, err = relDir(o.Path); err != nil {
			return Source{}, err
		}
	}
	return Source{Kind: KindGit, Location: loc, Ref: o.Ref, SHA: o.SHA, Subdir: sub}, nil
}

// Validate checks a folder that holds a plugin, a marketplace or both, and
// returns its problems; nothing is installed.
func Validate(ctx context.Context, dir string) (summary []string, problems []string, err error) {
	t, err := ScanDir(ctx, dir)
	if err != nil {
		return nil, nil, err
	}
	found := false
	for _, f := range []string{claudeMarketplace, codexMarketplace} {
		if !t.has(f) {
			continue
		}
		found = true
		data, err := t.read(f)
		if err != nil {
			return nil, nil, err
		}
		m, err := parseMarketplace(data)
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", f, err))
			continue
		}
		here := MarketplaceRecord{Source: Source{Kind: KindFolder, Location: t.Root}}
		if err := checkMarketplaceName(m.Name, here.Source); err != nil {
			problems = append(problems, f+": "+err.Error())
		}
		entries, bad := m.Entries()
		for _, b := range bad {
			problems = append(problems, f+": "+b)
		}
		for _, e := range entries {
			src, err := entrySource(e, m, here)
			switch {
			case err != nil:
				problems = append(problems, fmt.Sprintf("%s: %s: %v", f, e.Name, err))
			case src.Kind == KindFolder && !t.hasDir(orDot(src.Subdir)):
				problems = append(problems, fmt.Sprintf("%s: %s: no folder %s", f, e.Name, Clean(src.Subdir)))
			}
		}
		summary = append(summary, fmt.Sprintf("Marketplace %s: %d plugins", Clean(m.Name), len(entries)))
	}
	p, err := LoadDir(t, "", "", nil)
	if err != nil {
		return summary, append(problems, err.Error()), nil
	}
	if p.empty() {
		if !found {
			problems = append(problems, "no plugin or marketplace here")
		}
		return summary, problems, nil
	}
	summary = append(summary, "Plugin "+p.Name)
	summary = append(summary, Review(p, t)...)
	return summary, append(problems, p.Problems...), nil
}

func orDot(s string) string {
	if s == "" {
		return "."
	}
	return s
}
