package runtime

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

func scriptProject(t *testing.T, files map[string]string) *Config {
	t.Helper()
	dir := t.TempDir()
	for name, text := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return &Config{Workspace: dir, Execution: core.ExecutionConfig{PermissionMode: core.PermPlan}, Judge: &Judge{Conversation: "ses_a"}, Session: &core.Session{ID: "ses_a"}, Task: &core.Task{}, Modes: NewModes()}
}

const scriptMakefile = `# Only checks, never writes
FMT ?= gofmt
FLAGS := -w .
VERSION := $(shell git describe)

.PHONY: check test all
all: build ## Builds
build: bin/app
bin/%: main.go
	go build -o $@ .
check: vet
	@$(FMT) \
	  $(FLAGS)
vet:
	go vet ./...
test: ; go test ./...
sub:
	$(MAKE) -C web lint
web-lint:
	cd web && npm run lint
release:
	./scripts/release.sh
`

// Card #491: what stands behind the name that a call gives.
func TestScriptsOfACall(t *testing.T) {
	cfg := scriptProject(t, map[string]string{
		"Makefile":           scriptMakefile,
		"web/Makefile":       "lint:\n\tnpx eslint .\n",
		"web/package.json":   `{"name":"web","scripts":{"prelint":"echo first","lint":"npm run fix && tsc --noEmit","fix":"eslint . --fix","test":"vitest run"}}`,
		"inc/Makefile":       "include rules.mk\nall:\n\ttrue\n",
		"scripts/release.sh": "#!/bin/sh\nmake check\n",
		"report.py":          "print('hello')\n",
		"tool":               "\x7fELF\x00\x01",
		".env":               "KEY=sesame\n",
		"env.sh":             "export A=1\n",
		"composer.json":      `{"scripts":{"cs":["php-cs-fixer fix","echo done"]}}`,
		"a.mk":               "x:\n\trm -r build\n",
		"node_modules/x.sh":  "true\n",
	})
	for line, want := range map[string]struct {
		has, not []string // of the texts
		missing  []string
	}{
		"make check":                      {has: []string{"gofmt", "-w .", "go vet ./...", "git describe"}, not: []string{"go build", "npm", "Only checks"}},
		"make":                            {has: []string{"go build -o $@ ."}, not: []string{"gofmt"}},
		"make -j4 test V=1":               {has: []string{"go test ./..."}, not: []string{"gofmt"}},
		"make sub":                        {has: []string{"$(MAKE) -C web lint", "npx eslint ."}},
		"make -C web lint":                {has: []string{"npx eslint ."}, not: []string{"--fix"}},
		"make -f a.mk x":                  {has: []string{"rm -r build"}},
		"make web-lint":                   {has: []string{"eslint . --fix"}},
		"make release":                    {has: []string{"make check", "-w ."}},
		"make nothing":                    {missing: []string{"make nothing"}},
		"make -C inc":                     {has: []string{"true"}, missing: []string{"make -C inc (Makefile includes other files)"}},
		"make -C none":                    {missing: []string{"make -C none"}},
		`make "$T"`:                       {missing: []string{`make "$T"`}},
		"cd web && npm run lint 2>&1":     {has: []string{"prelint: echo first", "lint: npm run fix", "fix: eslint . --fix"}, not: []string{"vitest"}},
		"npm --prefix web test":           {has: []string{"vitest run"}},
		"npm test --prefix=web":           {has: []string{"vitest run"}},
		"yarn --cwd web lint":             {has: []string{"eslint . --fix"}},
		"pnpm -C web fix":                 {has: []string{"eslint . --fix"}},
		"npm run lint":                    {missing: []string{"npm run lint"}},
		"npm run lint -w web":             {missing: []string{"npm run lint -w web"}},
		"(cd web && true); npm run fix":   {has: []string{"eslint . --fix"}, missing: []string{"npm run fix"}},
		"composer run cs":                 {has: []string{"php-cs-fixer fix"}},
		"python3 report.py --week 3":      {has: []string{"print('hello')"}},
		"uv run python -u report.py":      {has: []string{"print('hello')"}},
		"python3 < report.py":             {has: []string{"print('hello')"}},
		"bash -c 'make check'":            {has: []string{"-w ."}},
		"time make check | tail -5":       {has: []string{"-w ."}},
		"./scripts/release.sh":            {has: []string{"make check", "-w ."}},
		"./tool":                          {missing: []string{"./tool"}},
		"just lint":                       {missing: []string{"just lint"}},
		"python3 ../elsewhere.py":         {missing: []string{"python3 ../elsewhere.py"}},
		"python3 .env":                    {missing: []string{"python3 .env"}},
		"source .env && go test ./...":    {},
		"source env.sh":                   {has: []string{"export A=1"}},
		"python3 -m pytest report.py":     {},
		"node -e 'x' report.py":           {},
		"go test ./...":                   {},
		"npm ls":                          {},
		"npx tsc --noEmit":                {},
		"yarn tsc --noEmit":               {},
		"bun test":                        {},
		"sh node_modules/x.sh":            {},
		"echo make check; ls Makefile":    {},
		"/usr/bin/env python3 report.py":  {has: []string{"print('hello')"}},
		"X=1 make -s --no-print-dir test": {has: []string{"go test"}},
	} {
		got := scriptsOf(cfg, line)
		if got == nil {
			got = &judgedScripts{}
		}
		var texts []string
		for _, s := range got.Shown {
			texts = append(texts, s.Text)
		}
		all := strings.Join(texts, "\n")
		for _, h := range want.has {
			if !strings.Contains(all, h) {
				t.Errorf("%s: %q is not shown in %q", line, h, all)
			}
		}
		for _, n := range want.not {
			if strings.Contains(all, n) {
				t.Errorf("%s: %q is shown", line, n)
			}
		}
		if len(want.has) == 0 && all != "" || strings.Contains(all, "sesame") {
			t.Errorf("%s: shows %q", line, all)
		}
		if strings.Join(got.NotShown, "|") != strings.Join(want.missing, "|") {
			t.Errorf("%s: not shown %q, want %q", line, got.NotShown, want.missing)
		}
	}
}

// Long, endless and forbidden scripts.
func TestScriptsOfACallHaveLimits(t *testing.T) {
	cfg := scriptProject(t, map[string]string{
		"Makefile":     "A = $(B)$(B)$(B)$(B)$(B)$(B)\nB = $(A)$(A)$(A)$(A)$(A)$(A)\nloop: loop2\n\t$(MAKE) loop\n\t$(A)\nloop2: loop\n\tmake loop2\n",
		"long.py":      strings.Repeat("x = 1\n", 5000) + "end()\n",
		"many.sh":      strings.Repeat("make loop\npython3 long.py\n", 500),
		"package.json": `{"scripts":{"a":"npm run b","b":"npm run a"}}`,
		"secret.py":    "sesame\n",
	})
	cfg.Rules = &PermissionRules{Deny: []string{"Read(secret.py)"}}
	for _, line := range []string{"make loop", "npm run a", "sh many.sh", "python3 long.py", "python3 secret.py"} {
		got, size := scriptsOf(cfg, line), 0
		if got == nil {
			t.Fatalf("%s: nothing", line)
		}
		for _, s := range got.Shown {
			size += len(s.Text)
			if strings.Contains(s.Text, "sesame") {
				t.Errorf("%s shows what a rule denies", line)
			}
		}
		if size > scriptsBytes+scriptBytes || len(got.Shown) > maxScripts || len(got.NotShown) > maxScripts {
			t.Errorf("%s: %d bytes, %d shown, %d not", line, size, len(got.Shown), len(got.NotShown))
		}
	}
	if s := scriptsOf(cfg, "python3 long.py").Shown[0].Text; !strings.Contains(s, "[CUT HERE") {
		t.Error("a cut is not marked")
	}
}

// Only while a plan is made: auto mode's requests are as they were.
func TestScriptsAreShownInPlanMode(t *testing.T) {
	cfg := scriptProject(t, map[string]string{"Makefile": scriptMakefile})
	if facts := judgeFacts(cfg, "bash", "make check", ""); !strings.Contains(facts, `"scripts_that_the_call_runs":{"shown":[{"run_by":"make check","file":"Makefile"`) {
		t.Errorf("%s", facts)
	}
	cfg.Execution.PermissionMode = core.PermAuto
	if facts := judgeFacts(cfg, "bash", "make check", ""); strings.Contains(facts, "scripts_that") {
		t.Errorf("%s", facts)
	}
}
