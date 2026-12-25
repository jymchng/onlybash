package tui

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/core"
)

func vimModel(t *testing.T, set func(*Options)) model {
	t.Helper()
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	o := Options{Workspace: "/w", EditorMode: "vim"}
	if set != nil {
		set(&o)
	}
	m := newModel(o)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	return next.(model)
}

// vimType sends keys: names in <>, everything else as typed characters.
func vimType(t *testing.T, m model, keys string) model {
	t.Helper()
	named := map[string]tea.KeyMsg{"esc": {Type: tea.KeyEsc}, "enter": {Type: tea.KeyEnter}, "up": {Type: tea.KeyUp}, "down": {Type: tea.KeyDown},
		"left": {Type: tea.KeyLeft}, "right": {Type: tea.KeyRight}, "bs": {Type: tea.KeyBackspace}, "del": {Type: tea.KeyDelete},
		"c-j": {Type: tea.KeyCtrlJ}, "c-w": {Type: tea.KeyCtrlW}, "c-r": {Type: tea.KeyCtrlR}, "c-s": {Type: tea.KeyCtrlS}, "c-q": {Type: tea.KeyCtrlQ},
		"tab": {Type: tea.KeyTab}, "home": {Type: tea.KeyHome}, "end": {Type: tea.KeyEnd}, "space": {Type: tea.KeySpace, Runes: []rune{' '}}}
	for keys != "" {
		k := tea.KeyMsg{Type: tea.KeyRunes}
		if end := strings.Index(keys, ">"); keys[0] == '<' && end > 1 && named[keys[1:end]].Type != 0 {
			k, keys = named[keys[1:end]], keys[end+1:]
		} else {
			_, n := utf8.DecodeRuneInString(keys)
			k.Runes, keys = []rune(keys[:n]), keys[n:]
			if k.Runes[0] == ' ' {
				k.Type = tea.KeySpace
			}
		}
		next, _ := m.Update(k)
		m = next.(model)
	}
	return m
}

func vimSend(m model, k tea.KeyMsg) model {
	next, _ := m.Update(k)
	return next.(model)
}

// shown is the prompt with its cursor.
func shown(m model) string {
	rs := []rune(m.input.Value())
	at := min(m.input.Position(), len(rs))
	rows := append(append([]string{}, m.pasteHead...), string(rs[:at])+"|"+string(rs[at:]))
	return strings.Join(append(rows, m.pasteTail...), "\n")
}

func TestVimInThePrompt(t *testing.T) {
	for _, tc := range []struct{ keys, want string }{
		{"hello<esc>", "hell|o"},
		{"hello world<esc>bcwthere<esc>", "hello ther|e"},
		{"one<c-j>two<c-j>three<esc>kkdd", "|two\nthree"},
		{"one<c-j>two<esc>ggyyGp", "one\ntwo\n|one"},
		{"one<c-j>two<esc>kA!<esc>", "one|!\ntwo"},
		{"日本語<esc>x", "日|本"},
		{"foo<esc>i<left>x", "fx|oo"},
		{"foo bar<esc><home><del>w<bs>", "oo| bar"},
		{"foo<esc>0<space><right><left>rx", "f|xo"},
		{"foo bar<esc><c-w>u", "|foo bar"},        // ctrl+w works, and u takes it back
		{"foo<esc>dfd<left>x", "f|o"},             // an arrow is no character for f
		{"foo<esc>d<enter>", "fo|o"},              // enter ends a command and does not send
		{"a<esc>!?:<esc>", "|a"},                  // no shell mode
		{"hi /st<esc><esc>hhx", "hi |st"},         // nor a menu, in NORMAL mode
		{"x<esc>0Dihello<esc>0v<esc>x", "|ello"},  // esc leaves VISUAL
		{"one two<esc><c-s>", "|"},                // the stash works
		{"one two<esc>0<c-s><c-s>x", "|ne two"},   // and gives the cursor back
		{"a<c-j>b<esc>kJ", "a| b"},                //
		{"abc<esc>2<esc>x", "a|b"},                // esc drops a count
		{"@", "@|"},                               //
		{"foo<esc>/<esc>x", "f|o"},                // the search gives the draft back
		{"wrong<esc>dd!ls", "|"},                  // letters are commands
		{"wrong<esc>ddi!ls", "ls|"},               // and shell mode starts from INSERT
		{"tab<esc>0i<c-j><esc>kVjd", "|"},         //
		{"(a b)<esc>%ci(x<esc>", "(|x)"},          //
		{"one two three<esc>bb.dw", "one |three"}, // nothing to repeat yet
		{"x y z<esc>0dw..", "|"},                  //
		{"word<esc>yiwo<esc>p", "word\nwor|d"},
	} {
		m := vimModel(t, nil)
		m = vimType(t, m, tc.keys)
		if got := shown(m); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.keys, got, tc.want)
		}
	}
}

func TestVimMenusAndHistory(t *testing.T) {
	m := vimModel(t, nil)
	m.inputHistory = []string{"first", "second\nline"}

	// esc closes the open menu first, then leaves INSERT mode.
	m = vimType(t, m, "/st")
	if !m.menuOpen {
		t.Fatal("no menu in INSERT mode")
	}
	if m = vimType(t, m, "<esc>"); m.menuOpen || m.vim.mode != vimInsert {
		t.Fatalf("menu %v, mode %v", m.menuOpen, m.vim.mode)
	}
	if m = vimType(t, m, "<esc>"); m.vim.mode != vimNormal {
		t.Fatalf("mode %v", m.vim.mode)
	}
	if m = vimType(t, m, "ddi/sta<tab>"); !strings.HasPrefix(m.input.Value(), "/sta") || m.menuOpen {
		t.Fatalf("menu after esc, i, /: %q", shown(m))
	}
	m = vimType(t, m, "<esc>ddi@")
	if !m.mentionOpen {
		t.Fatal("no @ menu")
	}

	// j and k move first and then go through the history.
	m = vimType(t, m, "<esc>dda<bs>draft<esc>k")
	if got := shown(m); got != "second\nlin|e" {
		t.Fatalf("k: %q", got)
	}
	if m = vimType(t, m, "k"); shown(m) != "sec|ond\nline" {
		t.Fatalf("k moves up a line: %q", shown(m))
	}
	if m = vimType(t, m, "k"); shown(m) != "firs|t" {
		t.Fatalf("k at the top: %q", shown(m))
	}
	if m = vimType(t, m, "x<down><down>"); shown(m) != "draf|t" {
		t.Fatalf("back to the draft: %q", shown(m))
	}

	// / searches the history, and says how to reach the commands.
	m = vimType(t, m, "/")
	if m.histSearch == nil || !strings.Contains(m.View(), "for commands: esc, then i, then /") {
		t.Fatal("no history search")
	}
	if m = vimType(t, m, "fir<enter>x"); shown(m) != "fir|s" || m.histSearch != nil {
		t.Fatalf("found: %q", shown(m))
	}
	// ? shows the shortcuts, with a draft too.
	if m = vimType(t, m, "?"); !m.showHelp {
		t.Fatal("no help")
	}
	if m = vimType(t, m, "<esc>"); m.showHelp || m.vim.mode != vimNormal {
		t.Fatal("esc keeps the help")
	}
	// The external editor's text and a taken-back message leave the cursor
	// on a character.
	next, _ := m.Update(externalEditorMsg{text: "edited\ntext"})
	if m = next.(model); shown(m) != "edited\ntex|t" {
		t.Fatalf("after the editor: %q", shown(m))
	}
}

// In INSERT mode esc never interrupts; in NORMAL mode it does. A key bound
// to interrupt does at once.
func TestVimEscInterrupts(t *testing.T) {
	m := vimModel(t, nil)
	m.startTurn()
	m = vimType(t, m, "next<esc>")
	if m.interrupts != 0 && !m.running || m.vim.mode != vimNormal {
		t.Fatal("the first esc interrupted")
	}
	before := m.running
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	off := vimModel(t, func(o *Options) { o.EditorMode = "" })
	off.startTurn()
	_, offCmd := off.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if !before || (cmd == nil) != (offCmd == nil) {
		t.Fatalf("running %v; esc in NORMAL gives a command: %v, without vim: %v", before, cmd != nil, offCmd != nil)
	}
	m = vimType(t, vimModel(t, nil), "draft")
	m.keymap = map[string]string{"ctrl+q": "esc"}
	if m = vimType(t, m, "<c-q>"); m.vim.mode != vimInsert {
		t.Fatal("a key bound to interrupt changed the mode")
	}
}

func TestVimPastes(t *testing.T) {
	long := tea.KeyMsg{Type: tea.KeyRunes, Paste: true, Runes: []rune("1\n2\n3\n4\n5\n6")}
	m := vimSend(vimType(t, vimModel(t, nil), "see "), long)
	m = vimType(t, m, " ok<esc>")
	token := pasteToken(1, "1\n2\n3\n4\n5\n6")
	if got := shown(m); got != "see "+token+" o|k" {
		t.Fatalf("prompt %q", got)
	}
	m = vimType(t, m, "0wx")
	if got := shown(m); got != "see | ok" {
		t.Fatalf("x on the placeholder: %q", got)
	}
	m = vimType(t, m, "$p")
	if got := shown(m); got != "see  ok|"+token || m.expandPastes(m.composedInput()) != "see  ok1\n2\n3\n4\n5\n6" {
		t.Fatalf("p: %q", got)
	}
	// A paste in NORMAL mode is text, not commands.
	m = vimSend(vimType(t, vimModel(t, nil), "ab<esc>"), tea.KeyMsg{Type: tea.KeyRunes, Paste: true, Runes: []rune("dd")})
	if got := shown(m); got != "add|b" || m.vim.mode != vimNormal {
		t.Fatalf("pasted: %q", got)
	}
}

// Keys read in one burst are the keys one by one.
func TestVimBursts(t *testing.T) {
	burst := func(m model, s string) model { return vimSend(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}) }
	m := burst(vimModel(t, nil), "end of it")
	m = burst(vimType(t, m, "<esc>"), "0dwcwis")
	if got := shown(m); got != "is| it" || m.vim.mode != vimInsert {
		t.Fatalf("%q in %v", got, m.vim.mode)
	}
	if m = vimType(t, m, "<esc>w."); shown(m) != "is i|s" {
		t.Fatalf("dot: %q", shown(m))
	}
	m = burst(vimModel(t, func(o *Options) { o.VimRemaps = map[string]string{"jj": "<Esc>"} }), "abjj")
	if got := shown(m); got != "a|b" || m.vim.mode != vimNormal {
		t.Fatalf("jj: %q in %v", got, m.vim.mode)
	}
	if m = vimType(t, m, "Ajk"); shown(m) != "abjk|" {
		t.Fatalf("jk: %q", shown(m))
	}
}

func TestVimFooterAndSelection(t *testing.T) {
	m := vimModel(t, nil)
	m.plain = false
	footer := func(m model) string { return stripANSI(m.View()) }
	if v := footer(m); !strings.Contains(v, "-- INSERT --") {
		t.Fatalf("no indicator:\n%s", v)
	}
	m = vimType(t, m, "one<c-j>two<c-j><c-j>four<esc>")
	if v := footer(m); strings.Contains(v, "-- ") {
		t.Fatalf("NORMAL shows one:\n%s", v)
	}
	m = vimType(t, m, "ggv")
	if v := footer(m); !strings.Contains(v, "-- VISUAL --") {
		t.Fatalf("no VISUAL:\n%s", v)
	}
	m = vimType(t, m, "Vjj")
	v := footer(m)
	if !strings.Contains(v, "-- VISUAL LINE --") {
		t.Fatalf("no VISUAL LINE:\n%s", v)
	}
	for _, line := range []string{"❯ one", "  two", "  four"} {
		if !strings.Contains(v, line) {
			t.Fatalf("no %q in\n%s", line, v)
		}
	}
	// A long line wraps with the selection as without it.
	m = vimType(t, vimModel(t, nil), strings.Repeat("words and more ", 20)+"<esc>")
	rows := func(m model) string {
		var out []string
		for _, l := range strings.Split(stripANSI(m.View()), "\n") {
			if strings.Contains(l, "words") {
				out = append(out, strings.TrimRight(l, " "))
			}
		}
		return strings.Join(out, "\n")
	}
	plain := rows(m)
	if got := rows(vimType(t, m, "vgg")); got != plain || strings.Count(plain, "\n") < 2 {
		t.Fatalf("selected:\n%s\nplain:\n%s", got, plain)
	}
	m = vimModel(t, func(o *Options) { o.StatusLine.HideVimModeIndicator = true })
	if strings.Contains(footer(m), "INSERT") {
		t.Fatal("hideVimModeIndicator has no effect")
	}
}

// Switching keeps the draft, and /config is where.
func TestVimSwitch(t *testing.T) {
	saved := ""
	old := saveEditorMode
	saveEditorMode = func(mode string) error { saved = mode; return nil }
	t.Cleanup(func() { saveEditorMode = old })
	m := vimType(t, vimModel(t, func(o *Options) { o.EditorMode = "normal" }), "one<c-j>two<left>")
	m.openInfo("Config")
	if v := stripANSI(m.View()); !strings.Contains(v, "Editor mode:") || !strings.Contains(v, "enter to change Editor mode") {
		t.Fatalf("no Editor mode in\n%s", v)
	}
	m = vimType(t, m, "<enter><esc>")
	if saved != "vim" || m.vim == nil || m.vim.mode != vimInsert || shown(m) != "one\ntw|o" {
		t.Fatalf("saved %q, prompt %q", saved, shown(m))
	}
	m = vimType(t, m, "<esc>kx")
	m.openInfo("Config")
	m = vimType(t, m, "<enter><esc>")
	if saved != "normal" || m.vim != nil || !strings.HasSuffix(shown(m), "\ntwo") {
		t.Fatalf("saved %q, prompt %q", saved, shown(m))
	}
	saveEditorMode = func(string) error { return errors.New("read-only") }
	if m.toggleEditorMode(); m.vim == nil || !strings.Contains(m.toast, "read-only") {
		t.Fatalf("toast %q", m.toast)
	}
}

// A sent prompt is not what u brings back.
func TestVimForgetsWhatWasSent(t *testing.T) {
	m := vimType(t, vimModel(t, nil), "/status<esc><esc>x")
	m = vimType(t, m, "as<esc><esc><enter>")
	if m.info == nil {
		t.Fatalf("not run: %q", shown(m))
	}
	if m = vimType(t, m, "<esc>uu"); shown(m) != "|" || m.vim.mode != vimNormal {
		t.Fatalf("u gives %q in %v", shown(m), m.vim.mode)
	}
}

func TestVimStatusLine(t *testing.T) {
	out := filepath.Join(t.TempDir(), "in.json")
	m := vimModel(t, func(o *Options) { o.StatusLine.Command = "cat > '" + filepath.ToSlash(out) + "'" })
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = next.(model)
	if m.refreshStatusLine()(); cmd == nil {
		t.Fatal("a new mode does not refresh the status line")
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	var in struct{ Vim struct{ Mode string } }
	if json.Unmarshal(data, &in) != nil || in.Vim.Mode != "NORMAL" {
		t.Fatalf("status line input %s", data)
	}
}

// The free-text row of a question: esc goes to NORMAL mode first.
func TestVimQuestionOther(t *testing.T) {
	ask := func() model {
		m := vimModel(t, nil)
		m.openQuestions(&core.Event{TaskID: "tsk", Data: map[string]any{"approval_id": "apr_1", "questions": []map[string]any{
			{"question": "Which?", "header": "H", "options": []map[string]any{{"label": "A"}, {"label": "B"}}}}}})
		if m.question == nil {
			t.Fatal("no question")
		}
		m.settleQuestion()
		m.question.pauseEnds = time.Time{} // the 0.7 s in which only esc counts are over (card #276)
		return vimType(t, m, "<down><down>")
	}
	m := vimType(t, ask(), "good idea<esc>")
	if m.question == nil || m.question.vim.mode != vimNormal {
		t.Fatal("the first esc cancelled")
	}
	m = vimType(t, m, "bcwone<esc>0x")
	if got := m.question.other[0]; got != "ood one" {
		t.Fatalf("answer %q", got)
	}
	if v := stripANSI(m.View()); !strings.Contains(v, "█ood one") || !strings.Contains(v, "esc to cancel") {
		t.Fatalf("drawn:\n%s", v)
	}
	if m = vimType(t, m, "d<esc>"); m.question == nil {
		t.Fatal("esc on a half command cancelled")
	}
	if m = vimType(t, m, "<up><down>"); m.question == nil || m.question.cursor[0] != 2 {
		t.Fatal("the arrows do not move between rows")
	}
	if m = vimType(t, m, "!"); m.question.other[0] != "ood one!" {
		t.Fatalf("not in INSERT mode after coming back: %q", m.question.other[0])
	}
	if m = vimType(t, m, "<esc><esc>"); m.question != nil {
		t.Fatal("esc in NORMAL mode does not cancel")
	}
}
