package saved

import (
	_ "embed"
	"path/filepath"
	"strings"

	"github.com/jymchng/onlybash/internal/errs"
)

//go:embed deep-research.js
var deepResearch string

// DeepResearch is the workflow that comes with OnlyBash. It needs web search.
func DeepResearch() Workflow {
	w, _ := Parse(deepResearch) // TestDeepResearch
	w.Bundled = true
	return w
}

// OfPlugin reads the scripts of a plugin, files relative to its folder. They
// are named PLUGIN:NAME, and count as the person's own: who installs a plugin
// approves its content.
func OfPlugin(plugin, root string, files []string) (found []Workflow, problems []error) {
	for _, f := range files {
		w, err := read(filepath.Join(root, filepath.FromSlash(f)))
		if err != nil {
			problems = append(problems, errs.Errorf("plugin %s: %s: %w", plugin, f, err))
			continue
		}
		w.Plugin, w.Name = plugin, plugin+":"+w.Name
		if _, twice := Find(found, w.Name); !twice {
			found = append(found, w)
		}
	}
	return found, problems
}

// FileName is the file for a copy of w: a plugin's name is not part of it.
func (w Workflow) FileName() string {
	return w.Name[strings.LastIndexByte(w.Name, ':')+1:] + ".js"
}

// Known reports whether w has a name that lasts, so that an answer about it
// can hold for the next time.
func (w Workflow) Known() bool { return w.File != "" || w.Bundled }
