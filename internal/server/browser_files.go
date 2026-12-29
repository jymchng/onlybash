package server

import (
	"errors"
	"path/filepath"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
)

// Folder is where a browser may name files with @.
type Folder struct {
	Dir     string
	Ignored bool                   // files that git ignores are offered, too
	Offers  func(path string) bool // whether the Read rules let path, below Dir, be offered
}

// BrowserFolder is the folder in which the next turn of a conversation runs,
// with the settings that hold there. meta is that turn's (BrowserTurn, NewTurn).
func BrowserFolder(meta map[string]string) (*Folder, error) {
	task := &core.Task{Metadata: meta}
	dir := meta[ProjectDirKey]
	if !filepath.IsAbs(dir) {
		return nil, errors.New("this conversation has no folder")
	}
	perms, err := taskPermissionSettings(task)
	if err != nil {
		return nil, errs.Errorf("the settings there cannot be read: %w", err)
	}
	ignored, err := config.ListsIgnored(settingsDir(task), taskFlag(task))
	if err != nil {
		return nil, errs.Errorf("the settings there cannot be read: %w", err)
	}
	rules := taskPermissionRules(task, perms)
	return &Folder{Dir: filepath.Clean(dir), Ignored: ignored, Offers: func(path string) bool {
		return !rules.RefusesRead(filepath.Join(dir, filepath.FromSlash(path)), dir)
	}}, nil
}
