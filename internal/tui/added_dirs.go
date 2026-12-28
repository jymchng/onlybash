package tui

import (
	"path/filepath"
	"slices"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
)

// folders are those whose skills and agents a conversation has beside its
// project's.
func (o *Options) folders() client.Folders {
	return client.Folders{Plugins: o.PluginDirs, Added: slices.Clone(o.AddDirs), Sources: o.SettingSources}
}

// fromAdded says in a menu which folder of --add-dir something is from; ""
// for the project's own and the person's.
func fromAdded(dir string) string {
	if dir == "" {
		return ""
	}
	return "from " + filepath.Base(dir)
}

// permissionsKey is handlePermissionsKey, which may add or remove a folder:
// the menus follow it.
func (m *model) permissionsKey(msg tea.KeyMsg) tea.Cmd {
	had := len(m.opts.AddDirs)
	cmd := m.handlePermissionsKey(msg)
	if len(m.opts.AddDirs) != had {
		cmd = tea.Batch(cmd, m.loadSkills(false))
	}
	return cmd
}
