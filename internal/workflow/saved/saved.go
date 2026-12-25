// Package saved finds workflow scripts in files (PRD-081) and keeps what the
// person approved of them.
package saved

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/workflow/script"
)

// Workflow is a script and where it is from.
type Workflow struct {
	script.Meta
	// Source is the script itself: what is shown, approved and run is this,
	// whatever the file says by then.
	Source string
	File   string // "" for one the model wrote
	// Project is the top of the repository that the file came with, "" for
	// the person's own.
	Project string
}

// Discover finds the workflows of the person's folders (each may have a
// workflows folder) and of a project's, the nearest first. A project's goes
// before a person's of the same name, as in Claude Code.
func Discover(own, project []string) (found []Workflow, problems []error) {
	seen := map[string]bool{}
	names := map[string]bool{}
	look := func(dir, top string) {
		dir = filepath.Join(dir, "workflows")
		if seen[dir] {
			return
		}
		seen[dir] = true
		files, _ := filepath.Glob(filepath.Join(globQuoted(dir), "*.js"))
		slices.Sort(files)
		for _, f := range files {
			w, err := read(f)
			if err != nil {
				problems = append(problems, errs.Errorf("%s: %w", f, err))
				continue
			}
			if !names[w.Name] {
				names[w.Name] = true
				w.Project = top
				found = append(found, w)
			}
		}
	}
	var mine [][2]string
	for _, d := range own {
		if filepath.IsAbs(d) {
			mine = append(mine, [2]string{d, ""})
		}
	}
	for _, f := range project {
		for _, d := range []string{".onlybash", ".claude"} {
			d = filepath.Join(f, d)
			if !slices.ContainsFunc(mine, func(m [2]string) bool { return m[0] == d }) {
				look(d, project[len(project)-1])
			}
		}
	}
	for _, m := range mine {
		look(m[0], "")
	}
	slices.SortFunc(found, func(a, b Workflow) int { return strings.Compare(a.Name, b.Name) })
	return found, problems
}

// globQuoted takes the meaning from the characters of a folder's name that
// have one in a pattern.
func globQuoted(dir string) string {
	if os.PathSeparator == '\\' {
		return dir // there is no way to on Windows
	}
	return strings.NewReplacer(`\`, `\\`, "*", `\*`, "?", `\?`, "[", `\[`).Replace(dir)
}

func read(file string) (w Workflow, err error) {
	fi, err := os.Stat(file)
	if err != nil {
		return w, err
	}
	if !fi.Mode().IsRegular() || fi.Size() > script.MaxScript {
		return w, errs.Errorf("not a file of at most %d KB", script.MaxScript>>10)
	}
	b, err := os.ReadFile(file)
	if err != nil {
		return w, err
	}
	w, err = Parse(string(b))
	w.File = file
	return w, err
}

// Parse is a workflow whose script is src.
func Parse(src string) (Workflow, error) {
	m, err := script.ReadMeta(src)
	return Workflow{Meta: m, Source: src}, err
}

// Find is the workflow of that name.
func Find(all []Workflow, name string) (Workflow, bool) {
	name = strings.TrimPrefix(strings.TrimSpace(name), "/")
	i := slices.IndexFunc(all, func(w Workflow) bool { return w.Name == name })
	if i < 0 {
		return Workflow{}, false
	}
	return all[i], true
}

// record is where the answers about w in the project of folder are kept: with
// those about hooks, which nothing the agent does may write. One about a
// repository's file holds for that content only; one about the person's own
// file, for the file.
func (w Workflow) record(folder string) hooks.Source {
	s := hooks.Source{Project: folder, File: "workflow:" + w.File, Hash: "any"}
	if w.Project != "" {
		sum := sha256.Sum256([]byte(w.Source))
		s.Project, s.Hash = w.Project, "sha256:"+hex.EncodeToString(sum[:])
	}
	return s
}

// Approved reports whether the person said not to ask again about w in
// folder.
func (w Workflow) Approved(folder string) bool {
	return w.File != "" && folder != "" && hooks.WasApproved(w.record(folder))
}

// Changed reports whether an earlier content of w's file was approved.
func (w Workflow) Changed(folder string) bool {
	return w.Project != "" && hooks.WasDecided(w.record(folder)) && !w.Approved(folder)
}

// Approve keeps that the person need not be asked about w in folder again.
func (w Workflow) Approve(folder string) error {
	if w.File == "" || folder == "" {
		return errs.Errorf("only a saved workflow can be approved for good")
	}
	return hooks.Decide(w.record(folder), hooks.Approved)
}

// inAuto is kept once the person has said yes to a workflow in auto mode.
var inAuto = hooks.Source{Project: "~", File: "workflows in auto mode", Hash: "any"}

// AutoAllowed reports whether auto mode starts workflows without a question.
func AutoAllowed() bool { return hooks.WasApproved(inAuto) }

// AllowAuto makes it so.
func AllowAuto() error { return hooks.Decide(inAuto, hooks.Approved) }
