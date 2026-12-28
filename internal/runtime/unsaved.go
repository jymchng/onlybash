package runtime

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

// Unsaved keeps the transcripts that could not be written, because the disk
// is full or refuses, until they can be. A conversation goes on from here
// meanwhile. A nil Unsaved keeps nothing: a failed save is then an error.
type Unsaved struct {
	// Report hears of every save that failed. It runs on the goroutine that
	// saves, so it must not save itself.
	Report func(error)
	// Rebuild completes what could be read of a damaged transcript. Optional.
	Rebuild func(path string, read []TranscriptEntry) []TranscriptEntry

	mu    sync.Mutex
	files map[string][]byte // path: what belongs there
}

// Open is NewTranscript and Load, of the unsaved state when there is one. A
// damaged file is written again with what could be mended.
//
//go:noinline
func (u *Unsaved) Open(path string) (*Transcript, error) {
	t := NewTranscript(path)
	t.unsaved = u
	err := t.Load()
	if err == nil && t.mended {
		err = t.Save()
	}
	return t, err
}

// Get is what could not be written to path yet.
func (u *Unsaved) Get(path string) ([]byte, bool) {
	if u == nil {
		return nil, false
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	b, ok := u.files[path]
	return b, ok
}

// Len is how many transcripts wait to be written.
func (u *Unsaved) Len() int {
	u.mu.Lock()
	defer u.mu.Unlock()
	return len(u.files)
}

// Forget drops what waits for the files below dir: its session was deleted.
func (u *Unsaved) Forget(dir string) {
	for _, p := range u.paths() {
		if strings.HasPrefix(p, dir+string(filepath.Separator)) {
			_ = u.Replace(p, func() error { return nil })
		}
	}
}

// Replace runs write, which puts something else at path, and drops what
// waited for it. No transcript of the file is read or written meanwhile.
func (u *Unsaved) Replace(path string, write func() error) error {
	defer lockTranscript(path)()
	if err := write(); err != nil {
		return err
	}
	u.drop(path)
	return nil
}

// Retry writes what waits. It returns the last error, or nil when nothing
// is left.
func (u *Unsaved) Retry() error {
	var last error
	for _, path := range u.paths() {
		if err := u.retry(path); err != nil {
			last = err
		}
	}
	return last
}

func (u *Unsaved) retry(path string) error {
	defer lockTranscript(path)()
	payload, ok := u.Get(path) // under the lock: a turn may have saved since
	if !ok {
		return nil
	}
	if err := writeTranscriptFile(path, payload); err != nil {
		return err
	}
	u.drop(path)
	return nil
}

func (u *Unsaved) paths() []string {
	u.mu.Lock()
	defer u.mu.Unlock()
	return slices.Collect(maps.Keys(u.files))
}

func (u *Unsaved) drop(path string) {
	if u == nil {
		return
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	delete(u.files, path)
}

// write writes the file or, when that fails, keeps payload and says why in
// failed. The path's lock is held.
func (u *Unsaved) write(path string, payload []byte) (failed, err error) {
	err = writeTranscriptFile(path, payload)
	if u == nil {
		return nil, err
	}
	if err == nil {
		u.drop(path)
		return nil, nil
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.files == nil {
		u.files = map[string][]byte{}
	}
	u.files[path] = payload
	return err, nil
}

// exists reports whether there is a transcript for path.
func (u *Unsaved) exists(path string) bool {
	if _, ok := u.Get(path); ok {
		return true
	}
	_, err := os.Stat(path)
	return !errors.Is(err, os.ErrNotExist)
}
