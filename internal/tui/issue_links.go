package tui

import (
	"context"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/envvar"
)

// In an answer owner/repo#123 is a link to the issue, on the host of the
// folder's git remote (card #434). mdInline finds the references, so none is
// in code, and puts mdRefPen before them. The addresses come in at the very
// end: the filter before it lets no link through, whoever wrote it.

// mdRefPen marks a reference. As a style it changes nothing.
const mdRefPen = "\x1b[54m"

// issueRef is where the reference that starts at s[i] ends, 0 for none.
func issueRef(s string, i int) int {
	b := i
	for b > 0 && s[b-1] == '_' { // the mark before _a/b#1_
		b--
	}
	if b > 0 && s[b-1] < 0x80 && (mdAlnum(s[b-1]) || mdIn("./#@:~\\-&?=%+", s[b-1])) {
		return 0
	}
	word := func(from, most int, more string) int {
		j := from
		for j < len(s) && j-from <= most && s[j] < 0x80 && (mdAlnum(s[j]) || mdIn(more, s[j])) {
			j++
		}
		if j-from > most || j == from {
			return len(s)
		}
		return j
	}
	slash := word(i, 60, "-_")
	if slash == len(s) || s[slash] != '/' || s[i] == '-' || s[i] == '_' {
		return 0
	}
	hash := word(slash+1, 100, "-_.")
	if hash == len(s) || s[hash] != '#' || s[slash+1:hash] == "." || s[slash+1:hash] == ".." {
		return 0
	}
	end := hash + 1
	for end < len(s) && s[end] >= '0' && s[end] <= '9' {
		end++
	}
	if end == hash+1 || end > hash+11 || s[hash+1] == '0' {
		return 0
	}
	if end < len(s) && s[end] < 0x80 {
		if mdAlnum(s[end]) || mdIn("_-./#", s[end]) && end+1 < len(s) && s[end+1] < 0x80 && mdAlnum(s[end+1]) {
			return 0
		}
	}
	return end
}

// linkIssues makes links of the references on the screen.
func (m *model) linkIssues(screen string) string {
	host := m.status.host
	if host == "" || !strings.Contains(screen, mdRefPen) {
		return screen
	}
	issues := "/issues/"
	if host == "gitlab.com" {
		issues = "/-/issues/"
	}
	pen := pensOf(m.styles).of(mdURL | mdUnder)
	parts := strings.Split(screen, mdRefPen)
	for i, p := range parts[1:] {
		ref, rest, ok := strings.Cut(p, "\x1b[0m")
		if !ok || issueRef(ref, 0) != len(ref) || ref == "" {
			continue
		}
		name, n, _ := strings.Cut(ref, "#")
		parts[i+1] = "\x1b]8;;https://" + host + "/" + name + issues + n + "\x1b\\" + pen + ref + "\x1b]8;;\x1b\\\x1b[0m" + rest
	}
	return strings.Join(parts, "")
}

// issueHost is the host of a git remote where owner/repo/issues/123 is an
// issue: GitHub's, that of a GitHub Enterprise or gitlab.com. "" is any other.
func issueHost(remote string) string {
	host, _ := repoOf(remote)["host"].(string)
	switch host = strings.ToLower(host); host {
	case "ssh.github.com", "altssh.gitlab.com": // SSH on port 443
		_, host, _ = strings.Cut(host, ".")
	case "bitbucket.org", "codeberg.org", "gitea.com":
		return ""
	}
	if !strings.Contains(host, ".") || strings.Trim(host, "abcdefghijklmnopqrstuvwxyz0123456789.-") != "" ||
		strings.ContainsFunc(host, func(r rune) bool { return r <= ' ' || r > '~' }) {
		return "" // a name of the person's own in ~/.ssh/config, or none
	}
	return host
}

// showsLinks reports whether the terminal is known to show links. tmux and
// screen may keep them from it.
func showsLinks(getenv func(string) string) bool {
	switch strings.ToLower(getenv("FORCE_HYPERLINK")) {
	case "":
	case "0", "false", "no", "off":
		return false
	default:
		return true
	}
	if getenv("TMUX") != "" || getenv("STY") != "" {
		return false
	}
	switch getenv("TERM") {
	case "xterm-kitty", "xterm-ghostty", "alacritty":
		return true
	}
	switch getenv("TERM_PROGRAM") {
	case "iTerm.app", "WezTerm", "vscode", "ghostty", "WarpTerminal", "zed":
		return true
	case "":
		vte, _ := strconv.Atoi(getenv("VTE_VERSION"))
		return vte > 5000 || getenv("WT_SESSION") != ""
	}
	return false
}

// surroundingsMsg is what the system and the folder say, once at the start.
type surroundingsMsg struct {
	host  string
	still bool
}

// askSurroundings asks for them beside the start, not in it. Git reads the
// folder's configuration: only a folder the person trusts is asked.
func (m *model) askSurroundings() tea.Cmd {
	links := showsLinks(envvar.Get) && !m.opts.RemoteServer && !m.styles.plain && m.opts.ScreenReader == ""
	return func() tea.Msg {
		msg := surroundingsMsg{still: systemStill(runtime.GOOS, os.Getenv)}
		if dir, err := os.Getwd(); links && err == nil && config.TrustedRepository(dir) {
			msg.host = issueHost(said("git", "-C", dir, "remote", "get-url", "origin"))
		}
		return msg
	}
}

// systemStill reports whether the desktop asks for less motion.
func systemStill(goos string, getenv func(string) string) bool {
	switch {
	case goos == "darwin":
		return said("defaults", "read", "com.apple.universalaccess", "reduceMotion") == "1"
	case strings.Contains(getenv("XDG_CURRENT_DESKTOP"), "GNOME") && goos != "windows":
		return said("gsettings", "get", "org.gnome.desktop.interface", "enable-animations") == "false"
	}
	return false
}

// said is what a program prints, "" when it fails or takes long.
func said(name string, args ...string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// followMotion holds the animations still when the setting says so, or without
// one when the system does.
func (m *model) followMotion() {
	m.opts.ReduceMotion = m.status.still
	if s := m.opts.Screen; s != nil && s.PrefersReducedMotion != nil {
		m.opts.ReduceMotion = *s.PrefersReducedMotion
	}
}
