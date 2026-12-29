package tui

// What the picker of --resume and /resume does beside listing (card #454):
// a look at the end of a conversation, a new name, and the conversations of
// other folders and of this branch.

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/pin"
	"github.com/jymchng/onlybash/internal/termtext"
	"github.com/jymchng/onlybash/internal/worktree"
)

const (
	resumePreviewEntries = 60  // of the end of a conversation
	resumeDetailsAtOnce  = 500 // conversations
)

// resumeReach says whose conversations the picker lists.
type resumeReach int

const (
	reachHere resumeReach = iota
	reachTrees
	reachAll
)

// resumeLook is the picker's part of this file.
type resumeLook struct {
	remote  bool   // the folders are on another machine
	current string // the conversation on screen, which is not listed
	reach   resumeReach
	home    []resumeRow // those of this folder
	every   []resumeRow // those of all folders, once they were read
	reading bool
	trees   bool     // list those of all worktrees at the start
	tops    []string // the worktrees of this folder's repository
	branch  string   // this folder's
	// onBranch leaves out the conversations of other branches.
	onBranch bool
	info     map[string]core.SessionDetails
	old      bool // the server does not tell details

	typing  bool    // letters go into the search
	name    *string // the new name being typed
	preview *resumePreview
}

// resumePreview is the end of a conversation.
type resumePreview struct {
	id      string
	entries []map[string]any
	earlier int
	loading bool
	err     error
	up      int // lines from the end
	width   int // what lines are laid out for
	lines   []string
}

// resumeNewsMsg brings what was read for the picker.
type resumeNewsMsg struct {
	picker *ResumePicker
	apply  func(*ResumePicker) tea.Cmd
}

// read runs f in the background; what it returns is applied to the picker.
func (p *ResumePicker) read(f func(ctx context.Context) func(*ResumePicker) tea.Cmd) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		return resumeNewsMsg{p, f(ctx)}
	}
}

// Start reads what the rows show beside the titles, and the repository.
func (p *ResumePicker) Start() tea.Cmd {
	if p.client == nil {
		return nil
	}
	cmds := []tea.Cmd{p.details()}
	if dir := p.scope; !p.look.remote {
		cmds = append(cmds, p.read(func(ctx context.Context) func(*ResumePicker) tea.Cmd {
			branch, tops := worktree.Branch(dir), worktree.List(ctx, dir)
			return func(p *ResumePicker) tea.Cmd {
				p.look.branch, p.look.tops = branch, tops
				if p.look.trees {
					return p.widen(reachTrees)
				}
				return nil
			}
		}))
	}
	return tea.Batch(cmds...)
}

// details asks for those rows whose details are not known yet.
func (p *ResumePicker) details() tea.Cmd {
	var ids []string
	for _, r := range p.rows {
		if _, ok := p.look.info[r.id]; !ok && len(ids) < resumeDetailsAtOnce {
			ids = append(ids, r.id)
		}
	}
	if len(ids) == 0 || p.look.old || p.client == nil {
		return nil
	}
	c := p.client
	return p.read(func(ctx context.Context) func(*ResumePicker) tea.Cmd {
		got, err := c.SessionDetails(ctx, ids)
		return func(p *ResumePicker) tea.Cmd {
			if err != nil {
				p.look.old = client.IsNotFound(err) // else a later list asks again
				return nil
			}
			named := false
			for _, id := range ids {
				d := got[id]
				if was, ok := p.look.info[id]; ok {
					d.Title = was.Title // renamed meanwhile
				}
				named = named || d.Title != "" && d.Title != p.titleOf(p.row1(id))
				p.look.info[id] = d
			}
			next := p.details()
			if p.look.onBranch || named && p.query != "" {
				return tea.Batch(next, p.refresh())
			}
			return next
		}
	})
}

// row1 is the row of a conversation in the list.
func (p *ResumePicker) row1(id string) resumeRow {
	if i := slices.IndexFunc(p.rows, func(r resumeRow) bool { return r.id == id }); i >= 0 {
		return p.rows[i]
	}
	return resumeRow{id: id}
}

func (p *ResumePicker) titleOf(r resumeRow) string { return cmp.Or(p.look.info[r.id].Title, r.title) }

// refresh lists again, and keeps the cursor on its conversation.
func (p *ResumePicker) refresh() tea.Cmd {
	id := p.Selected()
	cmd := p.SetQuery(p.query)
	p.sel = max(0, slices.Index(p.Shown(), id))
	return cmd
}

// widen lists the conversations of a reach, or of this folder again.
func (p *ResumePicker) widen(to resumeReach) tea.Cmd {
	k := &p.look
	if k.reach == to {
		to = reachHere
	}
	k.reach, k.reading = to, false
	if to != reachHere && k.every == nil && p.client != nil {
		k.reading = true
		c := p.client
		return p.read(func(ctx context.Context) func(*ResumePicker) tea.Cmd {
			tasks, err := c.AllConversations(ctx)
			var archived map[string]bool
			if err == nil {
				archived, err = c.Archived(ctx)
			}
			return func(p *ResumePicker) tea.Cmd {
				if !p.look.reading {
					return nil // the person went back
				}
				p.look.reading = false
				if err != nil {
					p.look.reach = reachHere
					p.note = i18n.T("The other conversations could not be read. ") + safeLine(p.errText(err, "ctrl+a"))
					return nil
				}
				for id, on := range archived {
					p.archived[id] = on
				}
				p.look.every = conversationRows(tasks, nil, p.look.current, func(string) bool { return true })
				return p.useReach()
			}
		})
	}
	return p.useReach()
}

func (p *ResumePicker) useReach() tea.Cmd {
	switch k := &p.look; k.reach {
	case reachHere:
		p.rows = k.home
	case reachAll:
		p.rows = k.every
	case reachTrees:
		p.rows = nil
		for _, r := range k.every {
			if r.dir == p.scope || p.inRepository(r.dir) {
				p.rows = append(p.rows, r)
			}
		}
	}
	return tea.Batch(p.refresh(), p.details())
}

// inRepository reports whether dir is in a worktree of this repository.
func (p *ResumePicker) inRepository(dir string) bool { return inTrees(p.look.tops, dir) }

func inTrees(tops []string, dir string) bool {
	dir = resolvedAsFar(dir)
	return slices.ContainsFunc(tops, func(top string) bool {
		rel, err := filepath.Rel(pin.Resolved(top), dir)
		return err == nil && filepath.IsLocal(rel)
	})
}

// resolvedAsFar follows the links of dir, for a folder that is gone those of
// what is left above it.
func resolvedAsFar(dir string) string {
	for at, rest := filepath.Clean(dir), ""; ; at, rest = filepath.Dir(at), filepath.Join(filepath.Base(at), rest) {
		if real, err := filepath.EvalSymlinks(at); err == nil {
			return filepath.Join(real, rest)
		}
		if at == filepath.Dir(at) {
			return dir
		}
	}
}

// ResumePlace says where a chosen conversation opens.
type ResumePlace int

const (
	// PlaceHere is this folder: its own, or one that is gone.
	PlaceHere ResumePlace = iota
	// PlaceTree is its folder, in a worktree of the same repository.
	PlaceTree
	// PlaceElsewhere is another project: the person starts it there.
	PlaceElsewhere
)

// Place is where the conversation under the cursor opens, and its folder.
func (p *ResumePicker) Place() (string, ResumePlace) {
	if p.sel >= len(p.shown) {
		return "", PlaceHere
	}
	dir := p.shown[p.sel].dir
	if dir == "" || dir == p.scope || p.look.remote {
		return dir, PlaceHere
	}
	if !OpensThere(dir) {
		return dir, PlaceHere
	}
	if p.inRepository(dir) {
		return dir, PlaceTree
	}
	return dir, PlaceElsewhere
}

// CopyResume puts the command that opens a conversation in another project on
// the clipboard, and says so.
func CopyResume(dir, id string) string {
	command := "cd " + quotedPath(dir) + " && onlybash --resume " + id
	copyToClipboard(command)
	return i18n.T("This conversation belongs to another folder. The command that opens it there is on your clipboard:") + "\n  " + command
}

// quotedPath quotes a path for a shell where it has to be.
func quotedPath(s string) string {
	plain := func(r rune) bool {
		return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune(`/._-+:\`, r)
	}
	if s != "" && !strings.ContainsFunc(s, func(r rune) bool { return !plain(r) }) && (os.PathSeparator == '\\' || !strings.Contains(s, `\`)) {
		return s
	}
	if os.PathSeparator == '\\' {
		return `"` + s + `"`
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// showBranch lists this branch's conversations only, or all again.
func (p *ResumePicker) showBranch() tea.Cmd {
	k := &p.look
	switch {
	case k.old:
		p.note = i18n.T("This server is too old to tell the branches of conversations.")
	case k.branch == "" && !k.onBranch:
		p.note = i18n.T("This folder is on no git branch.")
	default:
		k.onBranch = !k.onBranch
		return p.refresh()
	}
	return nil
}

// rename takes the keys of a new name.
func (p *ResumePicker) rename(key tea.KeyMsg) tea.Cmd {
	k := &p.look
	switch key.String() {
	case "esc":
		k.name = nil
	case "enter":
		id, name := p.Selected(), cleanTitle(*k.name)
		k.name = nil
		if id == "" || name == "" || p.client == nil {
			return nil
		}
		c := p.client
		return p.read(func(ctx context.Context) func(*ResumePicker) tea.Cmd {
			err := c.RenameSession(ctx, id, name)
			return func(p *ResumePicker) tea.Cmd {
				if p.note = ""; err != nil {
					p.note = i18n.T("It keeps its name. ") + safeLine(p.errText(err, "ctrl+r"))
					return nil
				}
				d := p.look.info[id]
				d.SessionID, d.Title, d.TitleAuto = id, name, false
				p.look.info[id] = d
				return nil
			}
		})
	case "backspace", "ctrl+h":
		if r := []rune(*k.name); len(r) > 0 {
			*k.name = string(r[:len(r)-1])
		}
	case "ctrl+u":
		*k.name = ""
	default:
		*k.name += typedText(key)
	}
	return nil
}

// typedText is what a key types, "" for one that types nothing.
func typedText(key tea.KeyMsg) string {
	switch {
	case key.Alt:
		return ""
	case key.Type == tea.KeySpace:
		return " "
	case key.Type != tea.KeyRunes:
		return ""
	}
	return safeLine(string(key.Runes))
}

// openPreview reads the end of the conversation under the cursor.
func (p *ResumePicker) openPreview() tea.Cmd {
	id := p.Selected()
	if id == "" || p.client == nil {
		return nil
	}
	p.look.preview = &resumePreview{id: id, loading: true}
	c := p.client
	return p.read(func(ctx context.Context) func(*ResumePicker) tea.Cmd {
		page, err := c.TranscriptTail(ctx, id, resumePreviewEntries)
		return func(p *ResumePicker) tea.Cmd {
			if v := p.look.preview; v != nil && v.id == id {
				if v.loading, v.err = false, err; err == nil {
					v.entries, v.earlier = page.Entries, page.Offset
				}
			}
			return nil
		}
	})
}

func (p *ResumePicker) previewKey(key tea.KeyMsg) ResumeAction {
	v := p.look.preview
	switch key.String() {
	case "up", "k", "ctrl+p":
		v.up++
	case "down", "j", "ctrl+n":
		v.up--
	case "pgup":
		v.up += 10
	case "pgdown":
		v.up -= 10
	case "home", "g":
		v.up = len(v.lines)
	case "end", "G":
		v.up = 0
	case " ", "esc", "ctrl+v", "q":
		p.look.preview = nil
	case "enter":
		p.look.preview = nil
		p.Close()
		return ResumeChosen
	case "ctrl+c":
		p.Close()
		return ResumeClosed
	}
	return ResumeStay
}

// drawPreview is the end of a conversation in height lines.
func (p *ResumePicker) drawPreview(width, height int) string {
	v := p.look.preview
	var b textBuilder
	line := cutLines(&b, "", width-1)
	row := p.row1(v.id)
	name := cmp.Or(safeLine(p.titleOf(row)), i18n.T("(untitled)"))
	line(p.st.bold.Render(name) + p.st.dim.Render(strings.Join(append([]string{""}, p.about(row)...), " · ")))
	b.WriteString("\n")
	room := max(1, height-6)
	switch {
	case v.loading:
		line(p.st.dim.Render(i18n.T("Reading the conversation…")))
	case client.IsNotFound(v.err) || v.err == nil && len(v.entries) == 0:
		line(p.st.dim.Render(i18n.T("It has no messages.")))
	case v.err != nil:
		for l := range strings.SplitSeq(ansi.Wrap(i18n.T("It could not be read. ")+safeLine(p.errText(v.err, "space")), width-1, ""), "\n") {
			line(p.st.dim.Render(l))
		}
	default:
		if v.width != width {
			text := layoutText(termtext.Filter(renderTranscriptEntries(&Options{Plain: p.st.plain}, p.st, v.entries, flowWidth)), width-1)
			v.width, v.lines = width, strings.Split(strings.Trim(text, "\n"), "\n")
		}
		v.up = max(0, min(v.up, len(v.lines)-room))
		end := len(v.lines) - v.up
		start := max(0, end-room)
		for _, l := range v.lines[start:end] {
			line(l)
		}
		above := ""
		if start > 0 || v.earlier > 0 {
			above = i18n.N(start, "%d line above", "%d lines above")
			if v.earlier > 0 {
				above += i18n.N(v.earlier, " and %d earlier message that is not shown", " and %d earlier messages that are not shown")
			}
		}
		line(p.st.dim.Render(above))
	}
	hints(line, p.st, width, i18n.T("↑/↓ scroll"), i18n.T("enter resume"), i18n.T("space back"))
	return b.String()
}

// about is what is known of a conversation beside its title, the first the
// most telling.
func (p *ResumePicker) about(r resumeRow) []string {
	d := p.look.info[r.id]
	var out []string
	if p.archived[r.id] {
		out = append(out, i18n.T("archived"))
	}
	if d.Background {
		out = append(out, "bg")
	}
	out = append(out, agoLabel(r.when))
	if p.look.reach != reachHere && r.dir != "" {
		out = append(out, safeLine(filepath.Base(r.dir)))
	}
	if d.Branch != "" {
		out = append(out, ansi.Truncate(safeLine(d.Branch), 24, "…"))
	}
	if d.Bytes > 0 {
		out = append(out, sizeLabel(d.Bytes))
	}
	return append(out, safeLine(r.id))
}

func sizeLabel(n int64) string {
	switch {
	case n < 1000:
		return fmt.Sprintf("%d B", n)
	case n < 1_000_000:
		return fmt.Sprintf("%d KB", (n+500)/1000)
	}
	return fmt.Sprintf("%.1f MB", float64(n)/1e6)
}

// keys are the hints, the most useful first.
func (p *ResumePicker) keys() []string {
	k := &p.look
	if k.name != nil {
		return []string{i18n.T("enter save the name"), i18n.T("esc cancel")}
	}
	look, end := i18n.T("space preview"), i18n.T("esc cancel")
	if k.typing {
		look, end = i18n.T("ctrl+v preview"), i18n.T("esc end typing")
	}
	if p.state == resumeSearching {
		end = i18n.T("esc stop searching")
	}
	put, see := i18n.T("ctrl+e archive"), i18n.T("ctrl+s show archived")
	if p.archived[p.Selected()] {
		put = i18n.T("ctrl+e bring back")
	}
	if p.all {
		see = i18n.T("ctrl+s hide archived")
	}
	out := []string{i18n.T("↑/↓ select"), i18n.T("enter resume"), end, look, i18n.T("ctrl+r rename")}
	none := len(p.rows) == 0
	if none {
		out = []string{end}
	}
	if k.reach == reachAll {
		out = append(out, i18n.T("ctrl+a this folder"))
	} else {
		out = append(out, i18n.T("ctrl+a all projects"))
	}
	if len(k.tops) > 1 {
		if k.reach == reachTrees {
			out = append(out, i18n.T("ctrl+w this worktree"))
		} else {
			out = append(out, i18n.T("ctrl+w all worktrees"))
		}
	}
	if k.onBranch {
		out = append(out, i18n.T("ctrl+b all branches"))
	} else if k.branch != "" {
		out = append(out, i18n.T("ctrl+b this branch"))
	}
	if none {
		return out
	}
	return append(out, put, see)
}

// none says that there are no conversations where the picker looks.
func (p *ResumePicker) none() string {
	texts := [3]string{i18n.T("No conversations in this project. ctrl+a lists those of all projects."),
		i18n.T("No conversations in the worktrees of this repository."), i18n.T("No conversations in any project.")}
	if p.look.current != "" {
		texts = [3]string{i18n.T("No other conversations in this project. ctrl+a lists those of all projects."),
			i18n.T("No other conversations in the worktrees of this repository."), i18n.T("No other conversations in any project.")}
	}
	switch p.look.reach {
	case reachTrees:
		return texts[1]
	case reachAll:
		return texts[2]
	}
	return texts[0]
}

// WithTrees lists the conversations of all worktrees from the start.
func (p *ResumePicker) WithTrees() { p.look.trees = true }

// where says whose conversations are listed.
func (p *ResumePicker) where() string {
	text := i18n.F("this project (%s)", safeLine(p.scope))
	switch p.look.reach {
	case reachTrees:
		text = i18n.T("all worktrees of this repository")
	case reachAll:
		text = i18n.T("all projects")
	}
	if p.look.onBranch {
		text = i18n.F("branch %s · %s", safeLine(p.look.branch), text)
	}
	return text
}
