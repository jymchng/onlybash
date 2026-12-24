package tui

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/memory"
	"github.com/jymchng/onlybash/internal/runtime"
)

type memorySheet struct {
	files         []memory.File  // loaded files, notes, then indexed files
	indexed       []memory.Entry // the last len(indexed) files
	shown         int            // how many of indexed the model sees
	about         map[int]string // for an import, by its place in files: who imports it, or why it is not loaded
	notes         *memory.Notes
	selected      int // 1-based file row, followed by the optional folder action
	toggleFocused bool
	problem       string
	unread        bool // problem is why a file or setting could not be read
}

func (m *model) openMemory() {
	if m.opts.RemoteServer {
		m.history = append(m.history, m.styles.dim.Render("  /memory is available with the per-user daemon.")+"\n\n")
		return
	}
	dir := projectDir(m.opts)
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
		if about != "" || err == nil && info.Mode().IsRegular() {
			p.files = append(p.files, f)
		} else if errors.Is(err, fs.ErrNotExist) && f.Name == "ONLYBASH.md" &&
			(f.Scope == "User" || f.Root == base) {
			p.files = append(p.files, f)
		}
		p.addImports(loaded, f)
	}
	if notes != nil {
		p.files = append(p.files, notes.File())
	}
	if indexErr != nil && p.problem == "" {
		p.problem, p.unread = m.errText(indexErr, ""), true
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
	return slices.IndexFunc(loaded, func(l memory.Loaded) bool { return l.From == "" && l.File == f })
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
			if err := config.SetProjectAutoMemory(projectDir(m.opts), enabled); err != nil {
				p.problem = "Not saved. " + m.errText(err, "")
				return nil
			}
			m.openMemory()
			m.memoryPanel.toggleFocused = true
			m.memoryPanel.selected = min(p.selected, m.memoryPanel.rows())
			if (m.memoryPanel.notes != nil) != enabled && m.memoryPanel.problem == "" {
				m.memoryPanel.problem = "Auto memory is controlled by a higher-priority setting."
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
			p.problem = "This file is " + memory.ImportMissing + "."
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
		return nil, fmt.Errorf("the editor %s was not found: set EDITOR to one that is installed, then start onlybash again", editor[0])
	}
	path := file.Path()
	if notes == nil || file != notes.File() {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return nil, err
		}
		return tea.ExecProcess(exec.Command(executable, append(editor[1:], path)...), func(err error) tea.Msg {
			return memoryEditorMsg{err: err, path: file.Path()}
		}), nil
	}

	// Lock only at save time. The editor can stay open while runs use memory.
	before, truncated, err := notes.Read()
	if err != nil {
		return nil, err
	}
	if truncated {
		return nil, fmt.Errorf("edit %s directly to trim it to %d bytes", path, memory.MaxNotesBytes)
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
	return tea.ExecProcess(exec.Command(executable, append(editor[1:], path)...), func(err error) tea.Msg {
		if err == nil {
			draft := memory.File{Root: filepath.Dir(path), Name: filepath.Base(path)}
			text, truncated, readErr := draft.Read()
			err = readErr
			if err == nil && truncated {
				err = fmt.Errorf("auto memory is limited to %d bytes", memory.MaxNotesBytes)
			}
			if err == nil && text != before {
				_, err = notes.Save(context.Background(), memory.Version(before), text)
			}
		}
		if err != nil {
			return memoryEditorMsg{err: fmt.Errorf("%w (draft kept at %s)", err, path)}
		}
		_ = os.Remove(path)
		return memoryEditorMsg{path: file.Path()}
	}), nil
}

type memoryEditorMsg struct {
	err  error
	path string
}

func (m *model) renderMemorySheet(width int) string {
	p, st := m.memoryPanel, m.styles
	var b strings.Builder
	b.WriteString(st.dim.Render(strings.Repeat("▔", max(1, width))) + "\n  " + st.bold.Render("Memory") + "\n\n")
	state := "off"
	if p.notes != nil {
		state = "on"
	}
	row := func(i int, line string) {
		cursor := "  "
		if (p.toggleFocused && i == 0) || (!p.toggleFocused && p.selected == i) {
			cursor = st.accent.Render("❯ ")
		}
		fmt.Fprintf(&b, "  %s%s\n", cursor, truncate(line, max(1, width-4)))
	}
	row(0, "Auto-memory  "+state)
	b.WriteString("\n")
	visible := min(6, max(1, (m.height-10)/2))
	start := max(0, p.selected-visible)
	for i := start; i < min(p.rows(), start+visible); i++ {
		if i == len(p.files) {
			row(i+1, "Open learned notes folder")
			continue
		}
		f := p.files[i]
		if k := i - (len(p.files) - len(p.indexed)); k >= 0 {
			e := p.indexed[k]
			if k == 0 || i == start {
				b.WriteString("  " + st.bold.Render("Indexed (read on demand)") + "\n")
			}
			row(i+1, stripANSI(e.Path))
			detail := e.Scope
			if k >= p.shown {
				detail += " · not shown to the model"
			}
			b.WriteString("    " + st.dim.Render(truncate(stripANSI(detail), max(1, width-4))) + "\n")
			continue
		}
		row(i+1, f.Scope+" · "+stripANSI(filepath.Base(f.Name)))
		detail := f.Path()
		if about := p.about[i]; about != "" {
			detail = about + " · " + detail
		}
		b.WriteString("    " + st.dim.Render(truncate(stripANSI(detail), max(1, width-4))) + "\n")
	}
	if p.problem != "" {
		b.WriteString("\n" + errorRows(st, p.problem, width))
	}
	hint := "↑/↓ choose file · enter open · tab auto-memory · esc close"
	if p.toggleFocused {
		hint = "space toggle · tab files · esc close"
	}
	if p.unread {
		hint = retryHint
	}
	b.WriteString("\n  " + st.dim.Render(hint) + "\n")
	return b.String()
}
