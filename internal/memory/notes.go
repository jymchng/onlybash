package memory

// Learned notes, as in Claude Code's auto memory: MEMORY.md is an index with a
// line for each note, and the notes are files beside it.

import (
	"cmp"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/frontmatter"
)

const (
	NoteFile = "MEMORY.md"
	// MaxNotesBytes and MaxNotesLines are the start of the index that a prompt
	// has. No file saved here may have more bytes.
	MaxNotesBytes = 25 * 1024
	MaxNotesLines = 200
	// maxNoteFile is what is read of a file: one that is over the limit has to
	// be read to be shortened.
	maxNoteFile = 100 * 1024
	maxNotes    = 500
	maxAbout    = 200 // characters of the line in the index
)

// NoteKinds are the kinds of notes, as in Claude Code.
var NoteKinds = []string{"user", "feedback", "project", "reference"}

var ErrConflict = errors.New("memory changed; read it again before saving")

// Notes is the folder with the notes of a project or an agent.
type Notes struct {
	Dir string
	// Agent is the subagent whose notes they are; "" for the project's.
	Agent string
}

// Note is one file beside the index.
type Note struct {
	_         [0]func()
	Name      string `json:"name"` // of the file, without .md
	Kind      string `json:"kind,omitempty"`
	About     string `json:"description,omitempty"` // its line in the index
	Time      string `json:"modified"`
	Text      string `json:"content,omitempty"`
	Version   string `json:"version,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
	Unlisted  bool   `json:"not_in_index,omitempty"`
}

func (n *Notes) File() File { return n.At(NoteFile) }

//go:noinline
func (n *Notes) At(file string) File { return File{Root: n.Dir, Name: file, Scope: "Auto memory"} }

func Version(text string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(text))) }

// Read reads the whole index, also what no prompt has.
func (n *Notes) Read() (text string, truncated bool, err error) { return n.ReadFile(NoteFile) }

// ReadFile reads the index or a note as it is on disk; a missing one is empty.
func (n *Notes) ReadFile(file string) (text string, truncated bool, err error) {
	text, truncated, err = read(n.Dir, file, maxNoteFile)
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	}
	return text, truncated, err
}

// Head is the part of an index that a prompt has: whole lines, if the first
// one is not too long. lines counts those of all of text.
func Head(text string) (head string, lines int) {
	text = strings.TrimRight(text, " \t\r\n")
	if text == "" {
		return "", 0
	}
	end := 0
	for rest := text; rest != ""; lines++ {
		i := strings.IndexByte(rest, '\n') + 1
		if i == 0 {
			i = len(rest)
		}
		if lines < MaxNotesLines && len(head) == end && end+i <= MaxNotesBytes {
			head = text[:end+i]
		}
		end, rest = end+i, rest[i:]
	}
	if head == "" {
		end := MaxNotesBytes
		for !utf8.RuneStart(text[end]) {
			end--
		}
		head = text[:end]
	}
	return head, lines
}

// IndexSize says that an index is over what a prompt has of it, or near that;
// "" for neither.
func IndexSize(text string) (problem string, over bool) {
	head, lines := Head(text)
	size := len(strings.TrimRight(text, " \t\r\n"))
	over = len(head) < size
	if !over && lines <= MaxNotesLines*8/10 && size <= MaxNotesBytes*8/10 {
		return "", false
	}
	return fmt.Sprintf("%d lines and %.1f KB, and only the first %d lines or %d KB are read at the start",
		lines, float64(size)/1024, MaxNotesLines, MaxNotesBytes/1024), over
}

// NoteName checks the name of a note, with or without .md. A new one must be
// fit for a link in the index on every system.
func NoteName(name string, isNew bool) (string, error) {
	name = strings.TrimSuffix(name, ".md")
	file := name + ".md"
	bad := name == "" || name[0] == '.' || len(name) > 100 || strings.ContainsAny(name, `/\`) ||
		!filepath.IsLocal(file) || strings.EqualFold(file, NoteFile) || strings.ContainsFunc(name, unicode.IsControl)
	if bad || isNew && sanitizeName(name) != name {
		return "", errs.Errorf("%q is no name for a note: use letters, digits, - and _, as in feedback_testing", name)
	}
	return name, nil
}

func sanitizeName(name string) string {
	return strings.Map(func(r rune) rune {
		if r == '-' || r == '_' || r < utf8.RuneSelf && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
			return r
		}
		return '-'
	}, name)
}

// Note reads one note; nil when there is none.
func (n *Notes) Note(name string) (*Note, error) {
	root, err := os.OpenRoot(n.Dir)
	if err == nil {
		defer root.Close()
		var x *Note
		if x, err = noteIn(root, name, maxNoteFile); err == nil {
			return x, nil
		}
	}
	if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	return nil, err
}

func noteIn(root *os.Root, name string, limit int) (*Note, error) {
	text, info, truncated, err := readIn(root, name+".md", limit)
	if err != nil {
		return nil, err
	}
	x := &Note{Name: name, Text: text, Version: Version(text), Truncated: truncated, Time: info.ModTime().UTC().Format(time.RFC3339)}
	// Another header is part of the text.
	if meta, body, err := frontmatter.Split(text); err == nil && slices.Contains(NoteKinds, meta["type"]) {
		x.Text, x.Kind, x.About = strings.TrimPrefix(body, "\n"), meta["type"], oneLine(meta["description"])
		if t, err := time.Parse(time.RFC3339, meta["modified"]); err == nil {
			x.Time = t.UTC().Format(time.RFC3339)
		}
	}
	return x, nil
}

// List is the notes by name, without their text. Links count for nothing.
func (n *Notes) List() []*Note {
	root, err := os.OpenRoot(n.Dir)
	if err != nil {
		return nil
	}
	defer root.Close()
	entries, _ := fs.ReadDir(root.FS(), ".")
	list := []*Note{}
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), ".md")
		if !ok || !e.Type().IsRegular() || len(list) == maxNotes {
			continue
		}
		if _, err := NoteName(name, false); err != nil {
			continue
		}
		if x, err := noteIn(root, name, 4096); err == nil {
			x.Text, x.Version = "", ""
			list = append(list, x)
		}
	}
	return list
}

func oneLine(s string) string {
	s = strings.Join(strings.Fields(strings.ToValidUTF8(s, "")), " ")
	if r := []rune(s); len(r) > maxAbout {
		s = string(r[:maxAbout-1]) + "…"
	}
	return s
}

func (x *Note) file() string {
	return "---\nname: " + x.Name + "\ndescription: \"" + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(x.About) +
		"\"\ntype: " + x.Kind + "\nmodified: " + x.Time + "\n---\n\n" + strings.TrimSpace(x.Text) + "\n"
}

// Save replaces the index if it still has the supplied version. An exact
// replay succeeds without a write.
func (n *Notes) Save(ctx context.Context, version, text string) (bool, error) {
	return n.SaveFile(ctx, NoteFile, version, text)
}

// SaveFile is Save for the index or a note, as it is on disk.
func (n *Notes) SaveFile(ctx context.Context, file, version, text string) (changed bool, err error) {
	if err := checkText(text); err != nil {
		return false, err
	}
	err = n.locked(ctx, func() error {
		current, err := n.current(file)
		if err != nil || current == text {
			return err
		}
		if Version(current) != version {
			return ErrConflict
		}
		changed = true
		return n.write(file, text)
	})
	return changed && err == nil, err
}

// Put saves a note, new without a version, and its line in the index. x gets
// what it left out from the note that is there.
func (n *Notes) Put(ctx context.Context, x *Note) (changed bool, err error) {
	if err := checkText(x.Text); err != nil {
		return false, err
	}
	// A model may write the header itself, as it is in the file.
	if meta, body, err := frontmatter.Split(x.Text); err == nil && meta["type"] != "" {
		x.Text = body
		x.Kind, x.About = cmp.Or(x.Kind, meta["type"]), cmp.Or(x.About, meta["description"])
	}
	err = n.locked(ctx, func() error {
		old, err := n.Note(x.Name)
		if err != nil {
			return err
		}
		isNew := old == nil
		if isNew {
			if _, err := NoteName(x.Name, true); err != nil {
				return err
			}
			old = &Note{}
		}
		text := strings.TrimSpace(x.Text)
		first, _, _ := strings.Cut(text, "\n")
		x.Kind = cmp.Or(x.Kind, old.Kind)
		x.About = cmp.Or(oneLine(x.About), old.About, oneLine(strings.TrimLeft(first, "#- ")))
		if !slices.Contains(NoteKinds, x.Kind) {
			return errs.Errorf("kind must be one of %s", strings.Join(NoteKinds, ", "))
		}
		if isNew || x.Kind != old.Kind || x.About != old.About || text != strings.TrimSpace(old.Text) {
			if old.Version != x.Version || old.Truncated {
				return ErrConflict
			}
			x.Time = time.Now().UTC().Format(time.RFC3339)
			file := x.file()
			if err := n.write(x.Name+".md", file); err != nil {
				return err
			}
			x.Version, changed = Version(file), true
		} else {
			x.Version = old.Version
		}
		return n.line(x.Name, x.About, x.About != old.About)
	})
	return changed, err
}

// Delete removes a note and its line in the index.
//
//go:noinline
func (n *Notes) Delete(ctx context.Context, name, version string) error {
	return n.locked(ctx, func() error {
		x, err := n.Note(name)
		if err != nil {
			return err
		}
		if x != nil {
			if x.Version != version {
				return ErrConflict
			}
			if err := disk.Remove(n.At(name + ".md").Path()); err != nil {
				return err
			}
		}
		return n.line(name, "", true)
	})
}

// Adopt takes the one document that a version before kept for a worktree in
// as a note, as it is. The line in the index comes first: cut off after it,
// the next start goes on.
func (n *Notes) Adopt(old *Notes, of string) error {
	from := old.File().Path()
	there := func() bool {
		info, err := os.Lstat(from)
		return err == nil && info.Mode().IsRegular() && info.Size() > 0
	}
	if !there() {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return old.locked(ctx, func() error {
		return n.locked(ctx, func() error {
			if !there() {
				return nil // another one was faster
			}
			base := "worktree-" + sanitizeName(strings.ToValidUTF8(of, "-"))
			base = base[:min(len(base), 80)]
			name := base
			for i := 2; ; i++ {
				if _, err := os.Lstat(n.At(name + ".md").Path()); errors.Is(err, fs.ErrNotExist) {
					break
				} else if err != nil {
					return err
				}
				name = fmt.Sprintf("%s-%d", base, i)
			}
			if err := n.line(name, "all that was noted in the worktree "+oneLine(of)+" before its notes moved here", false); err != nil {
				return err
			}
			return disk.Rename(from, n.At(name+".md").Path())
		})
	})
}

// line puts the line of a note in the index: in place of the one that is
// there if replace says so, else at the end, or at the start where nobody
// would read the end. Without about it is taken out. One that names other files
// too was written by hand and stays.
func (n *Notes) line(name, about string, replace bool) error {
	link, line := "]("+name+".md)", ""
	if about != "" {
		line = "- [" + name + link + " — " + about + "\n"
	}
	// As the bytes are: a file that a person wrote may have others than UTF-8.
	root, err := os.OpenRoot(n.Dir)
	if err != nil {
		return err
	}
	defer root.Close()
	text, _, truncated, err := readBytes(root, NoteFile, maxNoteFile)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if truncated {
		return n.tooLong(NoteFile)
	}
	var out []string
	found := false
	for l := range strings.Lines(text) {
		if strings.Contains(l, link) {
			if found = true; replace && strings.Count(l, "](") == 1 {
				l = line
			}
		}
		out = append(out, l)
	}
	now := strings.Join(out, "")
	if line != "" && !found {
		if now != "" && !strings.HasSuffix(now, "\n") {
			now += "\n"
		}
		if _, over := IndexSize(now + line); over {
			now = line + now
		} else {
			now += line
		}
	}
	if now == text {
		return nil
	}
	return n.write(NoteFile, now)
}

func checkText(text string) error {
	if len(text) > MaxNotesBytes || !utf8.ValidString(text) {
		return errs.Errorf("memory must be UTF-8 and at most %d bytes in a file", MaxNotesBytes)
	}
	return nil
}

// current is a file that is about to be replaced: all of it.
func (n *Notes) current(file string) (string, error) {
	text, truncated, err := n.ReadFile(file)
	if err == nil && truncated {
		err = n.tooLong(file)
	}
	return text, err
}

func (n *Notes) tooLong(file string) error {
	return errs.Errorf("%s is over %d KB: shorten it in an editor first", n.At(file).Path(), maxNoteFile/1024)
}

// locked runs do with the lock that coordinates independent runs and
// processes using this folder.
func (n *Notes) locked(ctx context.Context, do func() error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.MkdirAll(n.Dir, 0o700); err != nil {
		return err
	}
	unlock, err := LockFile(ctx, filepath.Join(n.Dir, ".lock"))
	if err != nil {
		return err
	}
	defer unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	return do()
}

func (n *Notes) write(file, text string) error {
	temp, err := os.CreateTemp(n.Dir, ".memory-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	_, writeErr := temp.WriteString(text)
	if err := errors.Join(writeErr, temp.Close()); err != nil {
		return err
	}
	return disk.Rename(temp.Name(), n.At(file).Path())
}
