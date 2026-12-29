package server

import (
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// noteFiles keeps what must outlive a store that does not take it: an empty
// file for each note, whose name says all, ID@WHAT. A disk that is full still
// takes one, and it is there whole or not at all.
type noteFiles struct{ dir string }

func (n noteFiles) name(id, what string) string { return url.PathEscape(id) + "@" + what }

// read is what is noted, by id. There are two for one id when a kill came
// between a note and the removal of the one before.
func (n noteFiles) read() (map[string][]string, error) {
	if n.dir == "" {
		return nil, nil
	}
	files, err := os.ReadDir(n.dir)
	if err != nil {
		if os.IsNotExist(err) {
			err = nil
		}
		return nil, err
	}
	out := map[string][]string{}
	for _, f := range files {
		name, what, ok := strings.Cut(f.Name(), "@")
		if id, err := url.PathUnescape(name); ok && err == nil {
			out[id] = append(out[id], what)
		}
	}
	return out, nil
}

// keep notes something in place of what was noted of id before.
func (n noteFiles) keep(id, what string) error {
	if n.dir == "" {
		return errors.New("there is no folder for it")
	}
	if err := os.MkdirAll(n.dir, 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(n.dir, n.name(id, what)), os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := n.sync(); err != nil {
		return err
	}
	n.remove(id, what)
	return nil
}

func (n noteFiles) drop(id string) { n.remove(id, "") }

// remove takes the notes of id away, except one.
func (n noteFiles) remove(id, but string) {
	if n.dir == "" {
		return
	}
	files, _ := os.ReadDir(n.dir)
	for _, f := range files {
		if strings.HasPrefix(f.Name(), url.PathEscape(id)+"@") && (but == "" || f.Name() != n.name(id, but)) {
			_ = os.Remove(filepath.Join(n.dir, f.Name()))
		}
	}
}

// sync has the folder's names on disk.
func (n noteFiles) sync() error {
	if runtime.GOOS == "windows" {
		return nil // it cannot be asked for
	}
	d, err := os.Open(n.dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}
