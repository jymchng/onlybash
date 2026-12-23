package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"
)

// A settings file that holds restrictions is read here: one that cannot be
// read is an error, never "no restrictions". An editor that saves the file
// empties or removes it for a moment, so a reader that is about to stop
// something looks again before it does.
const (
	settleTries = 6
	settlePause = 50 * time.Millisecond
)

// seenSettings are the files that existed when last read. One of these that
// is missing may be on its way back.
var seenSettings sync.Map

var errVanished = errors.New("the file was there and is gone")

// readSettled reads the file at path and passes it to check, up to tries
// times until both work. For a missing file it returns nil without calling
// check. Errors name the file.
func readSettled(path string, tries int, check func(data []byte) error) error {
	for try := 1; ; try++ {
		data, err := os.ReadFile(path)
		switch {
		case err == nil:
			seenSettings.Store(path, true)
			err = check(data)
		case errors.Is(err, os.ErrNotExist):
			_, seen := seenSettings.Load(path)
			if _, lerr := os.Lstat(path); lerr == nil {
				err = errors.New("it is a link to a file that does not exist")
			} else if seen {
				err = errVanished
			} else {
				return nil
			}
		default:
			var perr *os.PathError
			if errors.As(err, &perr) {
				err = perr.Err
			}
		}
		if err == nil {
			return nil
		}
		if try >= tries {
			if errors.Is(err, errVanished) && tries > 1 { // deleted for good
				seenSettings.Delete(path)
				return nil
			}
			return fmt.Errorf("settings %s: %w", path, err)
		}
		time.Sleep(settlePause)
	}
}

// ReadTaskPermissions merges the permission settings that apply to a task in
// projectDir (see taskPermissions). An error says which files cannot be
// read; the settings that come with it lack their rules, so nothing may run
// under them.
func ReadTaskPermissions(projectDir string, sources []string) (*PermissionSettings, error) {
	return readTaskPermissions(projectDir, sources, settleTries)
}

// CheckTaskPermissions is ReadTaskPermissions' error after a single look: a
// file that is just being saved can be reported too.
func CheckTaskPermissions(projectDir string, sources []string) error {
	_, err := readTaskPermissions(projectDir, sources, 1)
	return err
}

func readTaskPermissions(projectDir string, sources []string, tries int) (*PermissionSettings, error) {
	var errs []error
	p := taskPermissions(projectDir, sources, func(path string) *PermissionSettings {
		var out *PermissionSettings
		err := readSettled(path, tries, func(data []byte) error {
			var now Settings
			if err := decodeKnown(data, &now); err != nil {
				return err
			}
			s, err := readKnownLayer(path) // reads it again, to say whose it is
			if err != nil {
				return err
			}
			if out = s.Permissions; out == nil && now.Permissions != nil {
				return errors.New("it changed while it was read")
			}
			return nil
		})
		if err != nil {
			errs = append(errs, err)
			return nil
		}
		return out
	})
	return p, errors.Join(errs...)
}

// hasKey reports whether data is a JSON object, and has key.
func hasKey(data []byte, key string) (object, has bool) {
	var obj map[string]json.RawMessage
	if json.Unmarshal(data, &obj) != nil {
		return false, false
	}
	for k := range obj {
		has = has || strings.EqualFold(k, key) // as encoding/json matches it
	}
	return true, has
}
