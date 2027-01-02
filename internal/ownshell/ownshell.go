// Package ownshell runs a person's "!" command in a process of its own, the
// keeper, so that the terminal which started it can hand it to the daemon
// while it runs (ctrl+b). A running process cannot be given to another parent,
// and a daemon that ran such lines itself would need a request "run this with
// the person's rights", which nothing may have that the model can reach.
//
// The keeper, the owner and a later owner share a folder, which sandboxed
// commands do not see:
//
//	spec.json  what runs, for the next owner to show: the keeper is told by
//	           its parent and reads no command from a file
//	record     the output and the end, written by the keeper
//	owner      locked by who shows the command: the terminal, then the daemon
//	keeper     locked while the keeper lives
//	offer      there while the command changes hands
//	stop       there when the owner wants the command ended
//
// A command ends with its owner: when nobody holds the lock, nobody could see
// or stop it.
package ownshell

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"

	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/lazyregexp"
	"github.com/jymchng/onlybash/internal/memory"
)

// Arg is the first argument that makes the program a keeper.
const Arg = "__own-shell"

// Folder is where the commands' folders are, in the home of OnlyBash.
const Folder = "own-commands"

const (
	specFile   = "spec.json"
	recordFile = "record"
	ownerFile  = "owner"
	keeperFile = "keeper"
	offerFile  = "offer"
	stopFile   = "stop"
)

// ErrGone is the answer when there is no such command to take, or another
// process has it.
var ErrGone = errors.New("this command is not there to be taken over")

var idForm = lazyregexp.New(`^[0-9a-f]{16}$`)

// Spec is what runs.
type Spec struct {
	Command string    `json:"command"`
	Shell   string    `json:"shell"`
	Started time.Time `json:"started"`
}

// End is how a command ended.
type End struct {
	Code    int    `json:"code"`
	Stopped bool   `json:"stopped,omitempty"` // by its owner
	Error   string `json:"error,omitempty"`   // it could not be run
}

// Run is a command as its owner sees it.
type Run struct {
	Spec
	ID string

	dir    string
	unlock func()
	over   <-chan struct{} // closed when the keeper that this process started ended
}

// Start runs command in shell sh, in the folder dir ("" for this one) and with
// the environment env. The caller owns it until Close or Offer.
func Start(home, sh, command, dir string, env []string) (*Run, error) {
	root := filepath.Join(home, Folder)
	if err := os.MkdirAll(root, 0o700); err != nil {
		return nil, err
	}
	sweep(root)
	var b [8]byte
	_, _ = rand.Read(b[:])
	r := &Run{ID: hex.EncodeToString(b[:]), Spec: Spec{Command: command, Shell: sh, Started: time.Now()}}
	r.dir = filepath.Join(root, r.ID)
	if err := os.Mkdir(r.dir, 0o700); err != nil {
		return nil, err
	}
	if err := r.start(dir, env); err != nil {
		r.Close()
		return nil, err
	}
	return r, nil
}

func (r *Run) start(dir string, env []string) error {
	var err error
	if r.unlock, err = lock(r.path(ownerFile), time.Second); err != nil {
		return err
	}
	raw, err := json.Marshal(r.Spec)
	if err != nil {
		return err
	}
	for name, data := range map[string][]byte{specFile: raw, recordFile: nil} {
		if err := os.WriteFile(r.path(name), data, 0o600); err != nil {
			return err
		}
	}
	exe := "/proc/self/exe" // also when an update has replaced the file
	if runtime.GOOS != "linux" {
		if exe, err = os.Executable(); err != nil {
			return err
		}
	}
	cmd := exec.Command(exe, Arg, r.dir)
	cmd.Args[0] = "onlybash"
	cmd.Dir, cmd.Env, cmd.Stdin = dir, env, bytes.NewReader(raw)
	apart(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	over := make(chan struct{})
	r.over = over
	go func() { _ = cmd.Wait(); close(over) }()
	return nil
}

// Take makes this process the owner of the command id, which another one
// offers.
func Take(home, id string) (*Run, error) {
	if !idForm.MatchString(id) {
		return nil, ErrGone
	}
	r := &Run{ID: id, dir: filepath.Join(home, Folder, id)}
	raw, err := os.ReadFile(r.path(specFile))
	if err != nil {
		return nil, ErrGone
	}
	if err := json.Unmarshal(raw, &r.Spec); err != nil {
		return nil, errs.Errorf("read the command: %w", err)
	}
	if r.unlock, err = lock(r.path(ownerFile), time.Second); err != nil {
		return nil, ErrGone
	}
	if !offered(r.dir) { // the lock was free because its owner died, or for the keeper's look
		r.release()
		return nil, ErrGone
	}
	_ = os.Remove(r.path(offerFile))
	return r, nil
}

// Offer gives the command up for another process to Take.
func (r *Run) Offer() error {
	if err := os.WriteFile(r.path(offerFile), nil, 0o600); err != nil {
		return err
	}
	r.release()
	return nil
}

// Retake takes an offer back; false when somebody has the command.
func (r *Run) Retake() bool {
	unlock, err := lock(r.path(ownerFile), time.Second)
	if err != nil {
		return false
	}
	r.unlock = unlock
	_ = os.Remove(r.path(offerFile))
	return true
}

// Stop ends the command and all that it started. Follow returns when it has.
func (r *Run) Stop() { _ = os.WriteFile(r.path(stopFile), nil, 0o600) }

// Close gives the command up for good: it ends when it still runs, and its
// folder goes.
func (r *Run) Close() {
	if r.over != nil {
		select {
		case <-r.over:
		case <-time.After(time.Second): // Windows removes no open file
		}
	}
	r.release()
	for range 20 {
		if keeperGone(r.dir) {
			remove(r.dir)
			return
		}
		time.Sleep(50 * time.Millisecond) // it has written the end and is about to go
	}
}

func (r *Run) release() {
	if r.unlock != nil {
		r.unlock()
		r.unlock = nil
	}
}

func (r *Run) path(name string) string { return filepath.Join(r.dir, name) }

// Follow passes the output, from the first byte, to stdout and stderr and
// returns when the command has ended, or with the error of ctx.
func (r *Run) Follow(ctx context.Context, stdout, stderr io.Writer) (End, error) {
	f, err := os.Open(r.path(recordFile))
	if err != nil {
		return End{}, err
	}
	defer func() { _ = f.Close() }()
	var at int64
	pause, quiet := pauseLeast, time.Now() // since when nothing came
	last := false                          // the keeper is gone: one more look
	for {
		if err := ctx.Err(); err != nil {
			return End{}, err
		}
		kind, data, err := readPart(f, at)
		switch {
		case err != nil:
			return End{}, err
		case kind == 0:
			if last {
				return End{}, errs.Errorf("the process that ran this command ended before it did")
			}
			if r.startedGone() || time.Since(quiet) > 2*time.Second && keeperGone(r.dir) && time.Since(r.Started) > startWait {
				last = true
				continue
			}
			select {
			case <-ctx.Done():
			case <-time.After(pause):
			}
			pause = min(2*pause, pauseMost)
			continue
		case kind == partOut:
			_, _ = stdout.Write(data)
		case kind == partErr:
			_, _ = stderr.Write(data)
		case kind == partEnd:
			var end End
			if err := json.Unmarshal(data, &end); err != nil {
				return End{}, errs.Errorf("read how the command ended: %w", err)
			}
			return end, nil
		}
		at += partHead + int64(len(data))
		quiet, pause = time.Now(), pauseLeast
	}
}

func (r *Run) startedGone() bool {
	select {
	case <-r.over:
		return true
	default:
		return false
	}
}

const (
	pauseLeast = 10 * time.Millisecond
	pauseMost  = 200 * time.Millisecond
	// startWait is how long a keeper may take to begin.
	startWait = 30 * time.Second
)

// A record is a row of parts: the kind, the length of the data, the data.
const (
	partOut = 'o'
	partErr = 'e'
	partEnd = 'x'

	partHead = 5
	partMost = 64 << 10
)

// readPart reads the part at offset at; kind 0 when it is not whole yet.
func readPart(f io.ReaderAt, at int64) (kind byte, data []byte, err error) {
	var head [partHead]byte
	if n, err := f.ReadAt(head[:], at); n < partHead {
		return 0, nil, notEOF(err)
	}
	size := binary.BigEndian.Uint32(head[1:])
	if size > partMost {
		return 0, nil, errs.Errorf("the record of the command's output is damaged")
	}
	data = make([]byte, size)
	if n, err := f.ReadAt(data, at+partHead); n < len(data) {
		return 0, nil, notEOF(err)
	}
	return head[0], data, nil
}

func notEOF(err error) error {
	if errors.Is(err, io.EOF) {
		return nil
	}
	return err
}

// lock waits at most d for the lock of a file.
func lock(path string, d time.Duration) (func(), error) {
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	return memory.LockFile(ctx, path)
}

// free reports that nobody holds the lock of an existing file. What cannot be
// told counts as held.
func free(path string) bool {
	if _, err := os.Stat(path); err != nil {
		return false
	}
	unlock, err := lock(path, 0)
	if err != nil {
		return false
	}
	unlock()
	return true
}

func keeperGone(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, keeperFile))
	return errors.Is(err, os.ErrNotExist) || free(filepath.Join(dir, keeperFile))
}

// remove deletes a command's folder. On Windows a file that was open a moment
// ago may take a while.
func remove(dir string) {
	for range 10 {
		if os.RemoveAll(dir) == nil {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// sweep deletes what a crash or a loss of power left behind.
func sweep(root string) {
	all, _ := os.ReadDir(root)
	for _, e := range all {
		dir := filepath.Join(root, e.Name())
		info, err := e.Info()
		if err != nil || !e.IsDir() || !idForm.MatchString(e.Name()) || time.Since(info.ModTime()) < time.Hour {
			continue
		}
		if keeperGone(dir) && free(filepath.Join(dir, ownerFile)) {
			_ = os.RemoveAll(dir)
		}
	}
}
