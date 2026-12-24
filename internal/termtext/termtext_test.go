package termtext

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func TestPrintable(t *testing.T) {
	for in, want := range map[string]string{
		"echo ok\r\x1b[2K; rm \u202ex\u200b": `echo ok\u000d\u001b[2K; rm \u202ex\u200b`,
		"a\nb\tc":                            `a\nb\tc`,
		"a\x07\x08\x7f\u009b\u009d":          `a\u0007\u0008\u007f\u009b\u009d`,
		"r\u200dm \u200c":                    `r\u200dm \u200c`, // no joiner hides in a command
		"bad\x9b\xff":                        "bad\uFFFD\uFFFD",
	} {
		if got := Printable(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	for _, name := range []string{
		"проект", "プロジェクト\u3000一", "مشروع", "e\u0301te\u0301", "हिन्दी", "می\u200cخواهم",
		"👩\u200d💻 app", "❤\ufe0f", "🇳🇴", "a b", "",
	} {
		if got := Printable(name); got != name {
			t.Errorf("%q became %q", name, got)
		}
		if got := Filter(name); got != name {
			t.Errorf("Filter: %q became %q", name, got)
		}
	}
}

func TestFilter(t *testing.T) {
	for in, want := range map[string]string{
		"plain\n\ttext":                    "plain\n\ttext",
		"\x1b[1;38:5:205mred\x1b[0m\x1b[m": "\x1b[1;38:5:205mred\x1b[0m\x1b[m",
		"a\x1b[2Kb\x1b[10;1Hc\x1b[?1049hd": "abcd",
		"a\x1b[>4;1mb":                     "ab", // a key mode, not a colour
		"a\x1b]52;c;eA==\ab":               "ab",
		"a\x1b]0;t\x1b\\b\x1b]8;;u\u009cc": "abc",
		"a\x1bPq\x1b\\b\x1b_x\x1b\\c":      "abc",
		"a\x1b]0;never ends\nnext line":    "a0;never ends\nnext line",
		"a\u009b2Kb\u009d52;c;x\u009cc":    "a2Kb52;c;xc",
		"a\x9bb":                           "a\uFFFDb",
		"50%\r100%\b\a\x00\x7f":            "50%100%",
		"a\u202eb\u2066c\u2069\u2028d":     "abcd",
		"a\x1bcb\x1b(0c\x1b":               "abc",
		"a\x1b[31":                         "a",
		"a\x1b[3\x1b[31mb":                 "a\x1b[31mb",
		"\x1b[31mred\x1b]0;x\a\x1b[0m":     "\x1b[31mred\x1b[0m",
	} {
		if got := Filter(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func FuzzFilter(f *testing.F) {
	f.Add("a\x1b]52;c;eA==\ab\x1b[31mc\u009b\x9b\u202e\x1b[")
	f.Fuzz(func(t *testing.T, s string) {
		got := Filter(s)
		if again := Filter(got); again != got {
			t.Fatalf("%q: %q, then %q", s, got, again)
		}
		for i := 0; i < len(got); i++ {
			if got[i] == 0x1b && (i+1 == len(got) || got[i+1] != '[') {
				t.Fatalf("%q: a bare ESC in %q", s, got)
			}
		}
	})
}

// Clean text costs no copy, however long and colourful it is.
func TestFilterCost(t *testing.T) {
	s := strings.Repeat("\x1b[31mline of output\x1b[0m ünï\n", 10_000)
	if n := testing.AllocsPerRun(5, func() { Filter(s) }); n != 0 {
		t.Errorf("%v allocations for clean text", n)
	}
	// Many strings without an end must not search the rest again and again.
	Filter(strings.Repeat("\x1b]", 1<<20))
}

func TestWriter(t *testing.T) {
	var out bytes.Buffer
	w := &Writer{w: &out}
	in := "a\x1b[31mré\x1b]52;c;eA==\ad\u202e\n"
	for i := range len(in) { // byte by byte
		if n, err := w.Write([]byte(in[i : i+1])); n != 1 || err != nil {
			t.Fatal(n, err)
		}
	}
	got := out.String()
	if !strings.HasPrefix(got, "a\x1b[31mré") || strings.ContainsAny(got, "\a\u202e") || strings.Count(got, "\x1b") != 1 {
		t.Errorf("%q", got)
	}
}

// Programs read files and pipes: nothing changes there.
func TestTerminalLeavesPipesAlone(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	var buf bytes.Buffer
	if Terminal(w) != any(w) || Terminal(&buf) != any(&buf) {
		t.Error("a pipe or a buffer is filtered")
	}
	if f, ok := File(&Writer{file: w}); !ok || f != w {
		t.Error("the file under a Writer is not found")
	}
}

// A text printed on a terminal breaks between words; elsewhere it is as it was.
func TestFold(t *testing.T) {
	const text = "A repository's own git configuration can start programs. See https://example.com/a/very/long/address/that/is/wider/than/forty/columns now."
	for _, width := range []int{40, 60, 100, 200} {
		got := foldTo(text, width)
		if strings.Join(strings.Fields(got), " ") != text {
			t.Errorf("width %d: a word is broken or lost in %q", width, got)
		}
		for _, l := range strings.Split(got, "\n") {
			if len(l) > width && strings.Contains(l, " ") {
				t.Errorf("width %d: %q is too wide", width, l)
			}
		}
	}
	var buf bytes.Buffer
	if got := Fold(&buf, text); got != text {
		t.Errorf("not a terminal: %q", got)
	}
}

// A command to copy is not broken where it fits the terminal.
func TestFoldKeepsCommands(t *testing.T) {
	const text = "onlybash: No model provider is set up. Sign in with ChatGPT: onlybash auth login codex · or store an API key: onlybash auth login anthropic · or see all providers: onlybash config providers\n"
	for _, width := range []int{35, 40, 60, 80, 100} {
		got := foldTo(text, width)
		for _, command := range []string{"onlybash auth login codex", "onlybash auth login anthropic", "onlybash config providers"} {
			if !strings.Contains(got, command) {
				t.Errorf("width %d: %q is broken in\n%s", width, command, got)
			}
		}
		if strings.Join(strings.Fields(got), " ")+"\n" != text || strings.Contains(got, "\u00a0") {
			t.Errorf("width %d: changed: %q", width, got)
		}
	}
	long := "Run: onlybash " + strings.Repeat("word ", 20) + "end"
	for _, l := range strings.Split(foldTo(long, 40), "\n") {
		if len(l) > 40 {
			t.Errorf("a command wider than the terminal is not folded: %q", l)
		}
	}
	if got := foldTo("a\u00a0b: onlybash x", 80); got != "a\u00a0b: onlybash x" {
		t.Errorf("%q", got)
	}
}

func BenchmarkFilter(b *testing.B) {
	s := strings.Repeat("\x1b[31mline of output\x1b[0m ünï\n", 200)
	b.SetBytes(int64(len(s)))
	for b.Loop() {
		Filter(s)
	}
}
