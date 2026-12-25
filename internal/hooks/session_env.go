package hooks

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/lazyregexp"
	"github.com/jymchng/onlybash/internal/sandbox"
)

// A hook of envEvents gets a file as CLAUDE_ENV_FILE. The shell code it writes
// there runs before each later command of the conversation, as in Claude Code.
// Each hook has a file of its own: running again replaces what it wrote, and a
// hook that is no longer approved has no say.

// envEvents are in the order in which their files run.
var envEvents = []string{Setup, SessionStart, CwdChanged, FileChanged}

// LeaveFolder forgets what CwdChanged and FileChanged hooks wrote: it is about
// the folder that the conversation leaves.
func (r *Runner) LeaveFolder() {
	files, _ := os.ReadDir(r.EnvDir)
	for _, f := range files {
		if r.EnvDir != "" && (strings.HasPrefix(f.Name(), "2-") || strings.HasPrefix(f.Name(), "3-")) {
			if err := os.Remove(filepath.Join(r.EnvDir, f.Name())); err != nil {
				slog.Warn("a hook's variables for the last folder stay", "err", err)
			}
		}
	}
}

// envMost is the most shell code that is taken from all files together.
const envMost = 64 << 10

// envPrefix begins the name of the hook's files, "" for one without.
func envPrefix(src *Source, at int, h *Handler) string {
	for i, event := range envEvents {
		if h.Event == event && (h.Type == "" || h.Type == "command") && h.Shell == "" {
			sum := sha256.Sum256(encode([]any{src.Path, src.Plugin, h.Matcher, h.Command, h.hasArgs, h.Args}))
			return strconv.Itoa(i) + "-" + hex.EncodeToString(sum[:6]) + "-" + strconv.Itoa(at)
		}
	}
	return ""
}

// envFile makes the empty file that a hook may write to, "" for none.
func (r *Runner) envFile(j *job, req *Request) string {
	name := envPrefix(j.src, j.at, &j.h)
	if name == "" || r.EnvDir == "" {
		return ""
	}
	if path, _ := req.More["file_path"].(string); path != "" { // each changed file's variables stay
		sum := sha256.Sum256([]byte(path))
		name += "-" + hex.EncodeToString(sum[:6])
	}
	path := filepath.Join(r.EnvDir, name+".sh")
	err := os.MkdirAll(r.EnvDir, 0o700)
	if err == nil {
		err = os.WriteFile(path, nil, 0o600)
	}
	if err != nil {
		slog.Warn("no CLAUDE_ENV_FILE for a hook", "event", j.h.Event, "err", err)
		return ""
	}
	return path
}

// SessionEnv is the shell code that goes before each command of the
// conversation, "" for none. The code may set anything but what the checks of
// commands rely on: the folder, the home folder and OnlyBash's own variables.
func (r *Runner) SessionEnv() string {
	files, err := os.ReadDir(r.EnvDir)
	if r.EnvDir == "" || err != nil || len(files) == 0 {
		return ""
	}
	order := map[string]int{} // of the approved hooks: by event, then as they are configured
	for i := range r.set.Sources {
		src := &r.set.Sources[i]
		for at := range src.Handlers {
			if h := &src.Handlers[at]; src.Status == StatusApproved && h.State == "" {
				order[envPrefix(src, at, h)] = len(order) + 1
			}
		}
	}
	place := func(f os.DirEntry) (event string, at int) {
		parts := strings.Split(strings.TrimSuffix(f.Name(), ".sh"), "-")
		return parts[0], order[strings.Join(parts[:min(3, len(parts))], "-")]
	}
	slices.SortStableFunc(files, func(a, b os.DirEntry) int { // a hook's own files stay sorted by name
		ae, an := place(a)
		be, bn := place(b)
		return cmp.Or(cmp.Compare(ae, be), cmp.Compare(an, bn))
	})
	var code strings.Builder
	for _, f := range files {
		if _, at := place(f); at == 0 {
			continue
		}
		text := readSome(filepath.Join(r.EnvDir, f.Name()), envMost-code.Len())
		if text == nil {
			slog.Warn("what a hook wrote to CLAUDE_ENV_FILE is left out: together it is over 64 KiB, or cannot be read", "file", f.Name())
			continue
		}
		if s := strings.TrimSpace(string(text)); s != "" {
			code.WriteString(plainShell(s) + "\n")
		}
	}
	if code.Len() == 0 {
		return ""
	}
	return aroundEnv(code.String())
}

var (
	assigned  = lazyregexp.New(`(?m)(?:^|[;&{(])[ \t]*(?:export[ \t]+|declare -x[ \t]+)?([A-Za-z_][A-Za-z0-9_]*)=("[^"\n]*"|'[^'\n]*'|[^\s;&]*)|(?:^|[;&{(])[ \t]*unset[ \t]+([A-Za-z_][A-Za-z0-9_]*)`)
	toldOfEnv sync.Map // what leftOut has said, by file
)

// leftOut names the variables in a hook's file that it cannot change, the
// first time it writes them. A full list of the environment, which has them as
// they are, is no reason to say so.
func (r *Runner) leftOut(file string) string {
	if file == "" {
		return ""
	}
	var names []string
	for _, m := range assigned.FindAllStringSubmatch(string(readSome(file, envMost)), -1) {
		name := m[1] + m[3]
		if m[1] != "" && strings.Trim(m[2], `"'`) == os.Getenv(name) || !slices.Contains(envKept, name) || slices.Contains(names, name) {
			continue
		}
		names = append(names, name)
	}
	if len(names) == 0 {
		return ""
	}
	said := strings.Join(names, ", ")
	if before, ok := toldOfEnv.Swap(file, said); ok && before == said {
		return ""
	}
	return said + " in CLAUDE_ENV_FILE is left out: a hook cannot change it"
}

// readSome is a file of at most n bytes, else nil.
func readSome(path string, n int) []byte {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	text, err := io.ReadAll(io.LimitReader(f, int64(n)+1))
	if err != nil || len(text) > n {
		return nil
	}
	return text
}

// envKept are the variables that the code cannot change.
var envKept = []string{"HOME", "ONLYBASH_HOME", "ONLYBASH_CONFIG_DIR", "ONLYBASH_MANAGED_SETTINGS",
	envvar.SkipCriticalRm, envvar.SkipMountedRm, sandbox.InCommand}

// aroundEnv runs code, which may be broken, so that the command after it runs
// all the same and finds what envKept names as it was.
func aroundEnv(code string) string {
	var before, after strings.Builder
	before.WriteString("__ob_pwd=$PWD; ")
	for i, name := range envKept {
		n := "__ob_" + strconv.Itoa(i)
		before.WriteString(n + "=${" + name + "-}; ")
		after.WriteString("if [ -n \"$" + n + "\" ]; then export " + name + "=\"$" + n + "\"; else unset " + name + "; fi; unset " + n + "; ")
	}
	return before.String() + "command eval '" + strings.ReplaceAll(code, "'", `'\''`) + "'; " + after.String() + "cd \"$__ob_pwd\"; unset __ob_pwd\n"
}

var (
	declared   = lazyregexp.New(`(?m)^declare -x `)
	ansiQuoted = lazyregexp.New(`(^|[;\n] *)(export [A-Za-z_][A-Za-z0-9_]*=)\$'((?:[^'\\]|\\(?s:.))*)'`)
	ansiEscape = lazyregexp.New(`\\(x[0-9a-fA-F]{1,2}|u[0-9a-fA-F]{1,4}|[0-7]{1,3}|(?s:.))`)
)

// plainShell writes what bash's export -p and direnv print for /bin/sh, which
// may know neither declare nor $'…'.
func plainShell(code string) string {
	code = declared.ReplaceAllString(code, "export ")
	// Not in one go: the ; after a value begins the next.
	return ansiQuoted.ReplaceAllStringFunc(code, func(m string) string {
		at := strings.Index(m, "$'")
		return m[:at] + "'" + strings.ReplaceAll(unescapeANSI(m[at+2:len(m)-1]), "'", `'\''`) + "'"
	})
}

func unescapeANSI(s string) string {
	return ansiEscape.ReplaceAllStringFunc(s, func(m string) string {
		m = m[1:]
		if i := strings.IndexByte(`abefnrtv\'"?E`, m[0]); i >= 0 {
			return "\a\b\x1b\f\n\r\t\v\\'\"?\x1b"[i : i+1]
		}
		digits, base := m, 8
		if m[0] == 'x' || m[0] == 'u' {
			digits, base = m[1:], 16
		}
		n, err := strconv.ParseUint(digits, base, 32)
		switch {
		case err != nil || digits == "":
			return `\` + m
		case m[0] == 'u':
			return string(rune(n))
		}
		return string([]byte{byte(n)})
	})
}
