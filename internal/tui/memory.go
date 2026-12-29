package tui

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/memory"
	"github.com/jymchng/onlybash/internal/runtime"
)

type memorySheet struct {
	files         []memory.File  // loaded files, notes, then indexed files
	indexed       []memory.Entry // the last len(indexed) files
	shown         int            // how many of indexed the model sees
	about         map[int]string // for an import, by its place in files: who imports it, or why it is not loaded
	notes         *memory.Notes
	kept          []*memory.Note // the files after MEMORY.md, from place keptAt
	keptAt        int
	deleting      int // the row whose note d deletes when typed again
	selected      int // 1-based file row, followed by the optional folder action
	toggleFocused bool
	problem       string
	unread        bool // problem is why a file or setting could not be read
}

func (m *model) openMemory() {
	if host := m.host(); host != "" {
		m.sessionReply("/memory", i18n.F("This conversation works on %s, and its memory files are there. Ask for them in a prompt.", host), true)
		return
	}
	if m.opts.RemoteServer {
		m.history = append(m.history, m.styles.dim.Render("  "+i18n.T("/memory is available with the per-user daemon."))+"\n\n")
		return
	}
	dir := projectDir(&m.opts)
	files, notes, err := config.ProjectMemory(dir)
	base, _ := filepath.EvalSymlinks(dir)
	p := &memorySheet{notes: notes, selected: 1, about: map[int]string{}}
	if err != nil {
		p.problem, p.unread = m.errText(err, ""), true
	}
	loaded, index, indexErr, loadErr := m.projectInstructions(dir)
	if loadErr != nil && p.problem == "" {
		p.problem = loadErr.Error()
	}
	for _, f := range files {
		info, err := os.Stat(f.Path())
		about := ""
		if i := loadedAt(loaded, f); i >= 0 {
			about = loaded[i].Problem()
		}
		if about != "" {
			p.about[len(p.files)] = about
		}
		if about != "" || f.Text != "" || err == nil && info.Mode().IsRegular() {
			p.files = append(p.files, f)
		} else if errors.Is(err, fs.ErrNotExist) && f.Name == "ONLYBASH.md" &&
			(f.Scope == "User" || f.Root == base) {
			p.files = append(p.files, f)
		}
		p.addImports(loaded, f)
	}
	if notes != nil {
		p.files = append(p.files, notes.File())
		p.addNotes()
	}
	if indexErr != nil && p.problem == "" {
		p.problem, p.unread = m.errText(indexErr, ""), true
	}
	for _, l := range runtime.RulesAbove(context.Background(), dir, index) {
		p.about[len(p.files)] = i18n.T("with the files it is for")
		if problem := l.Problem(); problem != "" {
			p.about[len(p.files)] = problem
		}
		p.files = append(p.files, l.File)
	}
	p.indexed, p.shown = index.Entries, index.Shown(memory.MaxIndexBytes)
	for _, e := range p.indexed {
		p.files = append(p.files, e.File)
	}
	m.memoryPanel = p
}

// projectInstructions is what a task in dir gets: the instruction files as
// they fit, and the index of those it only names.
func (m *model) projectInstructions(dir string) (loaded []memory.Loaded, index memory.Index, indexErr, err error) {
	if m.indexer == nil {
		m.indexer = memory.NewIndexer()
	}
	index, indexErr = config.InstructionIndex(context.Background(), dir, m.indexer)
	loaded, err = runtime.ProjectInstructions(context.Background(), dir, m.ruleSources(), index)
	return loaded, index, indexErr, err
}

func loadedAt(loaded []memory.Loaded, f memory.File) int {
	return slices.IndexFunc(loaded, func(l memory.Loaded) bool { return (l.From == "" || f.Above) && l.File == f })
}

// addImports lists what f and the files it imports name, below f.
func (p *memorySheet) addImports(loaded []memory.Loaded, f memory.File) {
	i := loadedAt(loaded, f)
	if i < 0 {
		return
	}
	for _, l := range loaded[i+1:] {
		if l.From == "" {
			return
		}
		if l.File.Above { // a rule, which is listed itself
			continue
		}
		about := "from " + filepath.Base(l.From)
		if problem := l.Problem(); problem != "" {
			about = problem + " · " + about
		}
		p.about[len(p.files)] = about
		l.File.Scope = "Import"
		p.files = append(p.files, l.File)
	}
}

func (m *model) handleMemoryKey(msg tea.KeyMsg) tea.Cmd {
	p := m.memoryPanel
	if p.deleteKey(m, msg.String()) {
		return nil
	}
	switch msg.String() {
	case "esc", "ctrl+c":
		m.memoryPanel = nil
	case "tab", "shift+tab":
		p.toggleFocused = !p.toggleFocused
	case "up", "k":
		if !p.toggleFocused {
			p.selected = max(1, p.selected-1)
		}
	case "down", "j":
		if !p.toggleFocused {
			p.selected = min(p.rows(), p.selected+1)
		}
	case " ", "enter":
		if p.toggleFocused {
			enabled := p.notes == nil
			if err := config.SetProjectAutoMemory(projectDir(&m.opts), enabled); err != nil {
				p.problem = i18n.T("Not saved. ") + m.errText(err, "")
				return nil
			}
			m.openMemory()
			m.memoryPanel.toggleFocused = true
			m.memoryPanel.selected = min(p.selected, m.memoryPanel.rows())
			if (m.memoryPanel.notes != nil) != enabled && m.memoryPanel.problem == "" {
				m.memoryPanel.problem = i18n.T("Auto memory is controlled by a higher-priority setting.")
			}
			return nil
		}
		if msg.String() != "enter" || p.selected < 1 || p.selected > p.rows() {
			return nil
		}
		if p.selected > len(p.files) {
			dir := p.notes.Dir
			return func() tea.Msg {
				if err := os.MkdirAll(dir, 0o700); err != nil {
					return memoryEditorMsg{err: err}
				}
				opener := "xdg-open"
				switch goruntime.GOOS {
				case "darwin":
					opener = "open"
				case "windows":
					opener = "explorer.exe"
				}
				return memoryEditorMsg{err: exec.Command(opener, dir).Run(), path: dir}
			}
		}
		f := p.files[p.selected-1]
		if _, err := os.Stat(f.Path()); err != nil && p.about[p.selected-1] != "" {
			p.problem = i18n.F("This file is %s.", memory.ImportMissing)
			return nil
		}
		cmd, err := editMemoryFile(f, p.notes)
		if err != nil {
			p.problem = m.errText(err, "")
			return nil
		}
		return cmd
	}
	return nil
}

func (p *memorySheet) rows() int {
	if p.notes != nil {
		return len(p.files) + 1
	}
	return len(p.files)
}

func editMemoryFile(file memory.File, notes *memory.Notes) (tea.Cmd, error) {
	editor := strings.Fields(os.Getenv("VISUAL"))
	if len(editor) == 0 {
		editor = strings.Fields(os.Getenv("EDITOR"))
	}
	if len(editor) == 0 {
		editor = []string{"vi"}
		if goruntime.GOOS == "windows" {
			editor[0] = "notepad"
		}
	}
	executable, err := exec.LookPath(editor[0])
	if err != nil {
		return nil, errs.Errorf("the editor %s was not found: set EDITOR to one that is installed, then start onlybash again", editor[0])
	}
	path := file.Path()
	if notes == nil || file.Root != notes.Dir {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return nil, err
		}
		return tea.ExecProcess(onTerminal(exec.Command(executable, append(editor[1:], path)...)), func(err error) tea.Msg {
			return memoryEditorMsg{err: err, path: file.Path()}
		}), nil
	}

	// Lock only at save time. The editor can stay open while runs use memory.
	before, truncated, err := notes.ReadFile(file.Name)
	if err != nil {
		return nil, err
	}
	if truncated {
		return nil, errs.Errorf("edit %s directly to trim it to %d KB", path, memory.MaxNotesBytes/1024)
	}
	temp, err := os.CreateTemp("", "onlybash-memory-*.md")
	if err != nil {
		return nil, err
	}
	_, writeErr := temp.WriteString(before)
	if err := errors.Join(writeErr, temp.Close()); err != nil {
		_ = os.Remove(temp.Name())
		return nil, err
	}
	path = temp.Name()
	return tea.ExecProcess(onTerminal(exec.Command(executable, append(editor[1:], path)...)), func(err error) tea.Msg {
		if err == nil {
			draft := memory.File{Root: filepath.Dir(path), Name: filepath.Base(path)}
			text, truncated, readErr := draft.Read()
			err = readErr
			if err == nil && truncated {
				err = errs.Errorf("a file of auto memory is limited to %d KB", memory.MaxNotesBytes/1024)
			}
			if err == nil && text != before {
				_, err = notes.SaveFile(context.Background(), file.Name, memory.Version(before), text)
			}
		}
		if err != nil {
			return memoryEditorMsg{err: errs.Errorf("%w (draft kept at %s)", err, path)}
		}
		_ = os.Remove(path)
		return memoryEditorMsg{path: file.Path()}
	}), nil
}

type memoryEditorMsg struct {
	err  error
	path string
}

// pathRows breaks a line with a path in it for the window, after a "/" where
// it has to: nothing of the path is left out.
func pathRows(text string, width int) []string {
	return strings.Split(ansi.Wrap(text, max(10, width), "/"), "\n")
}

func (m *model) renderMemorySheet(width int) string {
	p, st := m.memoryPanel, m.styles
	var b textBuilder
	b.WriteString(st.dim.Render(strings.Repeat("▔", max(1, width))) + "\n  " + st.bold.Render(i18n.T("Memory")) + "\n\n")
	state := i18n.T("off")
	if p.notes != nil {
		state = i18n.T("on")
	}
	row := func(i int, line string) string {
		cursor := "  "
		on := (p.toggleFocused && i == 0) || (!p.toggleFocused && p.selected == i)
		if on {
			cursor = st.accent.Render("❯ ")
		}
		hit := st.hit(hitEnter, i, on)
		return hit + "  " + cursor + strings.Join(pathRows(line, width-4), "\n"+hit+"      ") + "\n"
	}
	b.WriteString(row(0, i18n.T("Auto-memory")+"  "+state) + "\n")
	file := func(i int) string {
		if i == len(p.files) {
			return row(i+1, i18n.T("Open learned notes folder"))
		}
		f := p.files[i]
		name, detail := i18n.Look(f.Scope)+" · "+stripANSI(filepath.Base(f.Name)), []string{f.Path()}
		if k := i - (len(p.files) - len(p.indexed)); k >= 0 {
			name, detail = stripANSI(p.indexed[k].Path), []string{p.indexed[k].Scope}
			if k >= p.shown {
				detail[0] += i18n.T(" · not listed in the prompt")
			}
		} else if about := p.about[i]; about != "" {
			detail = []string{about, f.Path()}
			if one := about + " · " + f.Path(); ansi.StringWidth(one) <= width-4 {
				detail = []string{one}
			}
		}
		text := row(i+1, name)
		for _, d := range detail {
			for _, l := range pathRows(stripANSI(d), width-4) {
				text += "    " + st.dim.Render(l) + "\n"
			}
		}
		return text
	}
	// Six files at most, fewer where their paths take more rows.
	room := max(2, m.height-10)
	sel := max(0, p.selected-1)
	first := sel
	var rows []string
	add := func(i int) bool {
		text := file(i)
		n := strings.Count(text, "\n")
		if len(rows) == 6 || len(rows) > 0 && n > room {
			return false
		}
		room -= n
		if i < first {
			rows = slices.Insert(rows, 0, text)
		} else {
			rows = append(rows, text)
		}
		return true
	}
	for i := sel; i >= 0 && add(i); i-- {
		first = i
	}
	for i := sel + 1; i < p.rows() && add(i); i++ {
	}
	for j, text := range rows {
		if k := first + j - (len(p.files) - len(p.indexed)); k == 0 || k > 0 && j == 0 && first+j < len(p.files) {
			b.WriteString("  " + st.bold.Render(i18n.T("For some files (load when one is used)")) + "\n")
		}
		b.WriteString(text)
	}
	if p.problem != "" {
		b.WriteString("\n" + errorRows(st, p.problem, width))
	}
	hint := i18n.T("↑/↓ choose file · enter open · tab auto-memory · esc close")
	if p.toggleFocused {
		hint = i18n.T("space toggle · tab files · esc close")
	}
	if h := p.noteHint(); h != "" {
		hint = h
	}
	if p.unread {
		hint = i18n.Look(retryHint)
	}
	b.WriteString("\n  " + st.dim.Render(hint) + "\n")
	return b.String()
}

// The scopes of memory files (memory.File), as the list shows them.
var _ = []string{i18n.Mark("User"), i18n.Mark("Project"), i18n.Mark("Managed"), i18n.Mark("Auto memory")}
