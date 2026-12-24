package skills

import "path/filepath"

// Skills and commands from plugins. They are named "plugin:name", their
// metadata is read leniently (a command needs no frontmatter), and the
// plugin's path variables are filled in when the body is loaded.

// pluginSource is how a plugin skill's body is produced.
type pluginSource struct {
	inline *string  // the body, for a command written in the manifest
	vars   []string // ${CLAUDE_PLUGIN_ROOT} and friends: pairs of a name and its value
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
	s, _, body, _ := parse(p.Doc) // no frontmatter: the whole file is the prompt
	s.Name = p.Plugin + ":" + p.Name
	if s.Hooks != nil || s.HooksError != "" {
		s.Hooks, s.HooksError, s.Unused = nil, "", append(s.Unused, "hooks (a plugin has them in hooks/hooks.json)")
	}
	s.Scope, s.Source, s.Plugin = ScopePlugin, p.Plugin, p.Plugin
	s.source = pluginSource{vars: p.Vars}
	s.AllowedTools = s.Rules(p.Vars...)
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
	return s
}
