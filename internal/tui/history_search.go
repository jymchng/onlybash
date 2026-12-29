package tui

// ctrl+r searches what was typed before (PRD-051), as Claude Code's dialog
// does: a list above the prompt, newest first, with the start of the chosen
// one below. Typing narrows it to those with every word, ↑ and ↓ move, enter
// or tab puts the chosen one in the input without sending it, esc leaves
// everything as it was, and ctrl+s goes through the scopes.

import (
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/termtext"
)

const (
	// historySearchLimit bounds the entries a search looks through.
	historySearchLimit = 5000
	searchRows         = 8 // of the list, and
	searchPreview      = 6 // of the chosen prompt
)

type searchScope int

const (
	scopeProject searchScope = iota
	scopeAll
	scopeConversation
	scopes
)

var scopeNames = [scopes]string{i18n.Mark("this project"), i18n.Mark("all projects"), i18n.Mark("this conversation")}

type historySearch struct {
	query   string
	scope   searchScope
	entries []searchEntry // newest first, without repeats
	shown   []int         // those that match, as indexes in entries
	sel     int           // in shown
	vim     bool          // opened by / in vim's NORMAL mode
}

type searchEntry struct {
	historyEntry
	full string // Display with its pastes
	low  []rune // full in lower case, as long as full
}

// openHistorySearch starts a search. The draft stays where it is.
func (m *model) openHistorySearch() {
	m.histSearch = new(historySearch)
	m.loadSearchEntries()
}

// loadSearchEntries reads the scope's entries from the history file, and
// adds what this TUI holds.
func (m *model) loadSearchEntries() {
	hs := m.histSearch
	project := m.historyProject()
	if hs.scope == scopeAll {
		project = ""
	}
	own := m.typedHere()
	all := slices.Clone(own.entries)
	slices.Reverse(all)
	for _, e := range readHistoryBackward(m.opts.HistoryFile, project, historySearchLimit) {
		if hs.scope != scopeConversation || e.Session != "" && e.Session == m.sessionID {
			all = append(all, e)
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].Timestamp > all[j].Timestamp })
	if hs.scope != scopeConversation {
		for i := len(m.inputHistory) - 1; i >= 0; i-- { // also without a file
			all = append(all, historyEntry{Display: m.inputHistory[i], Project: project, Pastes: m.pastesOf(m.inputHistory[i])})
		}
	}
	seen := map[string]bool{}
	hs.entries = nil
	for _, e := range all {
		full := expandTokens(e.Display, e.Pastes)
		key := imageTokenRE.ReplaceAllString(full, "") // the file has none
		if e.Display == "" || seen[key] {
			continue
		}
		seen[key] = true
		hs.entries = append(hs.entries, searchEntry{historyEntry: e, full: full, low: lowered(full)})
	}
	hs.find()
}

// lowered is s in lower case with as many characters as s has.
func lowered(s string) []rune { return []rune(strings.Map(unicode.ToLower, s)) }

// find lists the entries that have every word of the query.
func (hs *historySearch) find() {
	hs.shown, hs.sel = hs.shown[:0], 0
	words := strings.Fields(string(lowered(hs.query)))
	for i := range hs.entries {
		low := string(hs.entries[i].low)
		if !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(low, w) }) {
			hs.shown = append(hs.shown, i)
		}
	}
}

// chosen is the entry under the cursor, or nil.
func (hs *historySearch) chosen() *searchEntry {
	if hs.sel >= len(hs.shown) {
		return nil
	}
	return &hs.entries[hs.shown[hs.sel]]
}

// handleHistorySearchKey runs one key of an open search.
func (m *model) handleHistorySearchKey(msg tea.KeyMsg) tea.Cmd {
	hs := m.histSearch
	switch msg.String() {
	case "esc", "ctrl+g", "ctrl+c":
		m.histSearch = nil
	case "enter", "tab":
		m.histSearch = nil
		if e := hs.chosen(); e != nil {
			m.takeHistory(e.historyEntry)
		}
	case "up", "ctrl+p":
		hs.sel = max(0, hs.sel-1)
	case "down", "ctrl+n", "ctrl+r":
		hs.sel = max(0, min(len(hs.shown)-1, hs.sel+1))
	case "pgup":
		hs.sel = max(0, hs.sel-searchRows)
	case "pgdown":
		hs.sel = max(0, min(len(hs.shown)-1, hs.sel+searchRows))
	case "ctrl+s":
		hs.scope = (hs.scope + 1) % scopes
		m.loadSearchEntries()
	case "backspace", "ctrl+h":
		if r := []rune(hs.query); len(r) > 0 {
			hs.query = string(r[:len(r)-1])
			hs.find()
		}
	case "ctrl+u":
		hs.query = ""
		hs.find()
	default:
		text := string(msg.Runes)
		if msg.Type == tea.KeySpace {
			text = " "
		} else if msg.Type != tea.KeyRunes || msg.Alt {
			break
		}
		if text = safeLine(text); text != "" {
			hs.query += text
			hs.find()
		}
	}
	return nil
}

// takeHistory puts an earlier entry in the prompt, a shell command or not.
func (m *model) takeHistory(e historyEntry) {
	text := m.adoptPastes(e)
	if m.shellMode {
		command, ok := strings.CutPrefix(text, "!")
		if text = command; !ok {
			m.leaveShellMode()
		}
	}
	m.histPos = -1
	m.showHistory(text)
}

// historySearchLine draws the search above the prompt.
func (m *model) historySearchLine(width int) string {
	hs, st := m.histSearch, m.styles
	var b textBuilder
	line := cutLines(&b, "", width-1)
	line(st.bold.Render(i18n.T("Search prompts")) + st.dim.Render(" · "+i18n.Look(scopeNames[hs.scope])))
	typed := []rune(hs.query)
	for ansi.StringWidth(string(typed)) > max(1, width-11) {
		typed = typed[1:] // the end is where the typing goes on
	}
	line(i18n.T("Search: ") + string(typed) + "▏")

	// The list and the preview keep their heights while the cursor moves.
	fit := min(searchRows, max(1, (m.height-14)/2), max(1, len(hs.entries)))
	words := strings.Fields(string(lowered(hs.query)))
	start := max(0, hs.sel-fit+1)
	for i := start; i < start+fit; i++ {
		switch {
		case i < len(hs.shown):
			m.searchRow(line, i, words, width-1)
		case i > 0:
			line("")
		case hs.query == "":
			line(st.dim.Render(i18n.T("  No prompt was sent here yet.")))
		default:
			line(st.dim.Render(i18n.F("  No prompt has “%s”.", strings.TrimSpace(hs.query))))
		}
	}
	count := ""
	if len(hs.shown) > 0 {
		count = i18n.F("  %d of %d", hs.sel+1, len(hs.shown))
	}
	line(st.dim.Render(count))
	if room := min(searchPreview, m.height-14-fit); room > 0 {
		text := previewOf(hs.chosen(), words, room, width-3)
		for i := range room {
			row := ""
			if i < len(text) {
				row = "  " + markWords(text[i], words, width-3, st)
			}
			line(row)
		}
	}
	if hs.vim && hs.query == "" {
		line(st.dim.Render(i18n.T("for commands: esc, then i, then /")))
	}
	hints(line, st, width, i18n.T("↑/↓ select"), i18n.T("enter put in the prompt"), "ctrl+s "+i18n.Look(scopeNames[(hs.scope+1)%scopes]), i18n.T("esc cancel"))
	return b.String()
}

// hints draws keys and what they do on as few lines as they need.
func hints(line func(string), st *styles, width int, keys ...string) {
	row := keys[0]
	for _, key := range keys[1:] {
		if ansi.StringWidth(row+" · "+key) >= width {
			line(st.dim.Render(row))
			row = key
		} else {
			row += " · " + key
		}
	}
	line(st.dim.Render(row))
}

func (m *model) searchRow(line func(string), i int, words []string, width int) {
	hs := m.histSearch
	e, selected := &hs.entries[hs.shown[i]], i == hs.sel
	meta := ""
	if e.Timestamp > 0 {
		meta = " · " + agoLabel(time.UnixMilli(e.Timestamp))
	}
	if m.histSearch.scope == scopeAll && e.Project != "" {
		meta = " · " + safeLine(filepath.Base(e.Project)) + meta
	}
	if width-2-ansi.StringWidth(meta) < 20 {
		meta = ""
	}
	mark := "  "
	if selected {
		mark = "❯ "
	}
	line(m.styles.hit(hitEnter, i, selected) + mark + markWords(oneRow(e.Display), words, width-2-ansi.StringWidth(meta), m.styles) + m.styles.dim.Render(meta))
}

// oneRow is a text of several lines on one.
func oneRow(s string) string {
	return safeLine(strings.ReplaceAll(strings.TrimSpace(s), "\n", " ⏎ "))
}

// previewOf is the start of a prompt with what was pasted into it. When the
// lines do not show the words, the last one is the first that has one.
func previewOf(e *searchEntry, words []string, room, width int) []string {
	if e == nil {
		return nil
	}
	var out []string
	found := func(s string) bool {
		low := string(lowered(s))
		return slices.ContainsFunc(words, func(w string) bool { return strings.Contains(low, w) })
	}
	shown, late := len(words) == 0, ""
	for l := range strings.Lines(strings.TrimSpace(e.full)) {
		l = safeLine(strings.TrimRight(l, "\n"))
		if len(out) < room {
			for _, row := range strings.Split(ansi.Wrap(l, max(1, width), ""), "\n") {
				if out = append(out, row); len(out) <= room && found(row) {
					shown = true
				}
			}
		} else if shown {
			break
		}
		if !shown && found(l) {
			late = l
			break
		}
	}
	more := len(out) > room
	out = out[:min(len(out), room)]
	switch {
	case !shown && late != "" && room > 1:
		out = append(out[:min(len(out), room-1)], late)
	case more:
		out[room-1] = ansi.Truncate(out[room-1], max(1, width-2), "") + " …"
	}
	return out
}

// markWords cuts text to width so that the first of the words is in view,
// and marks each of them. The words are in lower case.
func markWords(text string, words []string, width int, st *styles) string {
	r, low := []rune(text), lowered(text)
	marked := make([]bool, len(r))
	first, end := len(r), 0
	for _, w := range words {
		word := []rune(w)
		for i := 0; i+len(word) <= len(low); i++ {
			if slices.Equal(low[i:i+len(word)], word) {
				for j := range word {
					marked[i+j] = true
				}
				if i < first {
					first, end = i, i+len(word)
				}
			}
		}
	}
	start, head := 0, ""
	if end > 0 && ansi.StringWidth(string(r[:end])) > width-1 {
		head = "…"
		for start = first; start > 0 && ansi.StringWidth(string(r[start:first])) < width/3; {
			start--
		}
	}
	var b textBuilder
	b.WriteString(head)
	for i := start; i < len(r); {
		j := i
		for j < len(r) && marked[j] == marked[i] {
			j++
		}
		part := termtext.Printable(string(r[i:j]))
		if marked[i] {
			part = st.accent.Render(part)
		}
		b.WriteString(part)
		i = j
	}
	return ansi.Truncate(b.String(), max(1, width), "…")
}
