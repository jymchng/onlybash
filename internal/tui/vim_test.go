package tui

import (
	"fmt"
	"math/rand"
	"runtime/debug"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// vimPlay runs keys on a text whose cursor is at "|", in NORMAL mode, and
// returns the text with its cursor. <esc> leaves INSERT or VISUAL mode; what
// is typed in INSERT mode is inserted.
func vimPlay(t *testing.T, v *vimEditor, keys string) string {
	t.Helper()
	for keys != "" {
		if rest, ok := strings.CutPrefix(keys, "<esc>"); ok {
			if v.mode == vimInsert {
				v.leaveInsert()
			} else {
				v.pend, v.mode = nil, vimNormal
				v.clamp()
			}
			keys = rest
			continue
		}
		r, n := utf8.DecodeRuneInString(keys)
		keys = keys[n:]
		if v.mode == vimInsert {
			v.insertText(string(r))
		} else {
			v.key(string(r))
		}
		if v.cur < 0 || v.cur > len(v.cells) {
			t.Fatalf("cursor %d of %d", v.cur, len(v.cells))
		}
	}
	return strings.Join(v.cells[:v.cur], "") + "|" + strings.Join(v.cells[v.cur:], "")
}

func vimAt(text string) *vimEditor {
	pastes := map[int]string{1: "long"}
	v := newVimEditor(func(s string) []string { return vimCells(s, pastes) })
	i := strings.Index(text, "|")
	v.load(text[:i]+text[i+1:], utf8.RuneCountInString(text[:i]))
	v.mode = vimNormal
	return v
}

const paste1 = "[Pasted text #1 +4 lines]"

// The expectations are Vim's own behaviour for the keys Claude Code
// documents, and the fixes its changelog names.
func TestVimCommands(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ keys, text, want string }{
		// Motions.
		{"l", "|abc", "a|bc"},
		{"9l", "|abc\nd", "ab|c\nd"},
		{"2h", "ab|c", "|abc"},
		{"w", "|foo.bar baz", "foo|.bar baz"},
		{"3w", "|foo.bar baz", "foo.bar |baz"},
		{"W", "|foo.bar baz", "foo.bar |baz"},
		{"w", "|foo\n\nbar", "foo\n|\nbar"},
		{"ww", "|foo\n\nbar", "foo\n\n|bar"},
		{"w", "|foo", "fo|o"},
		{"b", "foo.bar |baz", "foo.|bar baz"},
		{"B", "foo.bar |baz", "|foo.bar baz"},
		{"b", "foo\n\n|bar", "foo\n|\nbar"},
		{"e", "|foo bar", "fo|o bar"},
		{"2e", "|foo bar", "foo ba|r"},
		{"e", "fo|o\n\nbar", "foo\n\nba|r"},
		{"0", "  fo|o", "|  foo"},
		{"^", "  fo|o", "  |foo"},
		{"$", "f|oo\nbar", "fo|o\nbar"},
		{"2$", "f|oo\nbar", "foo\nba|r"},
		{"gg", "foo\nba|r", "|foo\nbar"},
		{"G", "f|oo\nbar\n  baz", "foo\nbar\n|  baz"},
		{"2G", "f|oo\nbar\nbaz", "foo\n|bar\nbaz"},
		{"1G", "foo\nba|r", "|foo\nbar"},
		{"jj", "abc|d\nx\nabcd", "abcd\nx\nabc|d"},
		{"$jj", "a|b\nx\nabcd", "ab\nx\nabc|d"},
		{"j", "日本|語\nabcdef", "日本語\nabcd|ef"},
		{"fb", "|abcb", "a|bcb"},
		{"2fb", "|abcb", "abc|b"},
		{"fz", "|abcb\nz", "|abcb\nz"},
		{"tc;", "|abcbc", "abc|bc"},
		{"Fa", "abca|b", "abc|ab"},
		{"Ta", "abcab|c", "abca|bc"},
		{"fb;,", "|abcbab", "a|bcbab"},
		{"%", "|f(a[1])", "f(a[1]|)"},
		{"%", "f(a[1]|)", "f|(a[1])"},
		// Delete, change, yank and paste.
		{"x", "a|bc", "a|c"},
		{"5x", "a|bc\nd", "|a\nd"},
		{"dd", "a\n  |b\nc", "a\n|c"},
		{"dd", "a\n|b", "|a"},
		{"2dd", "|a\nb\nc", "|c"},
		{"2dd", "a\n|b", "a\n|b"},
		{"dd", "|a", "|"},
		{"D", "ab|cd\ne", "a|b\ne"},
		{"dw", "|foo bar", "|bar"},
		{"dw", "foo |bar\nbaz", "foo| \nbaz"},
		{"dw", "|foo\n  bar", "|\n  bar"},
		{"d2w", "|a b c", "|c"},
		{"2dw", "|a b c", "|c"},
		{"dW", "|foo.bar baz", "|baz"},
		{"de", "|foo bar", "| bar"},
		{"db", "foo |bar", "|bar"},
		{"db", "foo bar\n|baz", "foo| \nbaz"},
		{"df.", "|foo.bar", "|bar"},
		{"dt.", "|foo.bar", "|.bar"},
		{"dFo", "foo|.bar", "fo|.bar"},
		{"d0", "foo|bar", "|bar"},
		{"d$", "f|oo\nx", "|f\nx"},
		{"dj", "a\n|b\nc\nd", "a\n|d"},
		{"dj", "a\n|b", "a\n|b"},
		{"dk", "a\n|b\nc", "|c"},
		{"dgg", "a\nb\n|c\nd", "|d"},
		{"dG", "a\n|b\nc", "|a"},
		{"d%", "f|(a) b", "f| b"},
		{"dl", "ab|c", "a|b"},
		{"cwnew<esc>", "|foo bar", "ne|w bar"},
		{"cwx<esc>", "|a bc", "|x bc"},
		{"c2wx<esc>", "|a b c", "|x c"},
		{"cwx<esc>", "a| b", "a|xb"},
		{"ccx<esc>", "a\n|b\nc", "a\n|x\nc"},
		{"Sx<esc>", "a\n|b\nc", "a\n|x\nc"},
		{"Cx<esc>", "ab|cd", "ab|x"},
		{"cbx<esc>", "foo |bar", "|xbar"},
		{"cjx<esc>", "|a\nb\nc", "|x\nc"},
		{"sx<esc>", "a|bc", "a|xc"},
		{"3sx<esc>", "|abcd", "|xd"},
		{"yyp", "|a\nb", "a\n|a\nb"},
		{"yyP", "a\n|b", "a\n|b\nb"},
		{"Y2p", "  |a", "  a\n  |a\n  a"},
		{"yy", "ab|c", "ab|c"},
		{"ywP", "|foo bar", "foo| foo bar"},
		{"yw$p", "|foo bar", "foo barfoo| "},
		{"ybp", "foo |bar", "ffoo| oo bar"},
		{"xp", "|ab", "b|a"},
		{"p", "a|b", "a|b"},
		{"ddp", "|a\nb", "b\n|a"},
		// Text objects.
		{"diw", "foo b|ar baz", "foo | baz"},
		{"daw", "foo b|ar baz", "foo |baz"},
		{"daw", "foo b|ar", "fo|o"},
		{"daw", "f|oo.bar", "|.bar"},
		{"daw", "x\nfoo\ny b|ar", "x\nfoo\n|y"},
		{"diw", "a|  b", "a|b"},
		{"diW", "a f|oo.bar b", "a | b"},
		{"d2aw", "|a b c", "|c"},
		{"ciwx<esc>", "|", "|x"},
		{`ci"x<esc>`, `say "h|i" now`, `say "|x" now`},
		{`ci"x<esc>`, `|say "hi" now`, `say "|x" now`},
		{`ci"x<esc>`, `"a \" |b"`, `"|x"`},
		{`da"`, `say "h|i" now`, `say |now`},
		{"di'", "'|a' 'b'", "'|' 'b'"},
		{"di(", "f(a, (b), |c)", "f(|)"},
		{"da(", "f(a|)", "|f"},
		{"d2i(", "f(a, (|b))", "f(|)"},
		{"ci)x<esc>", "f(|)", "f(|x)"},
		{"di[", "[|1]", "[|]"},
		{"di{", "{\n  |a\n  b\n}", "{\n|}"},
		{"yi(P", "(|ab)", "(a|bab)"},
		{"di(", "|none", "|none"},
		// Lines, case, replace.
		{">>", "|a\n\nb", "  |a\n\nb"},
		{"3>>", "|a\n\nb", "  |a\n\n  b"},
		{"<<", "    |a", "  |a"},
		{"<<", "\t|a", "|a"},
		{">j", "|a\nb", "  |a\n  b"},
		{"J", "|a\n  b\nc", "a| b\nc"},
		{"3J", "|a\nb\nc", "a b| c"},
		{"J", "|f(a\n)", "f(a|)"},
		{"J", "|a \nb", "a |b"},
		{"J", "a\n|b", "a\n|b"},
		{"rx", "a|bc", "a|xc"},
		{"2rx", "|abc", "x|xc"},
		{"5rx", "|abc", "|abc"},
		{"3~", "|aBc\nd", "Ab|C\nd"},
		// INSERT.
		{"ix<esc>", "a|b", "a|xb"},
		{"ax<esc>", "a|b", "ab|x"},
		{"Ix<esc>", "  a|b", "  |xab"},
		{"Ax<esc>", "|ab\nc", "ab|x\nc"},
		{"ox<esc>", "|a\nb", "a\n|x\nb"},
		{"Ox<esc>", "a\n|b", "a\n|x\nb"},
		{"3ix<esc>", "|a", "xx|xa"},
		{"2ox<esc>", "|a", "a\nx\n|x"},
		// Undo and dot.
		{"xxu", "|abc", "|bc"},
		{"xx2u", "|abc", "|abc"},
		{"ixy<esc>u", "|a", "|a"},
		{"cwx<esc>u", "|foo bar", "|foo bar"},
		{"dduuu", "|a\nb", "|a\nb"},
		{"x.", "|abcd", "|cd"},
		{"x3.", "|abcdef", "|ef"},
		{"dw.", "|a b c", "|c"},
		{"cwx<esc>w.", "|foo bar", "x |x"},
		{"cw<esc>w.", "|foo bar baz", "|  baz"},
		{"Ax<esc>j.", "|a\nb", "ax\nb|x"},
		{"ox<esc>.", "|a", "a\nx\n|x"},
		{"dw.u", "|a b c", "|b c"},
		{"xp.", "|ab", "ba|a"},
		{"dfb;.", "|abcbdb", "|c"},
		// VISUAL.
		{"vld", "a|bcd", "a|d"},
		{"vd", "a|b", "|a"},
		{"vhhx", "abc|d", "|a"},
		{"vey$p", "|foo bar", "foo barfo|o"},
		{"vecx<esc>", "|foo bar", "|x bar"},
		{"Vjd", "|a\nb\n  c", "  |c"},
		{"Vcx<esc>", "a\n|b\nc", "a\n|x\nc"},
		{"Vyp", "|a\nb", "a\n|a\nb"},
		{"Vy", "ab|c", "ab|c"},
		{"yiwwviwp", "|foo bar", "foo fo|o"},
		{"yiwwviwpp", "|foo bar", "foo fooba|r"},
		{"yyjVp", "  |a\nb", "  a\n  |a"},
		{"ver-", "|foo bar", "|--- bar"},
		{"ve~", "|foo bar", "|FOO bar"},
		{"veU", "|foo bar", "|FOO bar"},
		{"veu", "|FOO bar", "|foo bar"},
		{"Vj>", "|a\nb", "  |a\n  b"},
		{"Vj<", "  |a\n  b", "|a\nb"},
		{"VjjJ", "|a\nb\nc", "a b| c"},
		{"vlohd", "a|bcd", "|d"},
		{"viwd", "foo b|ar", "foo| "},
		{"viwiwiwd", "|foo bar", "|"},
		{"viwiwd", "|foo", "|"},
		{`vi"d`, `"a|b"`, `"|"`},
		{"vVd", "a|b\nc", "|c"},
		{"vv", "a|b", "a|b"},
		{"vld.", "|abcdef", "|ef"},
		{"Vd.", "|a\nb\nc", "|c"},
		{"v$y$p", "|ab\nc", "aba|b\nc"},
		// Wide characters, accents, scripts, and pasted texts as one.
		{"x", "|日本", "|本"},
		{"l", "|👩‍👩‍👧x", "👩‍👩‍👧|x"},
		{"x", "a|e\u0301b", "a|b"},
		{"~", "|e\u0301a", "E\u0301|a"},
		{"rx", "|👩‍👩‍👧a", "|xa"},
		{"dw", "|foo日本", "|日本"},
		{"dw", "|漢字かな", "|かな"},
		{"ax<esc>", "|👍🏽", "👍🏽|x"},
		{"x", "a|" + paste1 + "b", "a|b"},
		{"l", "|" + paste1 + "b", paste1 + "|b"},
		{"dw", "|" + paste1 + "b", "|b"},
		{"df]", "|" + paste1 + "]b", "|b"},
		{"xp", "|" + paste1 + "b", "b|" + paste1},
		{"rx", "|" + paste1, "|" + paste1},
		{"~", "|" + paste1 + "b", paste1 + "|b"},
		{"VU", "|a" + paste1, "|A" + paste1},
		// What is no command does nothing.
		{"dqx", "|abc", "|bc"},
		{"gzx", "|abc", "|bc"},
		{"zZqx", "|abc", "|bc"},
	} {
		v := vimAt(tc.text)
		if got := vimPlay(t, v, tc.keys); got != tc.want {
			t.Errorf("%q on %q: got %q, want %q", tc.keys, tc.text, got, tc.want)
		}
		if v.mode != vimNormal {
			t.Errorf("%q on %q ends in %v", tc.keys, tc.text, v.mode)
		}
	}
}

// Random keys on random texts: no panic and no endless loop, a cursor on a
// character, and undo leads back to the start.
func TestVimRandomKeys(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewSource(213))
	texts := []string{"a", "b", "foo", " ", " ", "  ", "\n", "\n", "\t", "(", ")", "[", "}", `"`, "'", "\\", "日本", "かな", "e\u0301", "👩‍👩‍👧", ".", paste1, "[Pasted text #7]"}
	keys := append(strings.Split("hjklwWeEbB0$^G;,%xDCsSYpPJu.~iIaAoOvVrfFtTgdcyqn<>(\"'{23", ""), "gg", "dd", "yy", "iw", "a(", "日", "<esc>", "<esc>", "<esc>", "<esc>")
	pick := func(from []string, n int) string {
		var b strings.Builder
		for ; n > 0; n-- {
			b.WriteString(from[rng.Intn(len(from))])
		}
		return b.String()
	}
	start, play := "", ""
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("%q on %q: %v\n%s", play, start, r, debug.Stack())
		}
	}()
	for i := 0; i < 20000; i++ {
		start, play = pick(texts, rng.Intn(12)), pick(keys, 1+rng.Intn(15))
		hung := fmt.Sprintf("%q on %q does not end", play, start)
		done := time.AfterFunc(20*time.Second, func() { panic(hung) })
		v := vimAt("|" + start)
		v.cur = rng.Intn(len(v.cells) + 1)
		v.clamp()
		vimPlay(t, v, play+"<esc><esc>")
		if v.cur > v.lineStart(v.cur) && v.cur == v.lineEnd(v.cur) {
			t.Fatalf("%q on %q: the cursor is after the line in %q", play, start, v.text())
		}
		for len(v.undo) > 0 {
			v.key("u")
		}
		if v.text() != start {
			t.Fatalf("%q on %q: undo gives %q", play, start, v.text())
		}
		done.Stop()
	}
}

func TestVimRemap(t *testing.T) {
	t.Parallel()
	r := newVimRemap(map[string]string{"jj": "<Esc>", "jk": "x", "abc": "<Esc>", "é日": "<Esc>"})
	if len(r.seqs) != 2 {
		t.Fatalf("sequences %v", r.seqs)
	}
	at := time.Unix(100, 0)
	for i, step := range []struct {
		key  string
		wait time.Duration
		want bool
	}{{"j", 0, false}, {"j", time.Second, true}, {"j", 0, false}, {"j", 1100 * time.Millisecond, false}, {"j", 0, true},
		{"j", 0, false}, {"x", 0, false}, {"j", 0, false}, {"é", 0, false}, {"日", 0, true}} {
		at = at.Add(step.wait)
		if got := r.see(step.key, at); got != step.want {
			t.Fatalf("step %d (%s): %v", i, step.key, got)
		}
	}
}
