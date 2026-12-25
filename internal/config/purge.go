package config

// What the files in the user's OnlyBash folder keep about one project, for
// `onlybash purge`. in says whether a folder belongs to it.

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
)

// ProjectPrompts counts the prompts typed in the project, and with remove
// takes them out of the history. Any other line stays.
func ProjectPrompts(in func(dir string) bool, remove bool) (n int, err error) {
	pick := func(lines [][]byte) [][]byte {
		keep := [][]byte{}
		for _, l := range lines {
			var e struct {
				Project string `json:"project"`
			}
			if json.Unmarshal(l, &e) == nil && in(e.Project) {
				n++
			} else {
				keep = append(keep, l)
			}
		}
		if n == 0 {
			return nil
		}
		return keep
	}
	if remove {
		err = RewriteHistory(HistoryPath(), pick)
	} else {
		var data []byte
		data, err = os.ReadFile(HistoryPath())
		pick(bytes.Split(data, []byte("\n")))
	}
	if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	return n, err
}

// ProjectTrust counts the project's folders with an answer about trust or
// imports, and with forget removes the answers, so that OnlyBash asks again.
// The choice of a sandbox stays, as in ForgetFolder: without it commands
// could run with fewer limits than the person set. sandboxes counts them.
func ProjectTrust(in func(dir string) bool, forget bool) (n, sandboxes int, err error) {
	s, _, err := readFolderTrusts()
	if err != nil {
		return 0, 0, err
	}
	for _, f := range s.Folders {
		if !in(f.Folder) {
			continue
		}
		if f.Sandbox != "" {
			sandboxes++
		}
		if len(f.Hashes) == 0 && f.Refused == "" && !f.Repository && f.OutsideImports == nil {
			continue
		}
		n++
		if forget {
			if err := changeFolderTrust(f.Folder, func(f *folderTrust) {
				f.Hashes, f.Refused, f.Repository, f.OutsideImports = nil, "", false, nil
			}); err != nil {
				return n, sandboxes, err
			}
		}
	}
	return n, sandboxes, nil
}

// ProjectApprovals counts the MCP servers and the plugins that a person
// approved for the project.
func ProjectApprovals(in func(dir string) bool) (servers, plugins int) {
	s, _, _ := readMCPApprovals()
	for _, a := range s.Approvals {
		if in(a.Project) {
			servers++
		}
	}
	if st, err := PluginStore().State(); err == nil {
		for _, r := range st.Plugins {
			if slices.ContainsFunc(r.Projects, in) || slices.ContainsFunc(r.HooksOff, in) {
				plugins++
			}
		}
	}
	return servers, plugins
}

// MemoryBases are the folders with a folder of auto memory for each project:
// the one in the OnlyBash folder, and where autoMemoryDirectory says.
func MemoryBases() []string {
	home, err := filepath.Abs(Home())
	if err != nil {
		return nil
	}
	bases := []string{filepath.Join(home, "projects")}
	for _, path := range []string{SettingsPath(), ManagedSettingsPath()} {
		if s, err := readLayer(path); err == nil && s.AutoMemoryDirectory != "" {
			if base := memoryBase(s.AutoMemoryDirectory); !slices.Contains(bases, base) {
				bases = append(bases, base)
			}
		}
	}
	return bases
}
