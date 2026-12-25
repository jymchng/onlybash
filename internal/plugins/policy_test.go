package plugins

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWhereMarketplacesMayComeFrom(t *testing.T) {
	from := func(s string) Source {
		src, err := ParseSource(s, "/")
		if err != nil {
			t.Fatal(err)
		}
		return src
	}
	folder := Source{Kind: KindFolder, Location: filepath.FromSlash("/opt/approved/x")}
	hub := func(repo, ref string) SourceRule { return SourceRule{Source: "github", Repo: repo, Ref: ref} }
	for _, c := range []struct {
		src     Source
		rule    SourceRule
		allows  bool
		blocked bool
	}{
		{from("acme/plugins"), hub("acme/plugins", ""), true, true},
		{from("acme/plugins"), hub("Acme/plugins", ""), false, true},
		{from("acme/plugins#v2"), hub("acme/plugins", ""), false, true},
		{from("acme/plugins#v2"), hub("acme/plugins", "v2"), true, true},
		{from("acme/plugins"), hub("acme/plugins", "v2"), false, false},
		{from("git@github.com:acme/plugins.git"), hub("acme/*", ""), true, true},
		{from("https://github.com/ACME/plugins"), hub("acme/*", ""), false, true},
		{from("acme-evil/plugins"), hub("acme/*", ""), false, false},
		{from("acme/plugins"), hub("*", ""), false, false},
		{from("acme/plugins"), hub("*/plugins", ""), false, false},
		{from("https://gitlab.example.com/t/p.git"), hub("t/p", ""), false, false},
		{from("https://gitlab.example.com/t/p.git"), SourceRule{Source: "git", URL: "https://gitlab.example.com/t/p.git"}, true, true},
		{from("ssh://git@gitlab.example.com/t/p"), SourceRule{Source: "git", URL: "https://gitlab.example.com/t/p.git"}, false, true},
		{from("https://git.example.com/t/p.git"), SourceRule{Source: "hostPattern", HostPattern: `^git\.example\.com$`}, true, true},
		{from("git@git.example.com:t/p.git"), SourceRule{Source: "hostPattern", HostPattern: `^git\.example\.com$`}, true, true},
		{from("https://git.example.com.evil.org/t/p.git"), SourceRule{Source: "hostPattern", HostPattern: `^git\.example\.com$`}, false, false},
		{folder, SourceRule{Source: "hostPattern", HostPattern: "."}, false, false},
		{folder, SourceRule{Source: "pathPattern", PathPattern: "^/opt/approved/"}, true, true},
		{folder, SourceRule{Source: "directory", Path: filepath.FromSlash("/opt/approved/x")}, true, true},
		{folder, SourceRule{Source: "directory", Path: filepath.FromSlash("/opt/approved")}, false, false},
		{from("acme/plugins"), SourceRule{Source: "skills-dir"}, false, false},
	} {
		allow := SourcePolicy{Listed: true, Allowed: []SourceRule{c.rule}}
		if got := allow.check(c.src) == nil; got != c.allows {
			t.Errorf("%s allowed by %+v: %t", c.src, c.rule, got)
		}
		block := SourcePolicy{Blocked: []SourceRule{c.rule}}
		if got := block.check(c.src) != nil; got != c.blocked {
			t.Errorf("%s blocked by %+v: %t", c.src, c.rule, got)
		}
	}
	if (&SourcePolicy{Listed: true}).check(folder) == nil {
		t.Error("an empty list allows a folder")
	}
	if (&SourcePolicy{Blocked: []SourceRule{{Source: "hostPattern", HostPattern: "("}}}).check(from("a/b")) == nil {
		t.Error("a pattern that cannot be read blocks nothing")
	}
}

// Adding, updating and installing all ask, also for what was added before
// the administrator set a list.
func TestSourcePolicyHolds(t *testing.T) {
	dir := t.TempDir()
	for name, text := range map[string]string{
		".claude-plugin/marketplace.json": `{"name":"team","plugins":[{"name":"app","source":"./app"}]}`,
		"app/commands/go.md":              "Go",
	} {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	ctx, s := context.Background(), Store{Root: t.TempDir()}
	if _, err := s.AddMarketplace(ctx, dir, "/"); err != nil {
		t.Fatal(err)
	}
	s.Policy = func() (*SourcePolicy, error) { return &SourcePolicy{Listed: true, From: "managed.json"}, nil }
	_, add := s.AddMarketplace(ctx, dir, "/")
	_, install := s.Prepare(ctx, "app@team", "/")
	_, direct := s.Prepare(ctx, filepath.Join(dir, "app"), "/")
	for what, err := range map[string]error{"add": add, "update": s.UpdateMarketplace(ctx, "team"), "install": install, "a folder": direct} {
		if err == nil || !strings.Contains(err.Error(), "strictKnownMarketplaces in managed.json") {
			t.Errorf("%s: %v", what, err)
		}
	}
	s.Policy = func() (*SourcePolicy, error) {
		return &SourcePolicy{Listed: true, Allowed: []SourceRule{{Source: "directory", Path: dir}}}, nil
	}
	g, err := s.Prepare(ctx, "app@team", "/")
	if err != nil {
		t.Fatal(err)
	}
	g.Discard()
}
