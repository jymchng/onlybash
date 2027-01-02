package ownshell

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"time"

	"github.com/jymchng/onlybash/internal/sandbox"
	"github.com/jymchng/onlybash/internal/shell"
)

// Exec runs command in shell sh until it ends or stop is closed, which ends
// all that it started too. It has no input.
func Exec(sh, command, dir string, env []string, stdout, stderr io.Writer, stop <-chan struct{}) End {
	cmd := shell.Command(context.Background(), sh, command)
	cmd.Dir, cmd.Env = dir, env
	cmd.Stdout, cmd.Stderr = stdout, stderr
	sandbox.KillAll(cmd) // a group of its own: a stop would end the shell and leave what it runs
	if runtime.GOOS != "windows" {
		cmd.WaitDelay = 0 // "server &" may go on
	}
	var end End
	over, err := sandbox.Start(cmd)
	if err == nil {
		ended := make(chan error, 1)
		go func() { ended <- cmd.Wait(); over() }()
		select {
		case err = <-ended:
		case <-stop:
			end.Stopped = true
			_ = sandbox.KillGroup(cmd.Process.Pid)
			select {
			case <-ended:
			case <-time.After(time.Second): // something left the group and holds the output open
			}
		}
	}
	var exit *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &exit):
		end.Code = exit.ExitCode()
	default:
		end.Error = err.Error()
	}
	return end
}

const (
	lookEvery = 100 * time.Millisecond
	// Without an owner for so many looks in a row the command ends; the keeper
	// itself holds the lock for an instant at each, and an offer takes a request.
	looksAlone   = 15
	looksOffered = 300
)

// recordMost bounds the record: a server may print for days.
var recordMost int64 = 64 << 20

// Main is the keeper: it runs the command of the folder args[0].
func Main(args []string) int {
	if len(args) != 1 || !filepath.IsAbs(args[0]) {
		fmt.Fprintf(os.Stderr, "%s is internal: OnlyBash starts it for a ! command\n", Arg)
		return 2
	}
	dir := args[0]
	var spec Spec
	raw, err := os.ReadFile(filepath.Join(dir, specFile))
	if err == nil {
		err = json.Unmarshal(raw, &spec)
	}
	if err != nil {
		return 1
	}
	here, err := lock(filepath.Join(dir, keeperFile), time.Second)
	if err != nil {
		return 1
	}
	f, err := os.OpenFile(filepath.Join(dir, recordFile), os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return 1
	}
	// The end of the terminal is no end of the command when the daemon has it.
	// Caught and not ignored: the command would inherit that.
	ends := make(chan os.Signal, 1)
	signal.Notify(make(chan os.Signal, 1), syscall.SIGHUP, os.Interrupt)
	signal.Notify(ends, syscall.SIGTERM)

	rec := &record{f: f}
	stop, done := make(chan struct{}), make(chan struct{})
	alone := false
	watched := make(chan struct{})
	go func() {
		defer close(watched)
		if alone = watch(dir, ends, done); alone || !isDone(done) {
			close(stop)
		}
	}()
	end := Exec(spec.Shell, spec.Command, "", os.Environ(), part{rec, partOut}, part{rec, partErr}, stop)
	close(done)
	<-watched
	last, _ := json.Marshal(end)
	rec.end(last)
	_ = f.Close()
	here()
	if alone || !offered(dir) && free(filepath.Join(dir, ownerFile)) {
		remove(dir)
	}
	return 0
}

func offered(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, offerFile))
	return err == nil
}

func isDone(ch <-chan struct{}) bool {
	select {
	case <-ch:
		return true
	default:
		return false
	}
}

// watch returns when the command is to end, and whether that is because nobody
// has it any more; or when it has ended.
func watch(dir string, ends <-chan os.Signal, done <-chan struct{}) (alone bool) {
	tick := time.NewTicker(lookEvery)
	defer tick.Stop()
	for looks := 0; ; {
		select {
		case <-done:
			return false
		case <-ends:
			return false
		case <-tick.C:
		}
		if _, err := os.Stat(filepath.Join(dir, stopFile)); err == nil {
			return false
		}
		if _, err := os.Stat(filepath.Join(dir, ownerFile)); errors.Is(err, os.ErrNotExist) {
			return true // the folder is gone
		}
		if !free(filepath.Join(dir, ownerFile)) {
			looks = 0
			continue
		}
		looks++
		most := looksAlone
		if offered(dir) {
			most = looksOffered
		}
		if looks >= most {
			return true
		}
	}
}

// record writes the parts. What cannot be written is lost, and the command
// goes on.
type record struct {
	mu   sync.Mutex
	f    io.Writer
	size int64
	shut bool // the output is cut, or a part is broken
	bad  bool
}

func (r *record) put(kind byte, data []byte) {
	if r.bad {
		return
	}
	b := make([]byte, partHead, partHead+len(data))
	b[0] = kind
	binary.BigEndian.PutUint32(b[1:], uint32(len(data)))
	n, err := r.f.Write(append(b, data...))
	r.size += int64(n)
	r.bad = err != nil
}

func (r *record) end(data []byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.shut = true
	r.put(partEnd, data)
}

// part writes one of the two outputs.
type part struct {
	r    *record
	kind byte
}

func (p part) Write(b []byte) (int, error) {
	p.r.mu.Lock()
	defer p.r.mu.Unlock()
	for rest := b; len(rest) > 0 && !p.r.shut; {
		n := min(len(rest), partMost)
		p.r.put(p.kind, rest[:n])
		if rest = rest[n:]; p.r.size >= recordMost {
			p.r.shut = true
			p.r.put(partErr, fmt.Appendf(nil, "\n... [output cut at %d MB: the command goes on] ...\n", recordMost>>20))
		}
	}
	return len(b), nil
}
