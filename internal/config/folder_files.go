package config

import (
	"os"
	"path/filepath"
	"slices"

	"github.com/jymchng/onlybash/internal/mcp"
	"github.com/jymchng/onlybash/internal/termtext"
)

// FolderFile is a settings file that the question about a folder names.
type FolderFile struct {
	Path    string   // below the folder asked about, printable
	Runs    []string // the settings in it that can run commands
	Problem bool     // it cannot be read, so nobody knows
}

// settingsFiles are the files of a project's folder that hold settings.
func settingsFiles(dir string) []string {
	shared, local := projectSettingsPaths(dir)
	return []string{shared, local, filepath.Join(dir, mcp.ProjectFile)}
}

// folderFiles are those of paths, below root, that there are. Only which
// settings they hold is taken from them: no text of theirs goes into the
// question.
func folderFiles(root string, paths ...string) (out []FolderFile) {
	for _, path := range paths {
		if _, err := os.Lstat(path); os.IsNotExist(err) || samePath(path, SettingsPath()) {
			continue // the latter is the person's own
		}
		f := FolderFile{Path: termtext.Printable(path)}
		if rel, err := filepath.Rel(root, path); err == nil && filepath.IsLocal(rel) {
			f.Path = termtext.Printable(filepath.ToSlash(rel))
		}
		if filepath.Base(path) == mcp.ProjectFile {
			servers, err := mcp.ReadProjectFile(filepath.Dir(path))
			if f.Problem = err != nil; len(servers) > 0 {
				f.Runs = []string{"mcpServers"}
			}
		} else if s, err := readKnown(path); err != nil {
			f.Problem = true
		} else {
			f.Runs = s.runs(filepath.Base(path) == LocalSettingsFile)
		}
		out = append(out, f)
	}
	return out
}

// runs names the settings of s that can run commands. In a file that is not
// local only those with an approval of their own count.
func (s *Settings) runs(local bool) (keys []string) {
	add := func(on bool, key string) {
		if on {
			keys = append(keys, key)
		}
	}
	add(len(s.Hooks) > 0 && string(s.Hooks) != "null" && string(s.Hooks) != "{}", "hooks")
	add(len(s.MCPServers) > 0, "mcpServers")
	add(len(s.EnabledPlugins) > 0, "enabledPlugins")
	if !local {
		return keys
	}
	helper := s.APIKeyHelper != ""
	for _, p := range s.Providers {
		helper = helper || p.APIKeyHelper != ""
	}
	add(helper, "apiKeyHelper")
	add(s.AWSAuthRefresh != "", "awsAuthRefresh")
	add(s.AWSCredentialExport != "", "awsCredentialExport")
	add(s.GCPAuthRefresh != "", "gcpAuthRefresh")
	add(s.StatusLine.Run() != "", "statusLine")
	add(s.FileSuggestion.Run() != "", "fileSuggestion")
	add(len(s.Env) > 0, "env") // such as GIT_SSH_COMMAND
	slices.Sort(keys)
	return keys
}

// UserInterfaceLanguage is interfaceLanguage in the person's own settings, for
// what is shown before a folder's settings may be read.
func UserInterfaceLanguage() string {
	s, err := readKnown(SettingsPath())
	if err != nil || homeless() || !slices.Contains(InterfaceLanguages(), s.InterfaceLanguage) {
		return ""
	}
	return s.InterfaceLanguage
}

// UserScreenReader is axScreenReader in the person's own settings, for what is
// shown before a folder's settings may be read.
func UserScreenReader() bool {
	s, err := readKnown(SettingsPath())
	return err == nil && !homeless() && s.AxScreenReader != nil && *s.AxScreenReader
}
