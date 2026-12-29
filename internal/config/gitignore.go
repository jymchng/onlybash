package config

import "slices"

// ListsIgnored reports whether respectGitignore is false for a project: then
// the files that git ignores are offered after @, too.
func ListsIgnored(projectDir string, flag *Settings) (bool, error) {
	files := []string{SettingsPath()}
	if projectDir != "" {
		shared, local := projectSettingsPaths(projectDir)
		files = append(files, shared, local)
	}
	lists := false
	take := func(s *Settings) {
		if s != nil && s.RespectGitignore != nil {
			lists = !*s.RespectGitignore
		}
	}
	for _, p := range slices.Compact(files) {
		s, err := readKnown(p)
		if err != nil {
			return false, err
		}
		take(s)
	}
	take(flag)
	managed, err := readKnown(ManagedSettingsPath())
	if err != nil {
		return false, err
	}
	take(managed)
	return lists, nil
}
