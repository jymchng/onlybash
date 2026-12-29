package sandbox

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/errs"
)

// boundPrelude goes before a bound command. Its input is a pipe that this
// process keeps open: when that ends, by whatever death, a helper in the
// background reads the end of the pipe and kills the command's process group.
// The command itself reads from /dev/null.
const boundPrelude = "exec 3<&0 </dev/null; (read -r _ <&3; kill -9 -$$) >/dev/null 2>&1 & exec 3<&-;\n"

// lastPrelude is boundPrelude for NotAfterUs: a line in the pipe says that the
// command ended by itself, and then nothing is killed. The helper is no child
// of the command's shell, whose wait would never end.
const lastPrelude = "exec 3<&0 </dev/null; ( (read -r _ <&3 || kill -9 -$$) >/dev/null 2>&1 & ); exec 3<&-;\n"

// notAfterUs reports whether req's command gets lastPrelude.
func (req ExecRequest) notAfterUs(path string) bool {
	return req.NotAfterUs && !req.Bound && req.Stdin == "" && runtime.GOOS != "windows" && posix(path)
}

func posix(path string) bool {
	return slices.Contains([]string{"sh", "bash", "dash", "zsh", "ksh", "ash"}, shellName(path))
}

func shellName(path string) string {
	return strings.TrimSuffix(strings.ToLower(filepath.Base(path)), ".exe")
}

// bindLast is bind for NotAfterUs.
func bindLast(cmd *exec.Cmd) (release func(), err error) {
	r, w, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	cmd.Stdin = r
	return func() { _, _ = w.WriteString("\n"); _, _ = r.Close(), w.Close() }, nil
}

// bind gives cmd that pipe; the caller calls release when cmd has ended.
func bind(cmd *exec.Cmd, path string) (release func(), err error) {
	if !posix(path) {
		return nil, errs.Errorf("%s cannot end a command with OnlyBash, a POSIX shell can: %w", shellName(path), ErrUnavailable)
	}
	r, w, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	cmd.Stdin = r
	return func() { _, _ = r.Close(), w.Close() }, nil
}

// addPath puts folders at the end of the PATH in env. One that is not
// absolute, or that would read as two, is left out.
func addPath(env, dirs []string) {
	for i, kv := range env {
		name, value, _ := strings.Cut(kv, "=")
		if envKey(name) != "PATH" {
			continue
		}
		for _, d := range dirs {
			if filepath.IsAbs(d) && !strings.ContainsRune(d, os.PathListSeparator) {
				value += string(os.PathListSeparator) + d
			}
		}
		env[i] = name + "=" + value
	}
}
