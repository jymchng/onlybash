package config

// Output styles, as in Claude Code
// (https://code.claude.com/docs/en/output-styles): instructions to the model
// about role, tone and format. A style is only text. It is given to the model
// and nothing else reads it, so it can add no tool, loosen no rule and start
// no command.

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/frontmatter"
	"github.com/jymchng/onlybash/internal/termtext"
)

const maxStyleBytes = 64 << 10 // of one file

const insightStyle = `Explain while you work: next to the code it is about, give two or three points on why it is done this way. Prefer what is particular to this codebase or this change over general programming knowledge. Put them in the conversation, never in the files, in a block like this:

★ Insight ─────────────────────────────────────
- point
─────────────────────────────────────────────────

These blocks may make an answer longer than it would otherwise be.
`

var builtinStyles = []*core.OutputStyle{
	{Name: "default", Description: "Short, direct answers for software engineering"},
	{Name: "Proactive", Description: "Starts at once and decides routine questions itself", KeepCoding: true, Prompt: `Start on a task as soon as it is given. Settle routine questions with a sensible assumption, name it in a few words and carry on; the user corrects you if it is wrong. Leave plan mode alone unless the user asks for a plan. Keep questions for what only the user can know.
This is about momentum, not permission: talk to the user before anything that deletes data or changes a shared or production system, and respect the permission mode and every refusal.
`},
	{Name: "Concise", Description: "Leads with the result, without preamble or recap", KeepCoding: true, Prompt: `Keep answers short. The first sentence says what happened or what the answer is. Leave out lead-ins, a narration of the steps and a closing summary; a simple question gets one to three sentences.
Only the wording shrinks, not the work. Write in full when the user asks for an explanation or detail, and whatever the user needs to act safely: errors, output of failing tests, security warnings, and what a destructive action would do.
`},
	{Name: "Explanatory", Description: "Adds short insights on why the code is as it is", KeepCoding: true, Prompt: insightStyle},
	{Name: "Learning", Description: "Explains, and leaves small pieces of code for you to write", KeepCoding: true, Prompt: insightStyle + `
The user also wants practice. Write the routine code yourself, and leave to the user a few lines where a real decision lies, such as error handling, a data structure or business logic with more than one good answer. Mark the place in the file with a comment TODO(human), one at a time, and ask for it like this:

● Learn by Doing
Context: what is there already, and why this piece matters
Your Task: the file and function, and what to write; mention TODO(human)
Guidance: what to weigh, without the solution

Then end your turn and wait. When the user is done, give one insight on their code and continue with the task.
`},
}

// OutputStyles are the styles for a session in dir, the default first. The
// first of a name counts: the administrator's, the project's, the nearest
// folder first, the person's, then the built-in one. sources (all when empty) limits them as in --setting-sources. A project's count only when the
// person trusts it; withheld says that there are some that do not.
func OutputStyles(dir string, sources []string) (list []*core.OutputStyle, withheld bool) {
	list = readStyles(slices.Clone(builtinStyles), filepath.Dir(ManagedSettingsPath()), false)
	if usesSource(sources, SourceProject) && !isHomeFolder(dir) {
		trusted := TrustedRepository(dir)
		for _, f := range ProjectFolders(dir) {
			if trusted {
				list = readStyles(list, f, true)
			} else if len(readStyles(nil, f, true)) > 0 {
				withheld = true
			}
		}
	}
	if usesSource(sources, SourceUser) {
		// Home is a .onlybash folder itself, though it may have another name.
		list = readStyleFolder(list, Home(), "output-styles", false)
		if home, err := os.UserHomeDir(); err == nil {
			list = readStyleFolder(list, home, claudeStyles, false)
		}
	}
	on, _ := Plugins(dir) // reads one missing file when there are none
	for _, p := range on {
		for _, f := range p.Styles {
			full := filepath.Join(p.Root, filepath.FromSlash(f))
			file, err := os.Open(full)
			if err != nil {
				continue
			}
			s := readStyle(file, strings.TrimSuffix(filepath.Base(full), ".md"))
			if s.Name = p.Name + ":" + s.Name; findStyle(list, s.Name) == nil {
				list = append(list, s)
			}
		}
	}
	return list, withheld
}

func usesSource(sources []string, s string) bool {
	return len(sources) == 0 || slices.Contains(sources, s)
}

//go:noinline
func findStyle(list []*core.OutputStyle, name string) *core.OutputStyle {
	for _, s := range list {
		if strings.EqualFold(s.Name, name) {
			return s
		}
	}
	return nil
}

var claudeStyles = filepath.Join(".claude", "output-styles")

func readStyles(list []*core.OutputStyle, base string, inside bool) []*core.OutputStyle {
	return readStyleFolder(readStyleFolder(list, base, filepath.Join(ProjectDir, "output-styles"), inside), base, claudeStyles, inside)
}

// readStyleFolder adds the styles in base/sub to list. With inside, no link
// leads out of base.
func readStyleFolder(list []*core.OutputStyle, base, sub string, inside bool) []*core.OutputStyle {
	files, _ := os.ReadDir(filepath.Join(base, sub))
	for _, f := range files {
		name, ok := strings.CutSuffix(f.Name(), ".md")
		if !ok {
			continue
		}
		path := filepath.Join(sub, f.Name())
		full := filepath.Join(base, path)
		if fi, err := os.Stat(full); err != nil || !fi.Mode().IsRegular() {
			continue
		}
		open := func() (*os.File, error) { return os.Open(full) }
		if inside {
			open = func() (*os.File, error) { return os.OpenInRoot(base, path) }
		}
		file, err := open()
		if err != nil {
			continue
		}
		s := readStyle(file, name)
		if old := findStyle(list, s.Name); old == nil {
			list = append(list, s)
		} else if i := slices.Index(builtinStyles, old); i > 0 { // the default stays
			list[i] = s
		}
	}
	return list
}

// readStyle reads and closes a style file; name is its own.
func readStyle(file *os.File, name string) *core.OutputStyle {
	data, _ := io.ReadAll(io.LimitReader(file, maxStyleBytes))
	_ = file.Close()
	meta, body, err := frontmatter.Split(string(data))
	if err != nil { // as in Claude Code: the file counts, its fields do not
		body = string(data)
	}
	if n := meta["name"]; n != "" {
		name = n
	}
	keep, _ := frontmatter.Bool(meta["keep-coding-instructions"])
	return &core.OutputStyle{Name: styleLabel(name), Description: styleLabel(meta["description"]),
		Prompt: strings.TrimSpace(body) + "\n", KeepCoding: keep}
}

// styleLabel is a text of a style file for one line of a terminal.
func styleLabel(s string) string {
	return fmt.Sprintf("%.200s", termtext.Printable(strings.ReplaceAll(strings.TrimSpace(s), "\n", " ")))
}

// lastSet is a setting for a session in dir and the file that has it: the
// managed settings before --settings, the project's settings.local.json, its
// settings.json and the person's.
func lastSet(dir string, sources []string, flag *Settings, get func(*Settings) string) (value, from string) {
	paths := [4]string{SettingsPath(), "", "", ManagedSettingsPath()}
	if dir != "" {
		paths[1], paths[2] = projectSettingsPaths(dir)
	}
	for i, p := range paths {
		if i == 3 && flag != nil && get(flag) != "" {
			value, from = get(flag), FlagPath
		}
		if p == "" || i < 3 && !usesSource(sources, [...]string{SourceUser, SourceProject, SourceLocal}[i]) {
			continue
		}
		if s, err := settledLayer(p, 1); err == nil && get(s) != "" {
			value, from = get(s), p
		}
	}
	return value, from
}

// MainAgent is the setting agent for a session in dir, and the file it is in.
func MainAgent(dir string, sources []string, flag *Settings) (name, from string) {
	return lastSet(dir, sources, flag, func(s *Settings) string { return strings.TrimSpace(s.Agent) })
}

// ActiveOutputStyle is the style for a session in dir: the setting
// outputStyle of the managed settings, else of --settings, the project's
// settings.local.json, its settings.json or the person's. When there is no
// style of that name it is the default, and problem says so.
func ActiveOutputStyle(dir string, sources []string, flag ...*Settings) (style *core.OutputStyle, problem string) {
	name, from := lastSet(dir, sources, flagLayer(flag), func(s *Settings) string { return s.OutputStyle })
	if name == "" || name == builtinStyles[0].Name {
		return builtinStyles[0], ""
	}
	list, withheld := OutputStyles(dir, sources)
	if s := findStyle(list, name); s != nil {
		return s, ""
	}
	return builtinStyles[0], "outputStyle in " + plain(from) + ": " + noStyle(name, list, withheld) + " The default style is used."
}

const stylesWithheld = " The project's own styles are not used: that takes a git repository you trust (onlybash trust)."

func noStyle(name string, list []*core.OutputStyle, withheld bool) string {
	text := "There is no output style " + plain(name) + ". There are: "
	for i, s := range list {
		if i > 0 {
			text += ", "
		}
		text += s.Name
	}
	text += "."
	if withheld {
		text += stylesWithheld
	}
	return text
}

// OutputStyleCommand is /output-style [name] in dir ("" for none): it lists
// the styles, or saves one in the project's settings.local.json.
func OutputStyleCommand(dir, name string) (string, error) {
	list, withheld := OutputStyles(dir, nil)
	if name == "" {
		active, text := ActiveOutputStyle(dir, nil, &Settings{})
		text += "\nOutput styles (choose one with /output-style <name>):"
		for _, s := range list {
			mark := "\n  "
			if s.Name == active.Name {
				mark = "\n✔ "
			}
			text += mark + s.Name + " · " + s.Description
		}
		if withheld {
			text += "\n" + stylesWithheld
		}
		return strings.TrimSpace(text), nil
	}
	s := findStyle(list, name)
	if s == nil {
		return "", errors.New(noStyle(name, list, withheld))
	}
	path := SettingsPath()
	if dir != "" {
		path = LocalProjectSettingsPath(dir)
	}
	if err := editSettingsAt(path, "outputStyle", func(raw map[string]any) { raw["outputStyle"] = s.Name }); err != nil {
		return "", err
	}
	if now, _ := ActiveOutputStyle(dir, nil, &Settings{}); now.Name != s.Name {
		return "", errors.New("Saved in " + plain(path) + ", but other settings decide: the style is " + now.Name + ".")
	}
	return "Output style set to " + s.Name + ". It counts from your next message.", nil
}
