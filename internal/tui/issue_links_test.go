package tui

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/config"
)

// linked lists the addresses of the links on a screen, and fails when the text
// of one is not the reference in its address.
func linked(t *testing.T, screen string) (out []string) {
	t.Helper()
	parts := strings.Split(screen, "\x1b]8;;")
	for i := 1; i+1 < len(parts); i += 2 {
		url, text, ok := strings.Cut(parts[i], "\x1b\\")
		if !ok || !strings.HasPrefix(parts[i+1], "\x1b\\") {
			t.Errorf("a link is not closed: %q", parts[i])
		}
		name, n, _ := strings.Cut(stripANSI(text), "#")
		if !strings.HasSuffix(url, "/"+name+"/issues/"+n) && !strings.HasSuffix(url, "/"+name+"/-/issues/"+n) {
			t.Errorf("%q leads to %s", text, url)
		}
		out = append(out, url)
	}
	return out
}

func answerView(host, text string, width int) string {
	m := newModel(styledOpts())
	m.width, m.height, m.status.host = width, 30, host
	m.history = append(m.history, RenderAssistant(&m.opts, text, flowWidth))
	return m.View()
}

// Card #434: owner/repo#123 in an answer opens the issue on the remote's host.
func TestIssueReferencesAreLinks(t *testing.T) {
	const gh = "https://github.com/"
	for text, want := range map[string]string{
		"See owner/repo#123.":                        gh + "owner/repo/issues/123",
		"(a/b#1), a/b#2 c/d.e_f-html#30; *a/b#4*":    gh + "a/b/issues/1 " + gh + "a/b/issues/2 " + gh + "c/d.e_f-html/issues/30 " + gh + "a/b/issues/4",
		"见my-org/hub#7。":                             gh + "my-org/hub/issues/7",
		"- **a/b#5** closes _a/b#6_":                 gh + "a/b/issues/5 " + gh + "a/b/issues/6",
		"| Issue | |\n|--|--|\n| a/b#8 | x |":        gh + "a/b/issues/8",
		"# a/b#9":                                    gh + "a/b/issues/9",
		"#123 and repo#1 and a/b # 1":                "",
		"group/sub/project#1 /a/b#1 ./a/b#1 a/b/c#1": "",
		"`a/b#1` and ``x a/b#2``":                    "",
		"```\na/b#1\n```\n\n    a/b#2":               "",
		"[a/b#1](https://evil.example/x)":            "",
		"https://evil.example/a/b#1 evil.example/a/b#1 evil.example/b#1 x@a/b#1":  "",
		"a/..#1 a/.#1 -a/b#1 a/b#0 a/b#01 a/b#1x a/b#1/2 a/b#1.5 a/b#12345678901": "",
	} {
		view := answerView("github.com", text, 100)
		if got := strings.Join(linked(t, view), " "); got != want {
			t.Errorf("%q: links %q, want %q", text, got, want)
		}
		if off := answerView("", text, 100); strings.Contains(off, "\x1b]8") || ansi.Strip(off) != ansi.Strip(view) {
			t.Errorf("%q: without a host the text is another", text)
		}
	}
	if got := linked(t, answerView("gitlab.com", "a/b#1", 80)); len(got) != 1 || got[0] != "https://gitlab.com/a/b/-/issues/1" {
		t.Errorf("GitLab: %q", got)
	}
	// Cut in two it would lead to another issue.
	if got := linked(t, answerView("github.com", "a-long-owner/a-long-repository#1234", 22)); len(got) > 0 {
		t.Errorf("a part of a reference is a link: %q", got)
	}
	// Nor are there links in a very long answer.
	for text, want := range map[string]int{strings.Repeat("x\n", 900) + "a/b#1": 1, strings.Repeat("x\n", 1000) + "a/b#1": 0, strings.Repeat("long ", 20_001) + "a/b#1": 0} {
		if got := linked(t, answerView("github.com", text, 100)); len(got) != want {
			t.Errorf("%d characters: links %q", len(text), got)
		}
	}
	// What a program prints is no answer.
	m := newModel(styledOpts())
	m.width, m.height, m.status.host = 80, 30, "github.com"
	m.history = append(m.history, mdRefPen+"a/b#1/../x\x1b[0m\n", "  ⎿  a/b#1\n")
	if view := m.View(); strings.Contains(view, "\x1b]8") {
		t.Errorf("links in output: %q", view)
	}
}

func TestIssueHost(t *testing.T) {
	for remote, want := range map[string]string{
		"git@github.com:o/r.git": "github.com", "https://user:pw@GitHub.com/o/r": "github.com", "ssh://git@ssh.github.com:443/o/r": "github.com",
		"https://ghe.example.com/o/r.git": "ghe.example.com", "git@gitlab.com:g/s/r": "gitlab.com",
		"git@bitbucket.org:o/r": "", "https://codeberg.org/o/r": "", "https://gitea.com/o/r": "",
		"git@work-alias:o/r": "", "/srv/git/o/r": "", "": "", "https://x\x1b.com/o/r": "", "git@a b.com:o/r": "",
	} {
		if got := issueHost(remote); got != want {
			t.Errorf("%q: %q, want %q", remote, got, want)
		}
	}
}

func TestTerminalWithLinks(t *testing.T) {
	for env, want := range map[string]bool{
		"": false, "TERM=xterm-256color": false, "TERM=xterm-kitty": true, "TERM_PROGRAM=iTerm.app": true, "TERM_PROGRAM=vscode": true,
		"TERM_PROGRAM=Apple_Terminal": false, "WT_SESSION=x": true, "VTE_VERSION=7600": true, "VTE_VERSION=4800": false,
		"TERM_PROGRAM=WezTerm TMUX=x": false, "TERM=xterm-kitty STY=x": false, "FORCE_HYPERLINK=1 TMUX=x": true,
		"FORCE_HYPERLINK=no TERM=xterm-kitty": false,
	} {
		vars := map[string]string{}
		for _, kv := range strings.Fields(env) {
			k, v, _ := strings.Cut(kv, "=")
			vars[k] = v
		}
		if got := showsLinks(func(k string) string { return vars[k] }); got != want {
			t.Errorf("%s: %v", env, got)
		}
	}
}

// program puts a script called name first in the PATH, which notes each call.
func program(t *testing.T, name, body string) (calls func() int) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("needs a POSIX shell")
	}
	dir := t.TempDir()
	log := filepath.Join(dir, "calls")
	if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\necho x >> '"+log+"'\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return func() int { b, _ := os.ReadFile(log); return len(b) / 2 }
}

// Git is asked once, and only in a folder the person trusts.
func TestSurroundingsAreAskedOnce(t *testing.T) {
	m := statusModel(t, "")
	m.opts.Plain, m.styles = false, newStyles(false)
	t.Setenv("FORCE_HYPERLINK", "1")
	t.Setenv("XDG_CURRENT_DESKTOP", "")
	if out, err := exec.Command("sh", "-c", "git init -q && git remote add origin git@ghe.example.com:o/r.git").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	ask := func() string {
		if next, _ := m.Update(m.askSurroundings()()); next != nil {
			*m = next.(model)
		}
		return m.status.host
	}
	if got := ask(); got != "" {
		t.Errorf("git was asked in a folder that nobody trusts: %q", got)
	}
	dir, _ := os.Getwd()
	q, err := config.AskAboutFolder(dir)
	if err != nil || q == nil || q.Answer(true) != nil {
		t.Fatal(q, err)
	}
	if got := ask(); got != "ghe.example.com" {
		t.Errorf("host %q", got)
	}
	t.Setenv("FORCE_HYPERLINK", "0")
	if got := ask(); got != "" {
		t.Errorf("FORCE_HYPERLINK=0: %q", got)
	}
}

// Without the setting, animations hold still when the system asks for less
// motion; the setting counts more.
func TestMotionFollowsTheSystem(t *testing.T) {
	m := statusModel(t, "")
	t.Setenv("FORCE_HYPERLINK", "0")
	t.Setenv("XDG_CURRENT_DESKTOP", "ubuntu:GNOME")
	name, body := "gsettings", "echo false"
	if runtime.GOOS == "darwin" {
		name, body = "defaults", "echo 1"
	}
	calls := program(t, name, body)
	ask := func() bool {
		next, _ := m.Update(m.askSurroundings()())
		*m = next.(model)
		return m.opts.ReduceMotion
	}
	if !ask() || calls() != 1 {
		t.Fatalf("animations go on (%d calls)", calls())
	}
	frame := m.animFrame
	for range 5 {
		m.advanceAnimation(m.tipStart)
		_ = m.animTick()
		_ = m.View()
	}
	if m.animFrame != frame || calls() != 1 {
		t.Errorf("the sign moves, or frames start programs: %d", calls())
	}
	rows, err := m.configRows()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if r.key == "prefersReducedMotion" && r.now != "on" {
			t.Errorf("/config says %s", r.now)
		}
	}
	set := func(v string) bool {
		if _, err := m.setOne(configPair{"prefersReducedMotion", v}); err != nil {
			t.Fatal(err)
		}
		m.configChanged()
		return m.opts.ReduceMotion
	}
	if set("false") || ask() {
		t.Error("/config does not turn them on again")
	}
	if !set("") {
		t.Error("without the setting the system does not count")
	}
}

func TestSystemThatMoves(t *testing.T) {
	calls := program(t, "gsettings", "echo true")
	gnome := func(string) string { return "GNOME" }
	if systemStill("linux", gnome) || calls() != 1 {
		t.Error("GNOME with animations")
	}
	if systemStill("linux", func(string) string { return "KDE" }) || systemStill("windows", gnome) || calls() != 1 {
		t.Error("another system was asked")
	}
	program(t, "defaults", `[ "$*" = "read com.apple.universalaccess reduceMotion" ] && echo 1`)
	if !systemStill("darwin", gnome) {
		t.Error("macOS")
	}
	program(t, "defaults", "exit 1")
	if systemStill("darwin", gnome) {
		t.Error("macOS without the setting")
	}
}
