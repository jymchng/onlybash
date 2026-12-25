package memory

import (
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestRulePatterns(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	for _, c := range []struct {
		pattern, yes, no string // names, separated by spaces
	}{
		// The table of the documentation.
		{"**/*.ts", "a.ts src/a.ts src/b/a.ts", "a.tsx"},
		{"src/**/*", "src/a src/b/c.go", "a lib/src/a"},
		{"*.md", "a.md docs/b/a.md", "a.mdx"},
		{"/*.md", "a.md", "docs/a.md"},
		{"src/components/*.tsx", "src/components/a.tsx", "src/components/b/a.tsx x/src/components/a.tsx"},
		{"src/*.{ts,tsx}", "src/a.ts src/a.tsx", "src/a.js src/b/a.ts"},
		{"{a,b{c,d}}/*.{go,mod}", "a/x.go bc/x.mod bd/x.go", "b/x.go bcd/x.go"},
		{"src/**", "src/a src/b/c", "srcs/a"},
		{"**/test/**/x.go", "test/x.go a/test/b/c/x.go", "a/x.go"},
		{"./src/[ab].go", "src/a.go", "src/c.go"},
		{"src/[!ab].go", "src/c.go", "src/a.go"},
		{`photos \[2024/**`, "photos\u0020[2024/a", ""},
		{"photos [2024/**", "", "photos\u0020[2024/a"},
		{"{a}.go", "{a}.go", "a.go"},
	} {
		if strings.Contains(c.pattern, `\`) && runtime.GOOS == "windows" {
			continue
		}
		split := func(s string) []string {
			if strings.HasPrefix(s, "photos") {
				return []string{s}
			}
			return strings.Fields(s)
		}
		for _, name := range split(c.yes) {
			if !matches(base, []string{"none", c.pattern}, filepath.Join(base, name)) {
				t.Errorf("%s does not name %s", c.pattern, name)
			}
		}
		for _, name := range split(c.no) {
			if matches(base, []string{c.pattern}, filepath.Join(base, name)) {
				t.Errorf("%s names %s", c.pattern, name)
			}
		}
	}
	if matches(base, []string{"**"}, filepath.Join(filepath.Dir(base), "x")) {
		t.Error("a file outside the folder of the rule")
	}
	// The groups of one rule share a budget; a pattern beyond it is not expanded.
	many := "{" + strings.Repeat("a,", 600) + "b}.go"
	for want, globs := range map[bool][]string{true: {many, "x{a,b}.go"}, false: {many, many + "x", "b{c,d}.go", many}} {
		name := map[bool]string{true: "xb.go", false: "b.gox"}[want]
		if matches(base, globs, filepath.Join(base, name)) != want {
			t.Errorf("%s: want %v", name, want)
		}
	}
	// A pattern of a stranger's repository takes no long time.
	huge := strings.Repeat("{a,b}", 200) + strings.Repeat("**/*a*/", 200)
	if matches(base, []string{huge}, filepath.Join(base, strings.Repeat("a/", 200)+"b")) {
		t.Error("the huge pattern matches")
	}
}

func TestInstructionsForAFile(t *testing.T) {
	home, root := homeDir(t), realDir(t)
	gitIn(t, root, "init", "-q")
	writeFiles(t, home, map[string]string{".claude/rules/go.md": "---\npaths: \"*.go\"\n---\nmine"})
	writeFiles(t, root, map[string]string{
		"CLAUDE.md":                          "root",
		".claude/rules/web.md":               "---\npaths: app/web/**, app/{x,y}/*.ts\n---\nweb",
		"app/.onlybash/rules/ts.md":          "---\npaths: [\"web/*.ts\"]\n---\nts",
		"app/web/CLAUDE.md":                  "web files",
		"app/web/CLAUDE.local.md":            "local",
		"app/web/.claude/rules/all.md":       "always",
		"app/web/.claude/rules/some.md":      "---\npaths: \"/*.ts\"\n---\nsome",
		"app/web/deep/AGENTS.md":             "deep",
		"app/web/deep/a.ts":                  "",
		"app/web/a.ts":                       "",
		"app/web/node_modules/lib/CLAUDE.md": "others",
		"app/web/node_modules/lib/a.ts":      "",
		"app/web/other/CLAUDE.md":            "another repository",
		"app/web/other/a.go":                 "",
		"app/web/other/.git/HEAD":            "x",
		"app/x/a.ts":                         "",
	})
	index := indexOf(t, filepath.Join(root, "app"))
	for name, want := range map[string][]string{
		"app/web/a.ts":                  {"ts.md", "web.md", "web/CLAUDE.md", "all.md", "CLAUDE.local.md", "some.md"},
		"app/web/deep/a.ts":             {"web.md", "web/CLAUDE.md", "all.md", "CLAUDE.local.md", "deep/AGENTS.md"},
		"app/web/CLAUDE.md":             {"web.md", "all.md", "CLAUDE.local.md"},
		"app/x/a.ts":                    {"web.md"},
		"app/web/node_modules/lib/a.ts": {"web.md", "web/CLAUDE.md", "all.md", "CLAUDE.local.md"},
		"app/web/other/a.go":            {"go.md", "web.md", "web/CLAUDE.md", "all.md", "CLAUDE.local.md"},
		"b.go":                          nil, // above the start folder: not where the person's rules count from
	} {
		var got []string
		for _, s := range index.For(t.Context(), filepath.Join(root, filepath.FromSlash(name)), "") {
			got = append(got, filepath.ToSlash(s.File.Path()))
			if (s.Reason == ReasonGlob) != (len(s.Globs) > 0) {
				t.Errorf("%s: %+v", name, s)
			}
		}
		if len(got) != len(want) || !slices.EqualFunc(got, want, strings.HasSuffix) {
			t.Errorf("%s:\n%s\nwant %v", name, strings.Join(got, "\n"), want)
		}
	}
}
