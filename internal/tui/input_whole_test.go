//go:build !windows

package tui

import (
	"io"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// textSink is a program that only collects the text it gets.
type textSink struct{ got chan string }

func (s textSink) Init() tea.Cmd { return nil }
func (s textSink) View() string  { return "" }
func (s textSink) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if key, ok := msg.(tea.KeyMsg); ok && (key.Type == tea.KeyRunes || key.Type == tea.KeySpace) {
		s.got <- string(key.Runes)
	}
	return s, nil
}

// What is typed or pasted at once comes whole and without another key, whatever
// its length: Bubble Tea takes 256 bytes at a time, waits for more when it got
// that many, and drops a letter that is cut in two.
func TestAllThatIsTypedComes(t *testing.T) {
	t.Parallel()
	var all sync.WaitGroup
	some := make(chan struct{}, 8) // programs at once
	for _, how := range []string{"early", "typed", "pasted"} {
		for _, letter := range []string{"x", "ä", "🙂"} {
			for _, size := range []int{1, 159, 160, 161, 243, 250, 255, 256, 257, 512, 680, 3000} {
				all.Go(func() {
					some <- struct{}{}
					defer func() { <-some }()
					want := strings.Repeat("x", size%len(letter)) + strings.Repeat(letter, size/len(letter))
					if got := whatComes(t, how, want); got != want {
						t.Errorf("%s, %d bytes of %s: %d bytes came", how, size, letter, len(got))
					}
				})
			}
		}
	}
	all.Wait()
}

func whatComes(t *testing.T, how, text string) (got string) {
	in, w, err := os.Pipe()
	if err != nil {
		t.Error(err)
		return ""
	}
	defer in.Close()
	defer w.Close()
	r := newEscapeReader(in)
	if how == "early" {
		_, _ = w.WriteString(text)
		r.begin()
	}
	sink := textSink{make(chan string, 4096)}
	p := tea.NewProgram(sink, tea.WithInput(r), tea.WithOutput(io.Discard), tea.WithoutSignalHandler(), tea.WithoutRenderer(), tea.WithFilter(r.typed))
	ended := make(chan struct{})
	go func() { defer close(ended); _, _ = p.Run() }()
	defer func() { p.Quit(); <-ended }() // unlike Kill it waits for the reading loop
	switch how {
	case "typed":
		_, _ = w.WriteString(text)
	case "pasted":
		_, _ = w.WriteString(pasteBegins + text + pasteEnds)
	}
	for wait := time.After(10 * time.Second); len(got) < len(text); {
		select {
		case s := <-sink.got:
			got += s
		case <-wait:
			return got
		}
	}
	return got
}
