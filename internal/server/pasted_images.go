package server

import (
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/lazyregexp"
	"github.com/jymchng/onlybash/internal/runtime"
)

// pastedName is a name the TUI gives; nothing else is looked for, so no
// other file can be read or deleted.
var pastedName = lazyregexp.New(`^[0-9a-f]{32}$`)

// typed is typedHere, also on a server that others share.
func (x *extensions) typed(task *core.Task) bool {
	return x != nil && task.ParentTaskID == "" &&
		!slices.ContainsFunc(notTyped, func(k string) bool { return task.Metadata[k] != "" })
}

// pastedImages moves the pictures of a prompt to the session's folder state.
// lost counts those that are not there, as when the turn runs a second time
// after a crash.
func (x *extensions) pastedImages(task *core.Task, state string) (refs []runtime.ImageRef, lost int) {
	if task.Metadata[core.MetaPastedImages] == "" || !x.typed(task) {
		return nil, 0
	}
	for _, name := range strings.Split(task.Metadata[core.MetaPastedImages], "\n") {
		if !pastedName.MatchString(name) {
			lost++
			continue
		}
		// On a server that others share only a picture that was sent to it: the
		// sender chose its name at random.
		path := filepath.Join(config.SentImagesDir(), name)
		if _, err := os.Lstat(path); err != nil && x.localProjects {
			path = filepath.Join(config.PastedImagesDir(), name)
		}
		ref, err := takeImage(path, state)
		if err != nil {
			slog.Warn("a pasted picture is not sent", "task_id", task.ID, "err", err)
			lost++
			continue
		}
		refs = append(refs, ref)
	}
	return refs, lost
}

func takeImage(path, state string) (runtime.ImageRef, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return runtime.ImageRef{}, err
	}
	defer func() { _ = os.Remove(path) }()
	if !fi.Mode().IsRegular() || fi.Size() > runtime.MaxPictureBytes {
		return runtime.ImageRef{}, os.ErrInvalid
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return runtime.ImageRef{}, err
	}
	return runtime.KeepImage(state, data)
}
