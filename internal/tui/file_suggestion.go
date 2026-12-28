package tui

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/shell"
	"github.com/jymchng/onlybash/internal/termtext"
)

// maxSuggested is how many paths of the fileSuggestion command are offered.
const maxSuggested = 15

// fileSuggestions is what the fileSuggestion command said last. One command
// runs at a time: what was typed meanwhile is asked when it ends.
type fileSuggestions struct {
	_       [0]func()
	running bool
	asked   bool // query is of a command, not the start value
	query   string
	files   []string
}

type suggestedFilesMsg struct {
	query string
	files []string
}

// suggestFiles asks the fileSuggestion command about the @word being typed,
// when the last answer is about another. The command gets {"query": …} on
// stdin and prints paths, one a line; it is given five seconds.
func (m *model) suggestFiles() tea.Cmd {
	s, command := &m.suggest, m.opts.FileSuggestion
	if command == "" || s.running || !m.mentionOpen {
		return nil
	}
	query := strings.TrimPrefix(activeToken(m.input.Value()), "@")
	if s.asked && query == s.query {
		return nil
	}
	s.running, s.asked = true, true
	dir := m.opts.Workspace
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		input, _ := json.Marshal(map[string]string{"query": query})
		cmd := shell.Command(ctx, statusShell(), command)
		cmd.Dir, cmd.Stdin = dir, bytes.NewReader(input)
		cmd.Env = append(envvar.WithoutTelemetry(os.Environ()), "ONLYBASH_PROJECT_DIR="+dir, "CLAUDE_PROJECT_DIR="+dir)
		cmd.WaitDelay = time.Second
		out, _ := cmd.Output()
		msg := suggestedFilesMsg{query: query}
		for line := range strings.Lines(string(out)) {
			if line = termtext.Printable(strings.TrimSpace(line)); line != "" && len(msg.files) < maxSuggested {
				msg.files = append(msg.files, line)
			}
		}
		return msg
	}
}

// suggestedMentions are the rows of the command's paths, in its order.
func (m *model) suggestedMentions(seen map[string]bool) (out []mention) {
	for _, path := range m.suggest.files {
		if !seen["@"+path] {
			out = append(out, fileMention(path))
		}
	}
	return out
}
