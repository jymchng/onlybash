package server

import (
	"strings"

	"github.com/jymchng/onlybash/internal/config"
)

// addDirsKey is the task metadata with the folders of --add-dir and
// /add-dir: absolute paths, one per line.
const addDirsKey = "add_dirs"

// added are those of the folders named with --add-dir, in the metadata of a
// task, whose skills, commands and agents count for a run in dir (card #466):
// not the project's own, which count already. As a project's they need the
// source "project". The settings' additionalDirectories are not among them: a
// repository could name any folder there.
func (x *extensions) added(dir string, md map[string]string) (out []string) {
	if md[addDirsKey] == "" || !sourceCounts(md[sourcesKey], config.SourceProject) {
		return nil
	}
	have := config.ProjectFolders(dir)
	for _, d := range strings.Split(md[addDirsKey], "\n") {
		if d = x.projectDir(strings.TrimSpace(d)); d != "" && !config.InFolders(have, d) {
			have, out = append(have, d), append(out, d)
		}
	}
	return out
}

// folderOf is the folder that a skill or agent file of a run in dir belongs
// to: whether the person trusts it is asked about that one.
func folderOf(added, dir string) string {
	if added != "" {
		return added
	}
	return dir
}
