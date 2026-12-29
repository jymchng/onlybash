package store

import (
	"bufio"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/jymchng/onlybash/internal/disk"
)

// stateOut is a new state file on its way to the disk, under another name until
// all of it is there. It is written as it is encoded: put together in memory
// first, it was as long as all conversations (card #530).
type stateOut struct {
	path string // what it will be
	f    *os.File
	w    *bufio.Writer
	n    int64
	err  error // the first one; nothing is written after it
}

func newStateOut(path string) (*stateOut, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".state-*.tmp")
	if err != nil {
		return nil, err
	}
	return &stateOut{path: path, f: f, w: bufio.NewWriterSize(f, 64<<10)}, nil
}

func (o *stateOut) Write(b []byte) (int, error) {
	if o.err != nil {
		return 0, o.err
	}
	n, err := o.w.Write(b)
	o.n, o.err = o.n+int64(n), err
	return n, err
}

func (o *stateOut) text(s string) {
	if o.err == nil {
		var n int
		n, o.err = o.w.WriteString(s)
		o.n += int64(n)
	}
}

// list writes a list of n records; one gives each and hears where it is.
func (o *stateOut) list(name string, n int, one func(i int) (json.RawMessage, error), at func(i int, place recordPlace)) error {
	o.text(`,"` + name + `":[`)
	for i := range n {
		raw, err := one(i)
		if err != nil {
			return err
		}
		if i > 0 {
			o.text(",")
		}
		if at != nil {
			at(i, recordPlace{at: o.n, size: len(raw)})
		}
		_, _ = o.Write(raw)
	}
	o.text("]")
	return o.err
}

// drop removes what has not become the state file.
func (o *stateOut) drop() {
	_ = o.f.Close()
	_ = os.Remove(o.f.Name())
}

// done ends the writing. journal says that one begins beside the new file; swap
// is called when all of it is on the disk, to put it in the place of the old one.
// plain reports that every version can read the file.
func (o *stateOut) done(journal bool, swap func(put func() error) error) (plain bool, err error) {
	_, err = os.Lstat(journalPath(o.path))
	old := !errors.Is(err, fs.ErrNotExist)
	mark := byte('0' + snapshotVersion)
	if journal || old {
		mark = '0' + journaledVersion
	}
	err = o.err
	if err == nil {
		err = o.w.Flush()
	}
	if err == nil {
		_, err = o.f.WriteAt([]byte{mark}, int64(versionAt))
	}
	if err == nil {
		err = o.f.Chmod(0o600)
	}
	if err == nil && (journal || old) {
		err = o.f.Sync()
	}
	if err = errors.Join(err, o.f.Close()); err != nil {
		return false, err
	}
	err = swap(func() error {
		if err := disk.Rename(o.f.Name(), o.path); err != nil {
			return err
		}
		stateStep()
		if !old {
			plain = !journal
			return nil
		}
		// The file names the old journal as folded: it is harmless if it stays,
		// but then the mark stays too.
		if removeJournal(o.path) != nil {
			return nil
		}
		stateStep()
		if journal || markPlain(o.path) != nil {
			return nil
		}
		stateStep()
		plain = true
		return nil
	})
	return plain, err
}
