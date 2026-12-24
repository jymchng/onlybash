package config

// What a person chose with /sandbox for one project. As in Claude Code it is
// kept for the project, but in the user's OnlyBash folder: a file in the
// project could be written by the commands it is about.

import (
	"path/filepath"
	"slices"

	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/pin"
)

// Choice is one of /sandbox's sandbox modes; "" is none.
type Choice string

const (
	SandboxAsk  Choice = "regular"    // sandboxed, with the usual questions
	SandboxAuto Choice = "auto-allow" // sandboxed commands run without a question
)

func (c Choice) settings() *SandboxSettings {
	if c == "" {
		return nil
	}
	auto := c == SandboxAuto
	return &SandboxSettings{Mode: sandboxWorkspaceWrite, AutoAllow: &auto}
}

// sandboxFolders are the folders a choice for dir can be kept under: the
// repository, which its worktrees share, and dir itself. The first is the
// one a new choice goes to.
func sandboxFolders(dir string) []string {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil
	}
	self := pin.Resolved(abs)
	if r := repositoryOf(self); r.folder != "" && r.folder != self {
		return []string{r.folder, self}
	}
	return []string{self}
}

// SandboxChoice is what was chosen for the projects dirs are in. Of several,
// the strictest counts. An unknown word, of a newer version, is the strictest.
func SandboxChoice(dirs ...string) (Choice, error) {
	if len(dirs) == 0 {
		return "", nil
	}
	store, _, err := readFolderTrusts()
	if err != nil {
		return "", err
	}
	if !store.sandboxed() {
		return "", nil
	}
	var out Choice
	for _, dir := range dirs {
		for _, folder := range sandboxFolders(dir) {
			if f := store.find(folder); f != nil && f.Sandbox != "" && out != SandboxAsk {
				if out = f.Sandbox; out != SandboxAuto {
					out = SandboxAsk
				}
			}
		}
	}
	return out, nil
}

func (s *folderTrusts) sandboxed() bool {
	return slices.ContainsFunc(s.Folders, func(f folderTrust) bool { return f.Sandbox != "" })
}

// SandboxChosen reports whether there is a choice for any project.
func SandboxChosen() (bool, error) {
	store, _, err := readFolderTrusts()
	if err != nil {
		return false, errs.Errorf("cannot tell whether commands must be sandboxed: %w", err)
	}
	return store.sandboxed(), nil
}

// SetSandboxChoice keeps the choice for the project dir is in.
func SetSandboxChoice(dir string, c Choice) error {
	folders := sandboxFolders(dir)
	if len(folders) == 0 {
		return errs.Errorf("%s has no absolute path", dir)
	}
	for i, folder := range folders {
		if i > 0 {
			c = "" // one place for it
		}
		store, _, err := readFolderTrusts()
		if err != nil {
			return err
		}
		if f := store.find(folder); c == "" && (f == nil || f.Sandbox == "") {
			continue
		}
		if err := changeFolderTrust(folder, func(f *folderTrust) { f.Sandbox = c }); err != nil {
			return err
		}
	}
	return nil
}

// SandboxedBy names what turns the sandbox on for a run in dirs besides the
// choice for own: settings files, --settings and other projects.
func SandboxedBy(own string, dirs []string) []string {
	var out []string
	user, managed, err := sandboxLayers(1)
	if err != nil {
		return nil
	}
	if user.On() {
		out = append(out, SettingsPath())
	}
	if managed.On() {
		out = append(out, ManagedSettingsPath())
	}
	if f := flagLayer(nil); f != nil && f.Sandbox.On() {
		out = append(out, "--settings")
	}
	mine := sandboxFolders(own)
	for _, d := range dirs {
		if c, err := SandboxChoice(d); err == nil && c != "" && !slices.Equal(sandboxFolders(d), mine) {
			out = append(out, "/sandbox in "+d)
		}
	}
	return out
}
