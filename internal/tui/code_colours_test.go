package tui

import (
	"math/rand"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/jymchng/onlybash/internal/config"
)

func withColours(t *testing.T) {
	t.Helper()
	was := lipgloss.ColorProfile()
	t.Cleanup(func() { lipgloss.SetColorProfile(was) })
	lipgloss.SetColorProfile(termenv.ANSI256)
}

// marked writes the colours of the dark theme as ‹letter:text›: keyword,
// string, number, comment, and + and - for added and removed.
func marked(s string) string {
	for code, letter := range map[string]string{"75": "k", "214": "s", "37": "n", "245": "c", "42": "+", "203": "-"} {
		s = strings.ReplaceAll(s, "\x1b[38;5;"+code+"m", "‹"+letter+":")
	}
	return strings.ReplaceAll(strings.ReplaceAll(s, "\x1b[1m", "‹b:"), "\x1b[0m", "›")
}

// codeBlock draws code in a block of a language.
func codeBlock(lang, code string, width int, open bool) []string {
	var a mdLayout
	return a.appendTo(nil, "```"+lang+"\n"+code, width, "● ", themedStyles(), false, open)
}

func TestCodeColours(t *testing.T) {
	withColours(t)
	for _, c := range []struct{ lang, code, want string }{
		{"go", "func f(s string) int { // it's 1\n\treturn 0x1F + 'a' + funcs\n}", "‹k:func› f(s string) int { ‹c:// it's 1›\n    ‹k:return› ‹n:0x1F› + ‹s:'a'› + funcs\n}"},
		{"go", "s := `a \"b\nreturn\\` + \"x\\\"1\" /* if\nif */ if", "s := ‹s:`a \"b›\n‹s:return\\`› + ‹s:\"x\\\"1\"› ‹c:/* if›\n‹c:if */› ‹k:if›"},
		{"Python", "def f(): # don't\n  \"\"\"a \"b\"\n  if\"\"\"; return f'x' + 1.5", "‹k:def› f(): ‹c:# don't›\n  ‹s:\"\"\"a \"b\"›\n‹s:  if\"\"\"›; ‹k:return› f‹s:'x'› + ‹n:1.5›"},
		{"js", "const a = `x${1}\n'` // c\nlet b = 'it", "‹k:const› a = ‹s:`x${1}›\n‹s:'`› ‹c:// c›\n‹k:let› b = ‹s:'it›"},
		{"typescript", "interface A { b: null }", "‹k:interface› A { b: ‹k:null› }"},
		{"json", `{"a": [1, -2.5e3, true, "b\"c"]}`, `{‹s:"a"›: [‹n:1›, -‹n:2.5e3›, ‹k:true›, ‹s:"b\"c"›]}`},
		{"yaml", "# c\na-b: don't # x\n- c: 'd' #\nurl: http://x#y", "‹c:# c›\n‹k:a-b›: don't ‹c:# x›\n- ‹k:c›: ‹s:'d'› ‹c:#›\n‹k:url›: http://x#y"},
		{"sh", "if [ $# = 1 ]; then echo 'a\\' \"b\nfi\"; fi # x", "‹k:if› [ $# = ‹n:1› ]; ‹k:then› echo ‹s:'a\\'› ‹s:\"b›\n‹s:fi\"›; ‹k:fi› ‹c:# x›"},
		{"rust", "fn f<'a>(x: &'a T) -> char { 'x' } // y", "‹k:fn› f<'a>(x: &'a T) -> char { ‹s:'x'› } ‹c:// y›"},
		{"c++", "#include \"a.h\"\nstatic int x = 10u; /* c */ return;", "#include ‹s:\"a.h\"›\n‹k:static› ‹k:int› x = ‹n:10u›; ‹c:/* c */› ‹k:return›;"},
		{"sql", "SELECT 'it''s' from t -- where", "‹k:SELECT› ‹s:'it''s'› ‹k:from› t ‹c:-- where›"},
		{"html", "<!-- a\nb --><div class=\"x\">it's 5 < 6</div>", "‹c:<!-- a›\n‹c:b -->›<‹k:div› class=‹s:\"x\"›>it's 5 < 6</‹k:div›>"},
		{"css", ".a { color: #fff; margin: 10px } /* x */", ".a { ‹k:color›: #fff; ‹k:margin›: ‹n:10px› } ‹c:/* x */›"},
		{"diff", "@@ -1 +1 @@\n-if \"a\"\n+if 1\n same", "‹c:@@ -1 +1 @@›\n‹-:-if \"a\"›\n‹+:+if 1›\n same"},
		{"", "if 1 // x", "if 1 // x"},
		{"klingon", "if 1 // x", "if 1 // x"},
	} {
		got := marked(strings.Join(codeBlock(c.lang, c.code+"\n```", 80, false), "\n"))
		got = strings.TrimPrefix(strings.ReplaceAll(got, "\n    ", "\n"), "●   ")
		if got != c.want {
			t.Errorf("%s: got\n%s\nwant\n%s", c.lang, got, c.want)
		}
	}
	// The language is the first word; what follows is for others.
	for _, info := range []string{" go", "go title=x", "go,ignore", "{.go}", "GO"} {
		if got := codeBlock(info, "if", 80, false); !strings.Contains(got[0], "\x1b[") {
			t.Errorf("%q: %q", info, got)
		}
	}
}

var codeSoup = []string{"'", "\"", "`", "\"\"\"", "'''", "/", "//", "/*", "*/", "*", "#", " # ", "--", "-", "<!--", "-->", "<", "</", ">", "\\", "\\\"", "\n", "\n", " ", "\t", "if", "func", "return ", "key: ", "a-b.c:", ":", "1", "0x1f", "1.5", ".", "é", "苹果", "🍎", "#️⃣", "1️⃣", "\u0301", "\x1b[1m", "\x07", "'a", "'a'", "x_y", "SELECT", "=", "{}", "@@", "+", strings.Repeat("w", 30), strings.Repeat("9", 20), strings.Repeat("é", 300), strings.Repeat("ab ", 250)}

// codeSeeds is how many random texts a test draws.
const codeSeeds = 150

var codeNames = []string{"go", "python", "js", "json", "yaml", "sh", "rust", "c", "sql", "html", "css", "diff"}

func soup(r *rand.Rand, n int) string {
	var b strings.Builder
	for range 1 + r.Intn(n) {
		b.WriteString(codeSoup[r.Intn(len(codeSoup))])
	}
	return b.String()
}

// TestCodeKeepsItsCharacters: colours change nothing else, not even where a
// row ends, and no row ends with a colour on.
func TestCodeKeepsItsCharacters(t *testing.T) {
	withColours(t)
	coloured := false
	for seed := range int64(codeSeeds) {
		r := rand.New(rand.NewSource(seed))
		text, width := soup(r, 40), 5+r.Intn(60)
		text = strings.ReplaceAll(text, "```", "")
		got := strings.Join(codeBlock(codeNames[r.Intn(len(codeNames))], text, width, false), "\n")
		coloured = coloured || strings.Contains(got, "\x1b[")
		if want := strings.Join(codeBlock("", text, width, false), "\n"); ansi.Strip(got) != want {
			t.Fatalf("seed %d, width %d, %q: got\n%s\nwant\n%s", seed, width, text, ansi.Strip(got), want)
		}
		for _, l := range strings.Split(got, "\n") {
			if i := strings.LastIndex(l, "\x1b["); i >= 0 && !strings.HasPrefix(l[i:], "\x1b[0m") {
				t.Fatalf("seed %d: a colour stays on in %q", seed, l)
			}
		}
	}
	if !coloured {
		t.Error("nothing was coloured")
	}
}

// TestCodeStreams: after each piece the colours are those of the text drawn
// at once, and a finished line is not drawn again.
func TestCodeStreams(t *testing.T) {
	withColours(t)
	coloured := false
	for seed := range int64(codeSeeds) {
		r := rand.New(rand.NewSource(seed))
		lang := codeNames[r.Intn(len(codeNames))]
		text, width := "```"+lang+"\n"+soup(r, 30), 5+r.Intn(60)
		var a mdLayout
		st := themedStyles()
		for n, size := 0, 1+r.Intn(9); n < len(text); {
			n = min(len(text), n+1+r.Intn(size))
			for n < len(text) && text[n]&0xC0 == 0x80 {
				n++
			}
			kept := append([]string(nil), a.lines...)
			got := strings.Join(a.appendTo(nil, text[:n], width, "● ", st, false, true), "\n")
			var whole mdLayout
			if want := strings.Join(whole.appendTo(nil, text[:n], width, "● ", st, false, true), "\n"); got != want {
				t.Fatalf("seed %d, width %d, after %q: got\n%q\nwant\n%q", seed, width, text[:n], got, want)
			}
			coloured = coloured || strings.Contains(got, "\x1b[")
			for i := range min(len(kept), len(a.lines)) {
				if a.lines[i] != kept[i] && a.table == nil && !strings.ContainsAny(text, "|") {
					t.Fatalf("seed %d: finished line %d changed from %q to %q", seed, i, kept[i], a.lines[i])
				}
			}
		}
	}
	if !coloured {
		t.Error("nothing was coloured")
	}
}

// TestCodeStaysPlain: with the setting, without colours and for a screen reader.
func TestCodeStaysPlain(t *testing.T) {
	withColours(t)
	text := "```go\nif 1\n```"
	off := true
	o := styledOpts()
	o.Screen = &config.Settings{SyntaxHighlightingDisabled: &off}
	defer newModel(styledOpts())
	for range 2 {
		m := newModel(o)
		m.styles = newStyles(false)
		if got := layoutText(RenderAssistant(&o, text, flowWidth), 80); strings.Contains(got, "\x1b[38;5;75m") {
			t.Errorf("the setting: %q", got)
		}
		if got := m.diffLine(&diffFile{path: "a.go", lines: []string{"+if 1"}}, 0); marked(got) != "‹+:+if 1›" {
			t.Errorf("the setting, /diff: %q", got)
		}
	}
	on := styledOpts()
	newModel(on)
	if got := layoutText(RenderAssistant(&on, text, flowWidth), 80); !strings.Contains(got, "\x1b[38;5;75m") {
		t.Errorf("without the setting: %q", got)
	}
	p := plainOpts()
	m := newModel(p)
	f := parsePatch("diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -1 +1 @@\n-if 1\n+if \"2\"\n")[0]
	f.scan()
	for i := range f.lines {
		if got := m.diffLine(&f, i); got != f.lines[i] {
			t.Errorf("without colours: %q", got)
		}
	}
}

// TestDiffColours: the sign and what is not coloured keep the colour of the
// change, a comment or string goes on over lines, on each side by itself, and
// a hunk starts anew.
func TestDiffColours(t *testing.T) {
	withColours(t)
	m := newModel(styledOpts())
	m.styles = newStyles(false)
	f := parsePatch("diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -1,4 +1,4 @@ func x\n a := `x\n-if 1`\n+if\n if`\n@@ -9 +9 @@\n-if x // y\n+\tif x\x1b[2J \"z\"\n\\ No newline at end of file\n")[0]
	f.scan()
	var got []string
	for i := range f.lines {
		got = append(got, marked(m.diffLine(&f, i)))
	}
	want := []string{
		"‹c:@@ -1,4 +1,4 @@ func x›",
		" a := ‹s:`x›",
		"‹b:‹-:-›‹s:if 1`›",
		"‹b:‹+:+›‹s:if›",
		" ‹s:if`›",
		"‹c:@@ -9 +9 @@›",
		"‹b:‹-:-›‹k:if›‹-: x ›‹c:// y›",
		"‹b:‹+:+›‹+:    ›‹k:if›‹+: x\\u001b[›‹n:2J›‹+: ›‹s:\"z\"›",
		"‹c:\\ No newline at end of file›",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// A file of no known language is as before.
	f.path = "notes.txt"
	f.scan()
	if got := marked(m.diffLine(&f, 2)); got != "‹-:-if 1`›" {
		t.Errorf("unknown: %q", got)
	}
}
