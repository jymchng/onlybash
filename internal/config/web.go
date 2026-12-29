package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/pin"
)

// WebAllowed says why `onlybash web` may not run: disableWebUI in the managed
// settings or the person's own, or one of these files that cannot be read. A
// project's files have no say.
func WebAllowed() error {
	for _, path := range []string{ManagedSettingsPath(), SettingsPath()} {
		s, err := readKnown(path)
		if err != nil {
			return errs.Errorf("the browser UI does not start while its settings cannot be read: %w", err)
		}
		if s != nil && s.DisableWebUI != nil && *s.DisableWebUI {
			return errs.Errorf("the browser UI is switched off by disableWebUI in %s", path)
		}
	}
	return nil
}

// WebMayStart says why a browser may not begin conversations: this is off
// until webUINewConversations in the person's own settings turns it on, and
// the managed settings can forbid it. A project's files have no say.
func WebMayStart() error {
	on := false
	for _, path := range []string{SettingsPath(), ManagedSettingsPath()} { // the last one has the say
		s, err := readKnown(path)
		if err != nil {
			return errs.Errorf("the settings cannot be read: %w", err)
		}
		if s != nil && s.WebUINewConversations != nil {
			on = *s.WebUINewConversations
		}
	}
	if !on {
		return errors.New("it is off. To allow it, set webUINewConversations to true in " + SettingsPath() + " on your computer")
	}
	return nil
}

// WebFolderRefused says why no conversation may begin from a browser in dir,
// an absolute folder without links: nobody is there to be asked about it.
func WebFolderRefused(dir string) error {
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		return errors.New("the folder is not there")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	inside := func(dir, top string) bool {
		rel, err := filepath.Rel(top, dir)
		return err == nil && filepath.IsLocal(rel)
	}
	if inside(pin.Resolved(home), dir) || filepath.Dir(dir) == dir {
		return errors.New("it is the home folder or one above it")
	}
	if inside(dir, pin.Resolved(Home())) {
		return errors.New("it is OnlyBash's own folder")
	}
	if strings.Contains(filepath.ToSlash(dir)+"/", "/.onlybash/worktrees/") {
		return errors.New("it is a worktree that OnlyBash made")
	}
	q, err := AskAboutFolder(dir)
	if err != nil {
		return errs.Errorf("whether you trust it is not known: %w", err)
	}
	if q != nil && !q.Trusted {
		return errors.New("you have not trusted it")
	}
	if name, _ := MainAgent(dir, nil, nil); name != "" {
		return errors.New("conversations there begin as the agent " + name + ", which only a terminal can start")
	}
	return nil
}
