package config

// Settings of Claude Code that say how the model writes, what of the
// instruction files counts and what the terminal shows (card P18).

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/filelist"
	"github.com/jymchng/onlybash/internal/memory"
	"github.com/jymchng/onlybash/internal/termtext"
)

const (
	maxLanguage    = 100   // characters of language
	maxAttribution = 2_000 // of each text of attribution

	// Limits of bashOutputMaxChars, as in Claude Code.
	minBashOutput, maxBashOutput = 4_000, 128_000
)

// Attribution is what the model adds to commit messages and to descriptions
// of pull requests. Nil leaves that to the model, "" is nothing.
type Attribution struct {
	Commit *string `json:"commit,omitempty"`
	PR     *string `json:"pr,omitempty"`
}

// UnmarshalJSON also takes false, for neither. sessionUrl is Claude Code's
// link to a session on its site, which there is none of here.
func (a *Attribution) UnmarshalJSON(data []byte) error {
	if string(data) == "false" {
		none := ""
		*a = Attribution{Commit: &none, PR: &none}
		return nil
	}
	var v struct {
		Commit, PR *string
		SessionURL *bool
	}
	if err := json.Unmarshal(data, &v); err != nil {
		return errs.Errorf("attribution must be false or an object with commit and pr as text")
	}
	*a = Attribution{Commit: v.Commit, PR: v.PR}
	return nil
}

// writingSettings are what the settings for a run in dir say about how the
// model writes. A later file wins, each part for itself.
type writingSettings struct {
	_        [0]func()
	language string
	texts    Attribution
	byAdmin  bool // the administrator wrote one of texts
	neither  bool // includeCoAuthoredBy: false
	bash     int
}

func writing(dir string, flag []*Settings) (w writingSettings) {
	for _, path := range runSettingsPaths(dir, flag) {
		s, err := readLayerOr(path, flag, readLayer)
		if err != nil {
			continue // the run says so where it reads its rules
		}
		if s.Language != "" {
			w.language = s.Language
		}
		if a := s.Attribution; a != nil {
			if a.Commit != nil {
				w.texts.Commit = a.Commit
			}
			if a.PR != nil {
				w.texts.PR = a.PR
			}
			w.byAdmin = path == ManagedSettingsPath()
		}
		if s.IncludeCoAuthoredBy != nil {
			w.neither = !*s.IncludeCoAuthoredBy
		}
		if s.BashOutputMaxChars > 0 {
			w.bash = min(max(s.BashOutputMaxChars, minBashOutput), maxBashOutput)
		}
	}
	return w
}

// runSettingsPaths are the settings files of a run in dir, the strongest last.
func runSettingsPaths(dir string, flag []*Settings) []string {
	project, dirs := memory.Project(dir)
	if project == "" {
		return withFlag([]string{SettingsPath(), ManagedSettingsPath()}, flag)
	}
	return withFlag(memorySettingsPaths(project, dirs), flag)
}

// WritingInstructions is what language and attribution tell the model, ""
// when they say nothing. A subagent answers the model, in any language.
func WritingInstructions(dir string, subagent bool, flag ...*Settings) string {
	w := writing(dir, flag)
	var lines []string
	if l := []rune(strings.TrimSpace(termtext.Printable(w.language))); len(l) > 0 && !subagent {
		lines = append(lines, "Always answer in "+string(l[:min(len(l), maxLanguage)])+", whatever language the user writes in: every message and explanation to the user. Code, commands, names and quoted output stay as they are.")
	}
	none := ""
	if w.neither && w.texts.Commit == nil && w.texts.PR == nil {
		w.texts = Attribution{Commit: &none, PR: &none}
	}
	add := func(text *string, what string) {
		switch {
		case text == nil:
		case strings.TrimSpace(*text) == "":
			lines = append(lines, "Add no line to any "+what+" you write that says who or what wrote it, such as Co-Authored-By.")
		default:
			lines = append(lines, "End each "+what+" you write with exactly this text:\n"+fmt.Sprintf("%.*s", maxAttribution, strings.TrimSpace(*text)))
		}
	}
	add(w.texts.Commit, "git commit message")
	add(w.texts.PR, "description of a pull request")
	if w.texts != (Attribution{}) && !w.byAdmin {
		lines = append(lines, "What the user or their instruction files say about these lines goes first.")
	}
	return strings.Join(lines, "\n")
}

// AutoModeDuringPlan is useAutoModeDuringPlan for a run in dir, on when it is
// not set. A file of the project can only turn it off.
func AutoModeDuringPlan(dir string, flag ...*Settings) bool {
	on := true
	for _, path := range runSettingsPaths(dir, flag) {
		s, err := readLayerOr(path, flag, readLayer)
		if err != nil || s.UseAutoModeDuringPlan == nil {
			continue
		}
		if *s.UseAutoModeDuringPlan && path != SettingsPath() && path != FlagPath && path != ManagedSettingsPath() {
			continue
		}
		on = *s.UseAutoModeDuringPlan
	}
	return on
}

// BashOutputLimit is bashOutputMaxChars for a run in dir, 0 when it is not set.
func BashOutputLimit(dir string, flag ...*Settings) int { return writing(dir, flag).bash }

// BashEditDiff is bashEditDiffEnabled for a run in dir, nil when it is not set.
// A file of the project can only say false. ONLYBASH_BASH_EDIT_DIFF goes first.
func BashEditDiff(dir string, flag ...*Settings) (on *bool) {
	if yes := envvar.Truthy("ONLYBASH_BASH_EDIT_DIFF"); yes || envvar.Falsy("ONLYBASH_BASH_EDIT_DIFF") {
		return &yes
	}
	for _, path := range runSettingsPaths(dir, flag) {
		s, err := readLayerOr(path, flag, readLayer)
		if err != nil || s.BashEditDiffEnabled == nil {
			continue
		}
		if *s.BashEditDiffEnabled && path != SettingsPath() && path != FlagPath && path != ManagedSettingsPath() {
			continue
		}
		on = s.BashEditDiffEnabled
	}
	return on
}

// managedInstructions are the administrator's instructions: CLAUDE.md beside
// the managed settings, and the setting claudeMd.
func managedInstructions() []memory.File {
	path := ManagedSettingsPath()
	files := []memory.File{{Root: filepath.Dir(path), Name: "CLAUDE.md", Scope: memory.ScopeManaged}}
	if s := ManagedOnly(); strings.TrimSpace(s.ClaudeMd) != "" {
		files = append(files, memory.File{Root: filepath.Dir(path), Name: filepath.Base(path), Scope: memory.ScopeManaged, Text: s.ClaudeMd})
	}
	return files
}

// excludes are the patterns of claudeMdExcludes of all files together.
func excludes(dir string, flag []*Settings) (out []string) {
	for _, path := range runSettingsPaths(dir, flag) {
		if s, err := readLayerOr(path, flag, readLayer); err == nil {
			out = append(out, s.ClaudeMdExcludes...)
		}
	}
	return out
}

// excluded reports whether a pattern names path, as it is written or with
// its links resolved.
func excluded(patterns []string, path string) bool {
	if len(patterns) == 0 {
		return false
	}
	paths := []string{filepath.ToSlash(path)}
	if real, err := filepath.EvalSymlinks(path); err == nil && real != path {
		paths = append(paths, filepath.ToSlash(real))
	}
	return slices.ContainsFunc(patterns, func(p string) bool {
		p = filepath.ToSlash(p)
		return slices.ContainsFunc(paths, func(name string) bool {
			if runtime.GOOS == "windows" {
				p, name = strings.ToLower(p), strings.ToLower(name)
			}
			return filelist.Match(p, name)
		})
	})
}
