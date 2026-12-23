package runtime

import (
	"errors"
	"os"
	"path/filepath"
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

	// writing is shared by the savers and held alone by Retry, so that Retry
	// never puts an older transcript over a newer one.
	writing sync.RWMutex
	mu      sync.Mutex
	files   map[string][]byte // path: what belongs there
}

// Open is NewTranscript and Load, of the unsaved state when there is one.
func (u *Unsaved) Open(path string) (*Transcript, error) {
	t := NewTranscript(path)
	t.unsaved = u
	return t, t.Load()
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

// Forget drops what waits for path, or for the files below it: it was
// replaced, or its session deleted.
func (u *Unsaved) Forget(path string) {
	if u == nil {
		return
	}
	u.writing.RLock() // not in the middle of Retry, which would write it again
	defer u.writing.RUnlock()
	u.mu.Lock()
	defer u.mu.Unlock()
	for p := range u.files {
		if p == path || strings.HasPrefix(p, path+string(filepath.Separator)) {
			delete(u.files, p)
		}
	}
}

// Retry writes what waits. It returns the last error, or nil when nothing
// is left.
func (u *Unsaved) Retry() error {
	if u.Len() == 0 {
		return nil
	}
	u.writing.Lock()
	defer u.writing.Unlock()
	u.mu.Lock()
	defer u.mu.Unlock()
	var last error
	for path, payload := range u.files {
		if err := writeTranscriptFile(path, payload); err != nil {
			last = err
			continue
		}
		delete(u.files, path)
	}
	return last
}

func (u *Unsaved) write(path string, payload []byte) error {
	if u == nil || path == "" {
		return writeTranscriptFile(path, payload)
	}
	u.writing.RLock()
	err := writeTranscriptFile(path, payload)
	u.mu.Lock()
	if err == nil {
		delete(u.files, path)
	} else {
		if u.files == nil {
			u.files = map[string][]byte{}
		}
		u.files[path] = payload
	}
	u.mu.Unlock()
	u.writing.RUnlock()
	if err != nil && u.Report != nil {
		u.Report(err)
	}
	return nil
}

// read is the transcript at path, from here when it could not be saved.
func (u *Unsaved) read(path string) ([]byte, error) {
	if b, ok := u.Get(path); ok {
		return b, nil
	}
	return os.ReadFile(path)
}

// exists reports whether there is a transcript for path.
func (u *Unsaved) exists(path string) bool {
	if _, ok := u.Get(path); ok {
		return true
	}
	_, err := os.Stat(path)
	return !errors.Is(err, os.ErrNotExist)
}
