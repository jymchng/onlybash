// Package sshtest is a stand-in for the ssh binary, for tests of SSH hosts
// (PRD-013). The stub is a shell script: it appends its arguments to
// $OB_STUB_LOG, fails like an unreachable host when $OB_STUB_FAIL is set,
// and runs a remote command with sh in a fake remote home
// ($OB_STUB_REMOTE_HOME). For `-L sock:127.0.0.1:port` it runs the test
// binary itself, which must call MaybeServe first thing in TestMain.
package sshtest

import (
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
)

// Script is the stub ssh.
const Script = `#!/bin/sh
echo "$*" >> "$OB_STUB_LOG"
if [ -n "$OB_STUB_FAIL" ]; then echo "ssh: connect to host box port 22: Connection refused" >&2; exit 255; fi
fwd=""; last=""
while [ $# -gt 0 ]; do
  case "$1" in
    -O) exit 0 ;;
    -o|-p) shift ;;
    -L) shift; fwd="$1" ;;
    -N) ;;
    *) last="$1" ;;
  esac
  shift
done
if [ -n "$fwd" ]; then OB_SSH_STUB=1 exec "$OB_STUB_EXE" "$fwd"; fi
HOME="$OB_STUB_REMOTE_HOME" PATH=/usr/bin:/bin exec sh -c "$last"
`

// Write puts the stub in dir and returns its path. The caller sets
// OB_STUB_EXE (the test binary), OB_STUB_LOG and OB_STUB_REMOTE_HOME.
func Write(dir string) (string, error) {
	p := filepath.Join(dir, "ssh")
	return p, os.WriteFile(p, []byte(Script), 0o755)
}

// MaybeServe serves a forward and exits when this process is the stub's
// `-L` helper; otherwise it returns.
func MaybeServe() {
	if os.Getenv("OB_SSH_STUB") == "1" {
		os.Exit(forward(os.Args[len(os.Args)-1]))
	}
}

func forward(spec string) int {
	i := strings.Index(spec, ":")
	if i < 0 {
		return 255
	}
	sock, target := spec[:i], spec[i+1:]
	_ = os.Remove(sock)
	l, err := net.Listen("unix", sock)
	if err != nil {
		fmt.Fprintln(os.Stderr, "stub -L:", err)
		return 255
	}
	go func() {
		ch := make(chan os.Signal, 1)
		signal.Notify(ch, syscall.SIGTERM, syscall.SIGINT)
		<-ch
		_ = l.Close()
		os.Exit(0)
	}()
	for {
		c, err := l.Accept()
		if err != nil {
			return 0
		}
		go func() {
			defer c.Close()
			network := "tcp"
			if strings.HasPrefix(target, "/") {
				network = "unix"
			}
			up, err := net.Dial(network, target)
			if err != nil {
				return
			}
			defer up.Close()
			go func() { _, _ = io.Copy(up, c) }()
			_, _ = io.Copy(c, up)
		}()
	}
}
