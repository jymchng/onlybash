package config

import (
	"sync/atomic"
)

// The switches below are on by default, and turning one off limits what runs
// may do. A settings file that cannot be read may have done that, so then
// they are off (card #154). They are read for each run, from the user's and
// the managed settings, which no flag of a run leaves out, and those of the
// server's own folder.

// switchProblem is the error the switches were last off for. The next read
// does not wait again for a file that is known to be broken.
var switchProblem atomic.Pointer[string]

func switchSettings() (*Settings, error) {
	read := func(tries int) (*Settings, error) {
		return loadSettings(func(path string) (*Settings, error) { return settledLayer(path, tries) })
	}
	st, err := read(1)
	if err != nil {
		if known := switchProblem.Load(); known != nil && *known == err.Error() {
			return nil, err
		}
		st, err = read(settleTries) // it may just be being saved
	}
	if err != nil {
		text := err.Error()
		switchProblem.Store(&text)
		return nil, err
	}
	switchProblem.Store(nil)
	return st, nil
}

func switchOn(get func(*Settings) *bool) bool {
	st, err := switchSettings()
	if err != nil {
		return false
	}
	v := get(st)
	return v == nil || *v
}

// ProjectWorkspace reports whether runs work in the client's folder (settings
// "projectWorkspace", default on). An error means that it cannot be told: a
// run for a folder then does not start, since working anywhere else would
// surprise the person.
func ProjectWorkspace() (bool, error) {
	st, err := switchSettings()
	if err != nil {
		return false, err
	}
	return st.ProjectWorkspace == nil || *st.ProjectWorkspace, nil
}

// SwitchProblem says for a person why the switches are off although no file
// that can be read says so, or "".
func SwitchProblem() string {
	_, err := switchSettings()
	if err == nil {
		return ""
	}
	return "webTools, spawnSessions, acceptRemoteSpawn and subagentWorktrees count as off, because a settings file that may say so cannot be read: " +
		err.Error() + ". Correct the file; `onlybash config check` shows what is wrong"
}
