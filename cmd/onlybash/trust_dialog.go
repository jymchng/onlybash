package main

// The question about a folder as a dialog on a screen of its own (card #458).
// Everything on it is ours except the folder's name, the paths and the
// settings' values: those are made printable, and the values stand behind a
// bar and are what gives way in a small window, never the question.
//
// Yes takes a look and two keys, ↓ and Enter. Text answers nothing, whether
// it was typed ahead of the dialog, into it or pasted, and neither does the
// Enter that ends it.

import (
	"context"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/term"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/termtext"
)

// folderAnswer is what the person decided about a folder.
type folderAnswer int

const (
	folderLater folderAnswer = iota // nothing: it is asked again next time
	folderNo
	folderYes
	folderLeave // ctrl+c: nothing starts
)

// trustPause is how long the dialog takes no answer after it came up, and
// after a key that was none: what is typed then was meant for something else.
const trustPause = 700 * time.Millisecond

// trustDialog asks one question; what it is about is in the fields up to no.
type trustDialog struct {
	title   string
	about   string                   // the folder, not ours
	text    string                   // what a yes means
	details func(width int) []string // what the folder holds, which can be scrolled
	yes, no string
	esc     string // what esc does
	words   words

	width, height int
	onYes         bool // the cursor is on the yes
	stray         bool // text was typed: the next Enter ends it
	pauseEnds     time.Time
	scroll, page  int
	fits          bool // all of the question is in view
	answer        folderAnswer
	now           func() time.Time
	bold, dim     lipgloss.Style
	warn, chosen  lipgloss.Style
}

// styled gives d what it draws with.
func (d *trustDialog) styled(r *lipgloss.Renderer) *trustDialog {
	d.now, d.bold, d.dim = time.Now, r.NewStyle().Bold(true), r.NewStyle().Faint(true)
	d.warn, d.chosen = r.NewStyle().Foreground(lipgloss.Color("3")), r.NewStyle().Foreground(lipgloss.Color("6"))
	return d
}

func newTrustDialog(q *config.FolderQuestion, no string, r *lipgloss.Renderer) *trustDialog {
	w := wordsFor(trustTexts)
	d := (&trustDialog{
		title: w.f("Do you trust this folder?"), about: q.Folder,
		text: w.f("It is not part of a git checkout, so its settings may not be yours. Yes uses them."),
		yes:  w.f("Yes, I trust this folder"), no: w.f("No, go on without these settings"), esc: w.f("decide later"), words: w,
	}).styled(r)
	if q.Repository {
		d.text = w.f("It is a git repository you have not trusted yet. OnlyBash works with its files and runs git there, and a repository's own git configuration can start programs.")
		d.no, d.esc = w.f("No, exit"), w.f("leave")
	}
	if q.Session {
		d.yes = w.f("Yes, I trust this folder for this session")
	}
	if no != "" {
		d.no = w.f(no)
	}
	d.details = func(width int) []string { return folderDetails(q, d, width) }
	return d
}

// ask shows the dialog on the terminal.
func (d *trustDialog) ask(in io.Reader, out *os.File) (folderAnswer, error) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	_, err := tea.NewProgram(d, tea.WithContext(ctx), tea.WithoutSignalHandler(), tea.WithInput(in), tea.WithOutput(out), tea.WithAltScreen()).Run()
	if ctx.Err() != nil {
		return folderLeave, nil
	}
	return d.answer, err
}

// canAskOnScreen reports whether the terminal can show the dialog: it knows
// its size and moves its cursor, and no screen reader reads line by line.
func canAskOnScreen(out *os.File) bool {
	w, h, err := term.GetSize(out.Fd())
	return err == nil && w > 0 && h > 0 && os.Getenv("TERM") != "dumb" && screenReader(false, config.UserScreenReader()) == ""
}

func (d *trustDialog) Init() tea.Cmd { return nil }

func (d *trustDialog) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		if d.width == 0 {
			d.pauseEnds = d.now().Add(trustPause)
		}
		d.width, d.height = msg.Width, msg.Height
		d.layout()
	case tea.KeyMsg:
		return d, d.key(msg)
	}
	return d, nil
}

func (d *trustDialog) key(msg tea.KeyMsg) tea.Cmd {
	early := d.width == 0 || d.now().Before(d.pauseEnds)
	switch msg.Type {
	case tea.KeyCtrlC:
		d.answer = folderLeave
		return tea.Quit
	case tea.KeyPgUp:
		d.scroll -= d.page
		d.layout()
		return nil
	case tea.KeyPgDown:
		d.scroll += d.page
		d.layout()
		return nil
	case tea.KeyRunes, tea.KeySpace:
		d.onYes, d.stray, early = false, true, true
	}
	if early {
		d.pauseEnds = d.now().Add(trustPause) // still typing
		return nil
	}
	if msg.Alt {
		return nil
	}
	switch msg.Type {
	case tea.KeyUp:
		d.onYes, d.stray = false, false
	case tea.KeyDown:
		d.onYes, d.stray = d.fits, false
	case tea.KeyEsc:
		return tea.Quit
	case tea.KeyEnter:
		if d.stray {
			d.stray = false
			return nil
		}
		d.answer = folderNo
		if d.onYes && d.fits {
			d.answer = folderYes
		}
		return tea.Quit
	}
	return nil
}

// question is the part that is always in view, above what the folder holds.
func (d *trustDialog) question(width int) []string {
	out := []string{"", "  " + d.warn.Render(d.bold.Render(d.title)), ""}
	for _, l := range hardLines(termtext.Printable(d.about), width-4) {
		out = append(out, "  "+d.bold.Render(l))
	}
	return append(append(append(out, ""), wrapped(d.text, width)...), "")
}

// folderDetails is what the folder of q holds.
func folderDetails(q *config.FolderQuestion, d *trustDialog, width int) []string {
	var out []string
	w := d.words
	files := w.f("Settings files that count after a yes:")
	if len(q.Files) == 0 {
		files = w.f("It has no settings files.")
	}
	out = append(out, wrapped(files, width)...)
	runs := false
	for _, f := range q.Files {
		path := hardLines(f.Path, width-6)
		for _, l := range path {
			out = append(out, "    "+l)
		}
		mark := ""
		if f.Problem {
			mark = w.f("⚠ cannot be read")
		} else if len(f.Runs) > 0 {
			mark, runs = w.f("⚠ can run commands: %s", strings.Join(f.Runs, ", ")), true
		}
		if mark == "" {
			continue
		}
		if last := out[len(out)-1]; ansi.StringWidth(last)+3+ansi.StringWidth(mark) <= width {
			out[len(out)-1] = last + "   " + d.warn.Render(mark)
			continue
		}
		for _, l := range strings.Split(ansi.Wordwrap(mark, max(10, width-8), ""), "\n") {
			out = append(out, "      "+d.warn.Render(l))
		}
	}
	if runs && q.Repository {
		out = append(out, wrapped(w.f("Hooks, plugins and the repository's MCP servers are asked about again before they run."), width)...)
	}
	if len(q.Lines)+len(q.Unread) == 0 {
		return out
	}
	sets := w.f("Its local settings turn on, unless git tracks the file:")
	if !q.Repository {
		sets = w.f("It sets:")
	}
	out = append(append(out, ""), wrapped(sets, width)...)
	for _, line := range folderLines(q, w) {
		for _, l := range hardLines(line, width-6) {
			out = append(out, "  "+d.dim.Render("│")+" "+l)
		}
	}
	return out
}

// folderLines are what the folder's settings set, and the files that cannot be
// read.
func folderLines(q *config.FolderQuestion, w words) []string {
	lines := q.Lines[:len(q.Lines):len(q.Lines)]
	for _, path := range q.Unread {
		lines = append(lines, w.f("%s cannot be read", path))
	}
	return lines
}

// choices are the two answers and the keys.
func (d *trustDialog) choices(width int) []string {
	row := func(on bool, label string) string {
		if on {
			return "  " + d.chosen.Render("❯ "+label)
		}
		return "    " + label
	}
	hint, style := d.words.f("↑/↓ to choose · enter to confirm · esc to %s", d.esc), d.dim
	switch {
	case !d.fits:
		hint, style = d.words.f("Make the window larger to say yes · esc to %s", d.esc), d.warn
	case d.stray:
		hint, style = d.words.f("Text is no answer: ↑/↓ to choose, then enter · esc to %s", d.esc), d.warn
	}
	out := []string{"", row(!d.onYes, d.no), row(d.onYes, d.yes), ""}
	for _, l := range wrapped(hint, width) {
		out = append(out, style.Render(l))
	}
	return out
}

// layout sees how much room the details have, after a change of size and
// when they are moved.
func (d *trustDialog) layout() (details []string) {
	width := d.width
	details = d.details(width)
	d.fits = true
	room := d.height - len(d.question(width)) - len(d.choices(width))
	if len(details) > room { // a line of these says how much there is
		d.fits = room >= 2 && width >= 24 // all of it can be read, line by line
		room--
	}
	d.page = max(1, room-1)
	d.scroll = max(0, min(d.scroll, len(details)-room))
	d.onYes = d.onYes && d.fits
	if len(details) <= room {
		return details
	}
	if room < 1 {
		return nil
	}
	more := "  " + d.words.f("pgup/pgdn for all %d lines", len(details))
	return append(details[d.scroll:d.scroll+room:d.scroll+room], d.warn.Render(ansi.Truncate(more, width, "")))
}

func (d *trustDialog) View() string {
	if d.width == 0 {
		return ""
	}
	details := d.layout()
	lines := append(append(d.question(d.width), details...), d.choices(d.width)...)
	if over := len(lines) - d.height; over > 0 {
		lines = d.choices(d.width)[1:] // a no is always possible, and it is seen
		lines = lines[:min(len(lines), d.height)]
	}
	return strings.Join(lines, "\n")
}

// wrapped is a text of ours, indented.
func wrapped(text string, width int) []string {
	lines := strings.Split(ansi.Wordwrap(text, max(10, width-4), ""), "\n")
	for i := range lines {
		lines[i] = "  " + lines[i]
	}
	return lines
}

// hardLines cuts a text that is not ours at the width, so that nothing of it
// is lost or looks like a line of ours.
func hardLines(text string, width int) []string {
	return strings.Split(ansi.Hardwrap(text, max(10, width), true), "\n")
}
