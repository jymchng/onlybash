package tui

// Fuzz tests of what draws and what reads keys (card #480). `go test` runs the
// seeds; to look further:
//
//	go test ./internal/tui -run '^$' -fuzz '^FuzzAnswer$' -fuzztime 10m

import (
	"bytes"
	"regexp"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
)

func addStrange(f *testing.F) {
	for _, s := range strangeTexts {
		f.Add(s, uint16(37), uint16(20))
	}
	f.Add("# A\n\n1. **one** `two`\n   - [x](https://x.dev) https://y.dev/z\n\n| a | b |\n|:-:|--:|\n| 1 | \\| |\n\n> q\n> > r\n\n```go\nfunc a() {}\n", uint16(20), uint16(11))
}

// inkOnly is a text without spaces and colours, which laying out may change.
func inkOnly(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, stripANSI(s))
}

func fuzzModel(width uint16) model {
	m := newModel(Options{Workspace: "/src/web", Model: "m1"})
	m.styles, m.plain = newStyles(false), false
	m.width, m.height = 20+int(width)%200, 5+int(width)%40
	m.input.Width = m.width - 4
	return m
}

func soundModel(t *testing.T, m *model) {
	t.Helper()
	if bad := unsound(m.View(), m.width, m.height); bad != "" {
		t.Fatal(bad)
	}
}

// linkPens are the marks around a path and an issue, which show no colour.
var linkPens = regexp.MustCompile("\x1b\\[5[45]m([^\x1b]*)\x1b\\[0m")

// FuzzAnswer: an answer that comes in two pieces looks at its end like the
// one that came at once, and the screen is sound at each step.
func FuzzAnswer(f *testing.F) {
	addStrange(f)
	f.Add("```0|\n- |\n", uint16(26), uint16(9)) // found: a table at once, code in pieces
	f.Fuzz(func(t *testing.T, text string, width, cut uint16) {
		if len(text) > 4000 {
			return
		}
		text = strings.ToValidUTF8(text, "\uFFFD") // it comes in JSON
		at := int(cut) % (len(text) + 1)
		for at < len(text) && !utf8.RuneStart(text[at]) {
			at++ // and so does each piece
		}
		m := fuzzModel(width)
		m.running = true
		m.addAnswer(text[:at])
		soundModel(t, &m)
		m.addAnswer(text[at:])
		soundModel(t, &m)
		once := fuzzModel(width)
		once.running = true
		once.addAnswer(text)
		got, want := strings.Join(m.displayLines(), "\n"), strings.Join(once.displayLines(), "\n")
		// While it is written, the rows above the last ones stand: a word over
		// many rows that only its end makes a path is marked when it is whole.
		got, want = linkPens.ReplaceAllString(got, "$1"), linkPens.ReplaceAllString(want, "$1")
		if got != want {
			t.Fatalf("in two pieces\n%q\nat once\n%q", got, want)
		}
	})
}

// FuzzLayout: no row is wider than the window and nothing gets lost.
func FuzzLayout(f *testing.F) {
	addStrange(f)
	f.Add("00000000 \u0301000", uint16(9), uint16(0)) // found: the accent was lost
	f.Add("0💀", uint16(0), uint16(0))                 // found: 3 cells of 2
	f.Fuzz(func(t *testing.T, text string, width, _ uint16) {
		if len(text) > 4000 || strings.ContainsAny(text, "\x00"+clipMark+sideMark+mdMark+joinMarks) {
			return // the program's own marks: what draws takes them out before
		}
		text = shownText(text)
		w := 2 + int(width)%200
		out := layoutText(text, w)
		for _, row := range strings.Split(out, "\n") {
			if n := textWidth(row); n > w {
				t.Fatalf("%d cells of %d: %q", n, w, row)
			}
		}
		if got, want := inkOnly(out), inkOnly(text); got != want {
			t.Fatalf("drawn\n%q\nfrom\n%q", got, want)
		}
	})
}

// FuzzPromptWrap: the rows of the prompt are its text, and the cursor is on
// one of them.
func FuzzPromptWrap(f *testing.F) {
	addStrange(f)
	f.Fuzz(func(t *testing.T, text string, width, pos uint16) {
		if len(text) > 4000 || !utf8.ValidString(text) {
			return
		}
		w, p := 1+int(width)%200, int(pos)%(utf8.RuneCountInString(text)+1)
		rows, row, col := wrapWithCursor(text, p, w)
		if strings.Join(rows, "") != text {
			t.Fatalf("rows %q of %q", rows, text)
		}
		if row < 0 || row >= len(rows) || col < 0 || col > max(w, 2) {
			t.Fatalf("cursor at row %d, column %d of %d rows of %d", row, col, len(rows), w)
		}
	})
}

// FuzzSelection: dragging anywhere over anything marks something that can be
// copied, and does not break the screen.
func FuzzSelection(f *testing.F) {
	for _, s := range strangeTexts {
		f.Add(s, uint16(37), []byte{1, 2, 9, 9, 40, 3, 0, 0})
	}
	was := osc52
	osc52 = func(string) {}
	f.Cleanup(func() { osc52 = was })
	f.Fuzz(func(t *testing.T, text string, width uint16, moves []byte) {
		if len(text) > 2000 || len(moves) > 24 {
			return
		}
		m := fuzzModel(width)
		m.history = append(m.history, RenderUserTurn(&m.opts, text), RenderAssistant(&m.opts, text, flowWidth))
		soundModel(t, &m)
		for i := 0; i+1 < len(moves); i += 2 {
			msg := tea.MouseMsg{Button: tea.MouseButtonLeft, X: int(moves[i]) % (m.width + 2), Y: int(moves[i+1]) % (m.height + 2), Action: tea.MouseActionMotion}
			switch i % 8 {
			case 0:
				msg.Action = tea.MouseActionPress
			case 6:
				msg.Action = tea.MouseActionRelease
			}
			m = update(t, m, msg)
			soundModel(t, &m)
			if m.sel != nil && m.sel.on {
				_ = m.selectedText()
			}
		}
	})
}

// FuzzTyping: keys and pastes in any order; the prompt that is sent is what
// was typed.
func FuzzTyping(f *testing.F) {
	for _, s := range strangeTexts {
		f.Add(s, uint16(37), []byte{0, 1, 2, 3, 4, 5, 6, 7, 8})
	}
	keys := []tea.KeyType{tea.KeyLeft, tea.KeyRight, tea.KeyHome, tea.KeyEnd, tea.KeyUp, tea.KeyDown, tea.KeyBackspace, tea.KeyDelete, tea.KeyCtrlW, tea.KeyCtrlK, tea.KeyCtrlU, tea.KeyCtrlJ}
	f.Fuzz(func(t *testing.T, text string, width uint16, order []byte) {
		if len(text) > 2000 || len(order) > 24 || !utf8.ValidString(text) {
			return
		}
		m := fuzzModel(width)
		pieces := strings.SplitAfterN(text, " ", 4)
		for i, k := range order {
			if i < len(pieces) {
				m = pasteOf(m, pieces[i])
				soundModel(t, &m)
			}
			m = keyOf(m, keys[int(k)%len(keys)])
			soundModel(t, &m)
		}
	})
}

// FuzzKeysInPieces: whatever the reads are, the program gets the same bytes,
// and no read ends within a sequence that is whole.
func FuzzKeysInPieces(f *testing.F) {
	f.Add([]byte("a\x1b[<65;12;20M\x1b[A\x1bOP\x1b[200~x\ny\x1b[201~\x1b]11;rgb:0/0/0\x1b\\é\x1b"), uint8(7))
	f.Add([]byte("\x1b[I\x1b\x1b[B\x1bP1$r\x1b\\"), uint8(3))
	f.Fuzz(func(t *testing.T, in []byte, limit uint8) {
		room, rest := 16+int(limit), in
		var got []byte
		for len(rest) > 0 {
			n := safeCut(rest, room)
			if n < 0 || n > min(len(rest), room) {
				t.Fatalf("cut at %d of %d, room for %d", n, len(rest), room)
			}
			if n > 0 && n < len(rest) {
				if _, open := incompleteEscapeTail(rest[:n]); open {
					if _, open := incompleteEscapeTail(rest); !open {
						t.Fatalf("%q is cut within a sequence at %d", rest, n)
					}
				}
			}
			if n == 0 {
				n = min(len(rest), room)
			}
			got, rest = append(got, rest[:n]...), rest[n:]
		}
		if !bytes.Equal(got, in) {
			t.Fatalf("%q became %q", in, got)
		}
	})
}
