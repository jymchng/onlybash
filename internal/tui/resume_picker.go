package tui

// The picker of `onlybash --resume` and /resume (PRD-077): this project's
// conversations, filtered while typing by title, ID and newest prompt at
// once, and by what was said in them as the server reads the transcripts.

import (
	"context"
	"errors"
	"io"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/termtext"
)

// resumeSearchDelay is the pause in typing that starts a search.
const resumeSearchDelay = 150 * time.Millisecond

// resumeHit is a row the picker shows, with the line that matched.
type resumeHit struct {
	resumeRow
	role, line string
}

type resumePhase int

const (
	resumeIdle resumePhase = iota
	resumeSearching
	resumeDone
	resumeStopped
)

// ResumePicker lists conversations and searches them.
type ResumePicker struct {
	client *client.Client
	scope  string // the folder whose conversations these are
	rows   []resumeRow
	// archived are hidden unless all is set.
	archived map[string]bool
	all      bool
	note     string // why a key did not work
	look     resumeLook
	st       *styles

	query string
	shown []resumeHit
	sel   int

	state    resumePhase
	run      int // tells a search's messages from those of an older one
	stop     context.CancelFunc
	rest     []resumeRow // what the server searches
	byID     map[string]resumeRow
	searched int
	damaged  int
	absent   int
	err      error
	// errText says a failed search in words.
	errText func(err error, again string) string
}

// ResumeAction is what a key asked the picker's owner to do.
type ResumeAction int

const (
	ResumeStay ResumeAction = iota
	ResumeChosen
	ResumeClosed
)

// resumeSearchMsg starts a search after the delay, or brings its results.
type resumeSearchMsg struct {
	picker *ResumePicker
	run    int
	start  bool
	lines  []core.SearchLine
	from   *resumeSearch
	ended  bool
	err    error
}

// resumeArchiveMsg says how ctrl+e went.
type resumeArchiveMsg struct {
	picker *ResumePicker
	id     string
	on     bool
	err    error
}

// resumeSearch is a running request.
type resumeSearch struct {
	lines chan core.SearchLine
	err   error // set before lines is closed
}

// NewResumePicker lists tasks, one for each conversation, newest first. dir
// is the folder they were started in; out decides about colours.
func NewResumePicker(c *client.Client, dir string, tasks []*core.Task, titles map[string]string, out io.Writer) *ResumePicker {
	rows := make([]resumeRow, len(tasks))
	for i, t := range tasks {
		title := titles[t.SessionID]
		if title == "" {
			title = typedPrompt(t.Input)
		}
		rows[i] = resumeRow{id: t.SessionID, title: title, prompt: typedPrompt(t.Input), when: t.CreatedAt, dir: t.Metadata["project_dir"]}
	}
	// On its own it is a program in a shell, where slash commands do not work:
	// errText says that as it does for the hub.
	m := new(model)
	m.overlay = &overlayState{}
	if st, err := config.LoadSettings(); err == nil {
		useLanguage(&Options{Screen: st})
	}
	m.opts.Client, m.opts.RemoteServer = c, c != nil && !c.Reconnects()
	p := newResumePicker(c, dir, rows, newStyles(plainForced(out)), m.errText)
	p.look.remote = m.opts.RemoteServer
	return p
}

func newResumePicker(c *client.Client, dir string, rows []resumeRow, st *styles, errText func(error, string) string) *ResumePicker {
	p := &ResumePicker{client: c, scope: dir, rows: rows, archived: map[string]bool{}, st: st, errText: errText}
	p.look.home, p.look.info = rows, map[string]core.SessionDetails{}
	p.SetQuery("")
	return p
}

// Hide leaves out the archived conversations until ctrl+s.
func (p *ResumePicker) Hide(archived map[string]bool) {
	maps.Copy(p.archived, archived)
	p.SetQuery(p.query)
}

// Query is what was typed.
func (p *ResumePicker) Query() string { return p.query }

// Shown lists the sessions in view, in order.
func (p *ResumePicker) Shown() []string {
	ids := make([]string, len(p.shown))
	for i, h := range p.shown {
		ids[i] = h.id
	}
	return ids
}

// Selected is the session under the cursor, or "".
func (p *ResumePicker) Selected() string {
	if p.sel >= len(p.shown) {
		return ""
	}
	return p.shown[p.sel].id
}

// Close stops a running search.
//
//go:noinline
func (p *ResumePicker) Close() {
	if p.stop != nil {
		p.stop()
		p.stop = nil
	}
	p.run++
}

// SetQuery filters by q. The command it returns searches the messages.
func (p *ResumePicker) SetQuery(q string) tea.Cmd {
	p.Close()
	p.query, p.sel, p.shown, p.rest, p.note = q, 0, nil, nil, ""
	p.state, p.searched, p.damaged, p.absent, p.err = resumeIdle, 0, 0, 0, nil
	phrase := strings.ToLower(strings.TrimSpace(q))
	if phrase == "" {
		for _, r := range p.rows {
			if p.visible(r.id) {
				p.shown = append(p.shown, resumeHit{resumeRow: r})
			}
		}
		return nil
	}
	var prompts []resumeHit
	for _, r := range p.rows {
		if !p.visible(r.id) {
			continue
		}
		if strings.Contains(strings.ToLower(p.titleOf(r)+"\n"+r.id), phrase) {
			p.shown = append(p.shown, resumeHit{resumeRow: r})
		} else if line := lineWith(r.prompt, phrase); line != "" {
			prompts = append(prompts, resumeHit{resumeRow: r, role: "user", line: line})
		} else {
			p.rest = append(p.rest, r)
		}
	}
	p.shown = append(p.shown, prompts...)
	if len(p.rest) == 0 || p.client == nil {
		p.state = resumeDone
		return nil
	}
	p.state = resumeSearching
	msg := resumeSearchMsg{picker: p, run: p.run, start: true}
	return tea.Tick(resumeSearchDelay, func(time.Time) tea.Msg { return msg })
}

// lineWith is the first line of text that has the lowered phrase, or "".
func lineWith(text, phrase string) string {
	for line := range strings.Lines(text) {
		if strings.Contains(strings.ToLower(line), phrase) {
			return line
		}
	}
	return ""
}

// Update takes a key or a search result.
func (p *ResumePicker) Update(msg tea.Msg) (tea.Cmd, ResumeAction) {
	switch msg := msg.(type) {
	case resumeSearchMsg:
		return p.onSearch(msg), ResumeStay
	case resumeArchiveMsg:
		p.onArchived(msg)
	case resumeNewsMsg:
		if msg.picker == p {
			return msg.apply(p), ResumeStay
		}
	case tea.KeyMsg:
		return p.onKey(msg)
	}
	return nil, ResumeStay
}

func (p *ResumePicker) onKey(key tea.KeyMsg) (tea.Cmd, ResumeAction) {
	k := &p.look
	if k.preview != nil {
		return nil, p.previewKey(key)
	}
	if k.name != nil && key.String() != "ctrl+c" {
		return p.rename(key), ResumeStay
	}
	if !k.typing { // these are text in a search
		switch key.String() {
		case " ":
			return p.openPreview(), ResumeStay
		case "j":
			key = tea.KeyMsg{Type: tea.KeyDown}
		case "k":
			key = tea.KeyMsg{Type: tea.KeyUp}
		case "/":
			k.typing = true
			return nil, ResumeStay
		}
	}
	switch key.String() {
	case "up", "ctrl+p":
		p.sel = max(0, p.sel-1)
	case "down", "ctrl+n":
		p.sel = max(0, min(len(p.shown)-1, p.sel+1))
	case "enter":
		if p.Selected() != "" {
			p.Close()
			return nil, ResumeChosen
		}
	case "esc":
		if p.state == resumeSearching {
			p.Close()
			p.state = resumeStopped
			return nil, ResumeStay
		}
		if k.typing { // what was found stays
			k.typing = false
			return nil, ResumeStay
		}
		p.Close()
		return nil, ResumeClosed
	case "ctrl+c":
		p.Close()
		return nil, ResumeClosed
	case "backspace", "ctrl+h":
		if r := []rune(p.query); len(r) > 0 {
			return p.SetQuery(string(r[:len(r)-1])), ResumeStay
		}
	case "ctrl+r":
		if p.err != nil {
			return p.SetQuery(p.query), ResumeStay
		}
		if r := p.row1(p.Selected()); r.id != "" {
			name := cleanTitle(p.titleOf(r))
			k.name, p.note = &name, ""
		}
	case "ctrl+v":
		return p.openPreview(), ResumeStay
	case "ctrl+a":
		return p.widen(reachAll), ResumeStay
	case "ctrl+w":
		if len(k.tops) > 1 {
			return p.widen(reachTrees), ResumeStay
		}
	case "ctrl+b":
		return p.showBranch(), ResumeStay
	case "ctrl+u":
		return p.SetQuery(""), ResumeStay
	case "ctrl+e":
		return p.archive(), ResumeStay
	case "ctrl+s":
		p.all = !p.all
		return p.refresh(), ResumeStay
	default:
		if text := typedText(key); text != "" {
			k.typing = true
			return p.SetQuery(p.query + text), ResumeStay
		}
	}
	return nil, ResumeStay
}

func (p *ResumePicker) visible(id string) bool {
	return (p.all || !p.archived[id]) && (!p.look.onBranch || p.look.info[id].Branch == p.look.branch)
}

// archive has the server archive the conversation under the cursor, or bring
// it back. Nothing is deleted.
func (p *ResumePicker) archive() tea.Cmd {
	msg := resumeArchiveMsg{picker: p, id: p.Selected()}
	if msg.id == "" || p.client == nil {
		return nil
	}
	msg.on = !p.archived[msg.id]
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		msg.err = p.client.Archive(ctx, msg.id, msg.on)
		return msg
	}
}

func (p *ResumePicker) onArchived(msg resumeArchiveMsg) {
	if msg.picker != p {
		return
	}
	if p.note = ""; msg.err != nil {
		p.note = i18n.T("Could not archive it. ")
		if !msg.on {
			p.note = i18n.T("Could not bring it back. ")
		}
		p.note += safeLine(p.errText(msg.err, "ctrl+e"))
		return
	}
	p.archived[msg.id] = msg.on
	if i := slices.Index(p.Shown(), msg.id); i >= 0 && !p.visible(msg.id) {
		p.shown = slices.Delete(p.shown, i, i+1)
		if i < p.sel {
			p.sel--
		}
		p.sel = max(0, min(p.sel, len(p.shown)-1))
	}
}

func (p *ResumePicker) onSearch(msg resumeSearchMsg) tea.Cmd {
	if msg.picker != p || msg.run != p.run {
		return nil // of a search that was stopped
	}
	if msg.start {
		return p.search()
	}
	for _, l := range msg.lines {
		switch {
		case l.Problem == core.SearchMissing:
			p.absent++
		case l.Problem != "":
			p.damaged++
		case l.SessionID != "":
			if r, ok := p.byID[l.SessionID]; ok {
				p.shown = append(p.shown, resumeHit{resumeRow: r, role: l.Role, line: l.Text})
				delete(p.byID, l.SessionID)
			}
		default:
			p.searched = l.Searched
		}
	}
	if msg.ended {
		p.Close()
		p.state, p.err = resumeDone, msg.err
		return nil
	}
	return p.next(msg.from)
}

// search asks the server for what the rows do not say themselves.
func (p *ResumePicker) search() tea.Cmd {
	ids := make([]string, len(p.rest))
	p.byID = make(map[string]resumeRow, len(p.rest))
	for i, r := range p.rest {
		ids[i] = r.id
		p.byID[r.id] = r
	}
	ctx, cancel := context.WithCancel(context.Background())
	p.stop = cancel
	s := &resumeSearch{lines: make(chan core.SearchLine, 64)}
	c, phrase := p.client, strings.TrimSpace(p.query)
	go func() {
		defer close(s.lines)
		s.err = c.SearchSessions(ctx, phrase, ids, func(l core.SearchLine) {
			select {
			case s.lines <- l:
			case <-ctx.Done():
			}
		})
	}()
	return p.next(s)
}

// next waits for more of the answer and takes all that is there.
func (p *ResumePicker) next(s *resumeSearch) tea.Cmd {
	msg := resumeSearchMsg{picker: p, run: p.run, from: s}
	return func() tea.Msg {
		l, ok := <-s.lines
		for ok {
			msg.lines = append(msg.lines, l)
			select {
			case l, ok = <-s.lines:
				continue
			default:
			}
			return msg
		}
		msg.ended, msg.err = true, s.err
		return msg
	}
}

// View draws the picker in width columns and about height lines.
func (p *ResumePicker) View(width, height int) string {
	if width <= 0 {
		width = 80
	}
	if height <= 0 {
		height = 24
	}
	if p.look.preview != nil {
		return p.drawPreview(width, height)
	}
	var b textBuilder
	line := cutLines(&b, "", width-1)
	line(p.st.bold.Render(i18n.T("Resume conversation")) + p.st.dim.Render(" · "+p.where()))
	typed := []rune(p.query)
	for ansi.StringWidth(string(typed)) > max(1, width-11) {
		typed = typed[1:] // the end is where the typing goes on
	}
	line(i18n.T("Search: ") + string(typed) + "▏")
	b.WriteString("\n")

	// The keys come last, but the rows get what they leave.
	var keys textBuilder
	left, budget := cutLines(&keys, "", width-1), max(3, height/5)
	hints(func(l string) {
		if budget--; budget >= 0 {
			left(l)
		}
	}, p.st, width, p.keys()...)
	per := 1
	for _, h := range p.shown {
		if h.line != "" {
			per = 2
		}
	}
	fit := min(8, max(1, (height-8-strings.Count(keys.String(), "\n"))/per))
	start := max(0, p.sel-fit+1)
	for i := start; i < min(start+fit, len(p.shown)); i++ {
		hit := p.st.hit(hitEnter, i, i == p.sel)
		p.row(func(text string) { line(hit + text) }, p.shown[i], i == p.sel, width-1)
	}
	if more := len(p.shown) - start - fit; more > 0 {
		line(p.st.hit(hitMove, len(p.shown)-1, false) + p.st.dim.Render(i18n.F("  … %d more", more)))
	}
	if len(p.shown) > 0 {
		b.WriteString("\n")
	}
	for _, text := range p.notes() {
		for _, l := range strings.Split(ansi.Wrap(text, width-1, ""), "\n") {
			line(p.st.dim.Render(l))
		}
	}
	b.WriteString(keys.String())
	return b.String()
}

// row draws a conversation. What is told of it makes room for the title, the
// ID first and the age last.
func (p *ResumePicker) row(line func(string), h resumeHit, selected bool, width int) {
	about := p.about(h.resumeRow)
	meta := func() string { return strings.Join(append([]string{""}, about...), " · ") }
	const title = 30
	for len(about) > 1 && width-2-ansi.StringWidth(meta()) < title {
		about = about[:len(about)-1]
	}
	if width-2-ansi.StringWidth(meta()) < title/2 {
		about = nil
	}
	if selected && p.look.name != nil {
		typed := []rune(*p.look.name)
		for ansi.StringWidth(string(typed)) > max(1, width-10) {
			typed = typed[1:]
		}
		line("❯ " + p.st.dim.Render(i18n.T("Name: ")) + string(typed) + "▏")
		return
	}
	name := ansi.Truncate(firstNonEmptyStr(termtext.Printable(strings.Join(strings.Fields(p.titleOf(h.resumeRow)), " ")), i18n.T("(untitled)")), min(60, width-2-ansi.StringWidth(meta())), "…")
	if selected {
		line("❯ " + p.st.bold.Render(name) + p.st.dim.Render(meta()))
	} else {
		line("  " + name + p.st.dim.Render(meta()))
	}
	if h.line == "" {
		return
	}
	who := "    " + i18n.T("agent: ")
	if h.role == "user" {
		who = "    " + i18n.T("you: ")
	}
	line(p.st.dim.Render(who) + p.around(safeLine(h.line), width-ansi.StringWidth(who)))
}

// around cuts text to width so that the phrase is in view, and marks it.
func (p *ResumePicker) around(text string, width int) string {
	phrase := strings.ToLower(strings.TrimSpace(p.query))
	low := strings.ToLower(text)
	at := strings.Index(low, phrase)
	if at < 0 {
		return text
	}
	r := []rune(text) // ToLower keeps the number of characters
	from := utf8.RuneCountInString(low[:at])
	to := from + utf8.RuneCountInString(phrase)
	start, mark := 0, ""
	if ansi.StringWidth(string(r[:to])) > width-1 {
		mark = "…"
		for start = from; start > 0 && ansi.StringWidth(string(r[start:from])) < width/3; {
			start--
		}
	}
	return mark + string(r[start:from]) + p.st.accent.Render(string(r[from:to])) + string(r[to:])
}

// notes says how the search stands.
func (p *ResumePicker) notes() []string {
	var out []string
	if p.note != "" {
		out = append(out, p.note)
	}
	all := len(p.rest)
	switch {
	case p.look.reading:
		out = append(out, i18n.T("Reading the conversations of the other folders…"))
	case len(p.rows) == 0 && p.query == "":
		out = append(out, p.none())
	case len(p.shown) == 0 && p.query == "" && p.look.onBranch:
		out = append(out, i18n.T("No conversation was last used on this branch. Those from before this version have none."))
	case len(p.shown) == 0 && p.query == "":
		out = append(out, i18n.T("Every conversation here is archived."))
	case p.state == resumeSearching:
		out = append(out, i18n.F("Searching messages… %d of %d", p.searched, all))
	case p.state == resumeStopped:
		out = append(out, i18n.F("Search stopped at %d of %d. Type to search again.", p.searched, all))
	case errors.Is(p.err, client.ErrSearchUnsupported):
		out = append(out, i18n.T("This server is too old to search messages: only titles and newest prompts were searched."))
	case p.err != nil:
		out = append(out, i18n.T("The search failed. ")+safeLine(p.errText(p.err, "ctrl+r")))
	case p.state == resumeDone && len(p.shown) == 0:
		out = append(out, i18n.F("No conversation has “%s” in its title or messages.", strings.TrimSpace(p.query)))
	}
	if p.damaged > 0 {
		out = append(out, i18n.N(p.damaged, "%d conversation could not be read.", "%d conversations could not be read."))
	}
	if p.absent > 0 {
		out = append(out, i18n.N(p.absent, "%d conversation has no messages on this server.", "%d conversations have no messages on this server."))
	}
	return out
}

// safeLine makes text from a transcript safe to draw on one line: escape
// sequences, control characters and invisible formatting are removed.
func safeLine(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case !unicode.IsPrint(r):
			return -1
		}
		return r
	}, ansi.Strip(s))
}
