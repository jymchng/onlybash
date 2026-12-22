package skills

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/jymchng/onlybash/internal/frontmatter"
)

// Skills and commands from plugins. They are named "plugin:name", their
// metadata is read leniently (a command needs no frontmatter), and the
// plugin's path variables are filled in when the body is loaded.

// pluginSource is how a plugin skill's body is produced.
type pluginSource struct {
	inline *string           // the body, for a command written in the manifest
	vars   *strings.Replacer // ${CLAUDE_PLUGIN_ROOT} and friends
}

// PluginSkill describes one skill or command of a plugin.
type PluginSkill struct {
	Plugin string
	// Name is the part after "plugin:".
	Name string
	// Doc is the Markdown document, frontmatter included.
	Doc string
	// File is the document's path; "" for a command written in the manifest.
	File string
	// Command marks a single-file command: files beside it are not its own.
	Command bool
	// Vars are pairs of a variable and its value, as strings.NewReplacer.
	Vars []string
}

// FromPlugin builds the skill for a plugin's SKILL.md or command file.
func FromPlugin(p PluginSkill) Skill {
	meta, body, err := frontmatter.Split(p.Doc)
	if err != nil { // no frontmatter: the whole file is the prompt
		meta, body = map[string]string{}, p.Doc
	}
	s := Skill{
		Name:           p.Plugin + ":" + p.Name,
		Description:    meta["description"],
		Scope:          ScopePlugin,
		Source:         p.Plugin,
		Plugin:         p.Plugin,
		ArgumentHint:   meta["argument-hint"],
		UserInvocable:  !isFalse(meta["user-invocable"]),
		ModelInvocable: !isTrue(meta["disable-model-invocation"]),
		source:         pluginSource{vars: strings.NewReplacer(p.Vars...)},
	}
	if p.File != "" {
		s.Dir = filepath.Dir(p.File)
	}
	switch {
	case p.File == "":
		s.File = "plugin.json"
		s.source.inline = &body
	case p.Command:
		s.File = p.File
	}
	if s.Description == "" { // as Claude Code: the first line of the prompt
		for _, l := range strings.Split(body, "\n") {
			if l = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(l), "#")); l != "" {
				s.Description = l
				break
			}
		}
	}
	if r := []rune(s.Description); len(r) > MaxDescriptionLen {
		s.Description = string(r[:MaxDescriptionLen])
	}
	for _, f := range strings.FieldsFunc(meta["allowed-tools"], func(r rune) bool { return r == ',' || r == ' ' }) {
		if f = strings.Trim(f, `"'[]`); f != "" {
			s.AllowedTools = append(s.AllowedTools, f)
		}
	}
	return s
}

func (s Skill) pluginBody() (string, error) {
	var body string
	if s.source.inline != nil {
		body = *s.source.inline
	} else {
		path := s.File
		if path == "" {
			path = filepath.Join(s.Dir, FileName)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return "", err
		}
		body = string(data)
		if _, b, err := frontmatter.Split(body); err == nil {
			body = b
		}
	}
	if s.source.vars != nil {
		body = s.source.vars.Replace(body)
	}
	if len(body) > MaxBodyBytes {
		body = body[:MaxBodyBytes] + "\n… (truncated)"
	}
	return strings.TrimSpace(body), nil
}
