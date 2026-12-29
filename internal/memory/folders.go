package memory

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"time"

	"github.com/jymchng/onlybash/internal/disk"
)

const (
	treeFolders = 20_000 // more are not remembered: git looks for the files
	treeAge     = 10 * time.Minute

	// Git is asked about this many files by name, and this many bytes of names.
	askedFiles, askedBytes = 200, 16 << 10
)

// treeSlack is how far the time of a folder may be off (see folder.sure).
var treeSlack = 2 * time.Second

var errManyFolders = errors.New("too many folders")

// folders remembers the folders below a start directory and the instruction
// files in them, so that a prompt need not list the whole project again: a
// folder where a file came, went or got another name has a new change time, and
// only that one is read again. What stands in the files is not remembered.
type folders struct {
	list  map[string]*folder // by path from the start directory, "." for itself
	since time.Time          // when all of them were read
	many  bool               // there were too many
	read  int                // folders read by the last look, for tests
}

type folder struct {
	changed time.Time
	// sure is false when the folder changed just before it was read: a file
	// that came right after could leave the same time.
	sure  bool
	below []string // folders in it
	files []string // instruction files in it
}

// look returns the paths of all instruction files in the folders below start,
// ignored ones too.
func (t *folders) look(ctx context.Context, start string) ([]string, error) {
	now := time.Now()
	if t.list == nil || now.Sub(t.since) > treeAge || now.Before(t.since) {
		// Now and then all anew, for disks that do not keep these times.
		t.list, t.since, t.many = map[string]*folder{}, now, false
	}
	if t.many {
		return nil, errManyFolders
	}
	t.read = 0
	seen := 0
	var found []string
	var visit func(rel string) error
	visit = func(rel string) error {
		if seen++; seen > treeFolders {
			return errManyFolders
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		f, err := t.folder(start, rel)
		if err != nil {
			delete(t.list, rel)
			if rel == "." {
				return err
			}
			return nil // it went away, or cannot be read: git says no more of it
		}
		if rel != "." {
			for _, name := range f.files {
				found = append(found, path.Join(rel, name))
			}
		}
		for _, name := range f.below {
			if err := visit(path.Join(rel, name)); err != nil {
				return err
			}
		}
		return nil
	}
	err := visit(".")
	if errors.Is(err, errManyFolders) {
		t.list, t.many = map[string]*folder{}, true
	} else if err == nil && len(t.list) > seen { // folders that were removed
		t.prune()
	}
	return found, err
}

// folder returns what is in the folder rel, read again when it changed.
func (t *folders) folder(start, rel string) (*folder, error) {
	name := filepath.Join(start, filepath.FromSlash(rel))
	fi, err := os.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !fi.IsDir() && rel != "." {
		return nil, fs.ErrNotExist
	}
	if rel == "." { // it may be a link
		if fi, err = os.Stat(name); err != nil {
			return nil, err
		}
	}
	changed := disk.ChangeTime(fi)
	if old := t.list[rel]; old != nil && old.sure && old.changed.Equal(changed) {
		return old, nil
	}
	t.read++
	f := &folder{changed: changed, sure: changed.Before(time.Now().Add(-treeSlack))}
	d, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer d.Close()
	for {
		entries, err := d.ReadDir(512)
		for _, e := range entries {
			switch name := e.Name(); {
			case e.IsDir():
				if !othersFolder(name) {
					f.below = append(f.below, name)
				}
			case slices.Contains(nestedNames, name):
				f.files = append(f.files, name)
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
	}
	t.list[rel] = f
	return f, nil
}

func (t *folders) prune() {
	kept := map[string]*folder{}
	var keep func(rel string)
	keep = func(rel string) {
		if f := t.list[rel]; f != nil {
			kept[rel] = f
			for _, name := range f.below {
				keep(path.Join(rel, name))
			}
		}
	}
	keep(".")
	t.list = kept
}

// pathspecs are what git is to look for: the files that are there, which does
// not make it list the project, or all of these names. Which of the files the
// project ignores only git knows. ok is false when there is none.
func (t *folders) pathspecs(ctx context.Context, start string) (specs []string, ok bool) {
	found, err := t.look(ctx, start)
	if err == nil && len(found) == 0 {
		return nil, false
	}
	size := 0
	for _, name := range found {
		size += len(name)
		specs = append(specs, ":(literal)"+name)
	}
	if err == nil && len(found) <= askedFiles && size <= askedBytes {
		return specs, true
	}
	specs = nil
	for _, name := range nestedNames {
		specs = append(specs, "*"+name)
	}
	return specs, true
}
