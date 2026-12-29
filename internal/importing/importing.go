// Package importing brings over what a person set up for another coding agent
// (/import, onlybash import): settings, instructions, MCP servers, commands,
// agents and skills. Four rules hold for all of it. No login is copied or shown: its name
// is. What is there stays, unless the person says so about it. A server starts
// only once the person turned it on or approved it. And what comes from a
// project's files goes to the project's files, never to the person's own.
//
// import.js reads the other agents' files and says what they are here. It is a
// script because that is a third of the size of the same in Go. It finds no
// file by itself: all reading, all writing and the last look at a server's
// entry are here.
package importing

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/dop251/goja"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/frontmatter"
	"github.com/jymchng/onlybash/internal/lazyregexp"
	"github.com/jymchng/onlybash/internal/mcp"
	"github.com/jymchng/onlybash/internal/memory"
	"github.com/jymchng/onlybash/internal/termtext"
)

// Usage are the words after /import and onlybash import.
const Usage = "[claude|codex|gemini|cursor] [--dry-run] [--yes]"

// Sources are the agents whose files are known, from their public
// documentation; see research/claude-code-gaps/import.md.
var Sources = []string{"claude", "codex", "gemini", "cursor"}

// packed is import.js without its comments. After a change:
// go generate ./internal/importing
//
//go:generate sh -c "sed 's/^ *//; /^\\/\\//d' import.js | gzip -9n > import.js.gz"
//go:embed import.js.gz
var packed []byte

const (
	maxFile = 1 << 20
	outside = "is a link that leads out of the project"
)

// Place is where things are looked for and go to.
type Place struct {
	Home string // the person's home folder
	Own  string // OnlyBash's folder in it
	// Project is the folder with the project's files.
	Project string
	Env     func(string) string
	// Repo is the main checkout of the project, and Notes OnlyBash's folder
	// with what it learned about it; "" when there is none.
	Repo, Notes string
}

// Here is the place of this process, for a project.
func Here(project string) *Place {
	home, _ := os.UserHomeDir()
	p := &Place{Home: home, Own: config.Home(), Project: project, Env: os.Getenv}
	if _, notes, err := config.ProjectMemory(project); err == nil && notes != nil {
		if root, _ := memory.Project(project); root != "" {
			p.Repo, p.Notes = config.NotesProject(root), notes.Dir
		}
	}
	return p
}

// Item is one thing that can be brought over.
type Item struct {
	Kind, Name string
	To         string // a full path
	Title      string
	// Lines say where it goes and what the person should know of it.
	Lines string
	// Done says that it was imported and what is left to do, Kept that what
	// is there under this name stays.
	Done, Kept string
	Replaces   bool // something else is there under this name
	Unsure     bool // only for who picks it

	Project bool
	Text    string
	Append  string // set when Text goes to the end of a file
	Files   []struct {
		Name, From string
		Run        bool
	}
	Server *mcp.ServerConfig
	Local  bool // the server is the person's own, for this project
	// Settings are values for the settings file To.
	Settings []config.SettingEdit
}

// Found is what a look at the other agents' files gives.
type Found struct {
	Items []*Item
	// Text is all of it, with a number for each item, and Rest what was
	// found besides them.
	Text, Rest string
	place      *Place
}

// Words reads what was typed after the command.
func Words(args []string) (sources []string, dry, yes bool, err error) {
	for _, a := range args {
		switch {
		case a == "--dry-run":
			dry = true
		case a == "--yes" || a == "-y":
			yes = true
		case sources == nil && slices.Contains(Sources, a):
			sources = []string{a}
		default:
			return nil, false, false, errs.Errorf("%q is not known here. Usage: import %s", a, Usage)
		}
	}
	return sources, dry, yes, nil
}

// Scan looks for what the sources (none: all of them) have, and writes nothing.
func Scan(p *Place, sources ...string) *Found {
	if len(sources) == 0 {
		sources = Sources
	}
	f := &Found{place: p}
	text, err := p.script(sources)
	if err == nil {
		err = json.Unmarshal([]byte(text.String()), f)
	}
	if err != nil {
		return &Found{Text: "The files could not be read: " + err.Error()}
	}
	return f
}

// script runs import.js, which gives its reader of TOML without sources.
func (p *Place) script(sources any) (goja.Value, error) {
	src := &bytes.Buffer{}
	r, err := gzip.NewReader(bytes.NewReader(packed))
	if err == nil {
		_, err = io.Copy(src, r)
	}
	if err != nil {
		return nil, err
	}
	vm := goja.New()
	defer time.AfterFunc(10*time.Second, func() { vm.Interrupt("it takes too long") }).Stop()
	main, err := vm.RunScript("import.js", src.String())
	if err != nil {
		return nil, err
	}
	place := map[string]string{"home": p.Home, "own": p.Own, "project": p.Project, "codex": p.Env("CODEX_HOME"), "gemini": p.Env("GEMINI_CLI_HOME"),
		"claude": p.Env("CLAUDE_CONFIG_DIR"), "repo": p.Repo, "notes": p.Notes}
	if inside(p.Home, p.Project) && inside(p.Project, p.Home) {
		place["project"] = "" // nothing in the home folder is a project's
	}
	for k, v := range place {
		if v != "" {
			place[k] = filepath.ToSlash(filepath.Clean(v))
		}
	}
	if sources != nil {
		sources = vm.ToValue(sources)
	}
	run, _ := goja.AssertFunction(main)
	return run(nil, vm.ToValue(func(c goja.FunctionCall) goja.Value {
		if v := p.host(c.Argument(0).String(), c.Argument(1).String(), c.Argument(2)); v != nil {
			return vm.ToValue(v)
		}
		return nil
	}), vm.ToValue(place), vm.ToValue(sources))
}

// host is all that the script can ask for.
func (p *Place) host(what, name string, arg goja.Value) any {
	switch what {
	case "read":
		return p.read(name, arg.ToBoolean())
	case "list":
		return p.list(name, arg.ToBoolean())
	case "join":
		return path.Join(name, arg.String())
	case "check":
		return check(name, arg.String())
	case "setting", "project", "rule", "env", "own", "claude":
		if s := claudes(what, name, arg.String()); s != "" {
			return s
		}
		return nil
	}
	meta, body, err := frontmatter.Split(name)
	if err != nil {
		return nil
	}
	b, _ := json.Marshal([]any{meta, body})
	return string(b)
}

// read is nil for a file that is not there, else a mark and the text: + for
// text, ~ for other bytes, and - for why it cannot be used.
func (p *Place) read(path string, project bool) any {
	fi, err := os.Stat(path)
	switch {
	case project && !inside(p.Project, path):
		return "-" + outside
	case os.IsNotExist(err):
		return nil
	case err == nil && (!fi.Mode().IsRegular() || fi.Size() > maxFile):
		return "-is no file, or larger than 1 MB"
	}
	data, err := os.ReadFile(path)
	switch {
	case err != nil:
		return "-cannot be read"
	case utf8.Valid(data):
		return "+" + string(data)
	}
	runes := make([]rune, len(data))
	for i, b := range data {
		runes[i] = rune(b)
	}
	return "~" + string(runes)
}

// list are the entries of a folder, each after a letter: d for a folder, f
// for a file, x for one that can be run, D for a link to a folder, l for the rest.
func (p *Place) list(dir string, project bool) []string {
	if project && !inside(p.Project, dir) {
		return nil
	}
	entries, _ := os.ReadDir(dir)
	out := make([]string, len(entries))
	for i, e := range entries {
		kind := "l"
		fi, err := os.Stat(filepath.Join(dir, e.Name()))
		switch {
		case err != nil:
		case e.IsDir():
			kind = "d"
		case fi.IsDir():
			kind = "D"
		case e.Type().IsRegular() && fi.Mode()&0o100 != 0:
			kind = "x"
		case e.Type().IsRegular():
			kind = "f"
		}
		out[i] = kind + e.Name()
	}
	return out
}

// refRE is all that a header or a variable of an imported server may be.
var refRE = lazyregexp.New(`(?i)(?:\b(?:bearer|basic) +)?\$\{\w+(?::-)?\}`)

// check says why an entry that the script made is not taken, or "".
func check(name, entry string) string {
	var c mcp.ServerConfig
	if json.Unmarshal([]byte(refRE.ReplaceAllString(entry, "")), &c) != nil || !mcp.ValidName(name) {
		return "a server's name has letters, digits, - and _ only"
	}
	if c.Command+c.URL == "" || strings.HasPrefix(c.Command, "-") {
		return "has no command and no address that can be used"
	}
	// What `mcp get` would hide is a login that was missed.
	a, _ := json.Marshal(c)
	b, _ := json.Marshal(c.Hidden())
	bad := !bytes.Equal(a, b)
	for _, v := range c.Env {
		bad = bad || v != ""
	}
	if bad {
		return "has what may be a key. Add it with: onlybash mcp add"
	}
	return ""
}

// inside reports whether path, or the nearest folder above it that is there,
// is below top once all links are followed.
func inside(top, path string) bool {
	top, err := filepath.EvalSymlinks(top)
	if err != nil {
		return false
	}
	for ; ; path = filepath.Dir(path) {
		if real, err := filepath.EvalSymlinks(path); err == nil {
			rel, err := filepath.Rel(top, real)
			return err == nil && filepath.IsLocal(rel)
		}
		if _, err := os.Lstat(path); err == nil || path == filepath.Dir(path) { // a link to nothing
			return false
		}
	}
}

// there reports whether something that is not this item is in its place.
func (p *Place) there(it *Item) bool {
	if it.Settings != nil {
		return false // config.ApplySettings looks
	}
	if it.Server == nil {
		_, err := os.Lstat(it.To)
		return err == nil && it.Append == ""
	}
	var file struct{ McpServers map[string]any }
	data, err := os.ReadFile(it.To)
	if err != nil {
		return false
	}
	return json.Unmarshal(data, &file) != nil || file.McpServers[it.Name] != nil
}

// Apply brings an item over. What is there already is replaced only with
// replace, the person's word on this item.
func (p *Place) Apply(it *Item, replace bool) error {
	switch {
	case it.Project && !inside(p.Project, it.To):
		return errs.Errorf("%s "+outside, it.To)
	case !replace && p.there(it):
		return errs.Errorf("it is there already and was not replaced")
	case it.Server != nil:
		scope := mcp.ScopeUser
		if it.Local {
			scope = mcp.ScopeLocal
		} else if it.Project {
			scope = mcp.ScopeProject
		}
		return config.SetMCPServer(scope, p.Project, it.Name, it.Server)
	case it.Settings != nil:
		return config.ApplySettings(it.To, it.Settings, replace)
	case it.Append != "":
		before, err := os.ReadFile(it.To)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if !utf8.Valid(before) {
			return errs.Errorf("%s is not saved as UTF-8", it.To)
		}
		if len(before) > 0 {
			it.Text = strings.TrimRight(string(before), "\n") + "\n\n" + it.Text
		}
	}
	if it.Text != "" {
		return p.write(it, it.To, []byte(it.Text), false)
	}
	for _, f := range it.Files {
		data, err := os.ReadFile(f.From)
		if err == nil {
			err = p.write(it, filepath.Join(it.To, f.Name), data, f.Run)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (p *Place) write(it *Item, to string, data []byte, run bool) error {
	mode := fs.FileMode(0o600)
	if it.Project {
		mode = 0o644
		if !inside(p.Project, to) {
			return errs.Errorf("%s "+outside, to)
		}
	}
	if run {
		mode |= mode >> 2 & 0o111 // for whoever may read it
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	return disk.Overwrite(to, data, mode)
}

// Import brings over the items that on says, the person having said yes to
// each that replaces another, and says what became of all.
func (f *Found) Import(on func(*Item) bool) (text string, ok bool) {
	ok = true
	later := ""
	for _, it := range f.Items {
		line := it.Kept
		if on(it) {
			line = it.Done
			for _, e := range it.Settings {
				if later == "" {
					later = "\nSome of these settings count only from the next start of OnlyBash."
				}
				if e.Key[0] == "env" {
					later = "\nSome of these settings count only after: onlybash restart"
				}
			}
			if err := f.place.Apply(it, it.Replaces); err != nil {
				ok, line = false, "Not imported: "+termtext.Printable(it.Title+": "+err.Error())+"\n"
			}
		}
		text += line
	}
	return strings.TrimSpace(text + later), ok
}

// New says yes to each item that replaces nothing and needs no thought.
func New(it *Item) bool { return !it.Replaces && !it.Unsure }

// Listing answers /import where nobody can choose.
func Listing(project, args string) string {
	sources, _, _, err := Words(strings.Fields(args))
	if err != nil {
		return err.Error()
	}
	f := Scan(Here(project), sources...)
	if len(f.Items) == 0 {
		return f.Text
	}
	return f.Text + "\n\nNothing was imported. To import, run in a terminal: onlybash import " + strings.Join(append(sources, "--yes"), " ")
}
