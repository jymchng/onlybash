package spell

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestWords(t *testing.T) {
	for line, want := range map[string]string{
		"fix teh bug, please!":                         "fix teh bug please",
		`"quoted" (well-known) don’t it's o'clock'`:    "quoted well known don't it's o'clock",
		"/help @src/main.go see https://exmple.org ok": "see ok",
		"run --verbose and -x in internal/tui main.go": "run and in",
		"HTTP camelCase v2 utf8 snake_case $HOME a I":  "",
		"the `teh code` and ```teh more":               "the and",
		"open `teh":                                    "open",
		"日本語 teh ไทย größer":                           "teh größer",
		"call run() or a::b or x=1 or 50% now":         "call or or or now",
		"e.g. this, end.":                              "this end",
	} {
		var got []string
		for _, w := range Words(line) {
			got = append(got, w.Text)
			if r := []rune(line)[w.From:w.To]; strings.ReplaceAll(string(r), "’", "'") != w.Text {
				t.Errorf("%q: %+v is at %q", line, w, string(r))
			}
		}
		if strings.Join(got, " ") != want {
			t.Errorf("%q: %q, not %q", line, strings.Join(got, " "), want)
		}
	}
}

// What the three programs print for "^teh", "^cats", "^well" and "^zzx".
func TestAnswers(t *testing.T) {
	words := []string{"teh", "cats", "well", "zzx"}
	for name, out := range map[string]string{
		"aspell":   "@(#) International Ispell Version 3.1.20 (but really Aspell 0.60.8)\n& teh 3 1: the, tech, eh\n\n*\n\n*\n\n# zzx 1\n\n",
		"hunspell": "@(#) International Ispell Version 3.2.06 (but really Hunspell 1.7.2)\r\n& teh 2 1: the, eth\r\n\r\n+ cat\r\n\r\n*\r\n\r\n# zzx 1\r\n\r\n",
		"ispell":   "@(#) International Ispell Version 3.4.05\n& teh 1 0: the\n\n+ CAT\n\n-\n\n? zzx 0 0: z+x\n\n",
	} {
		got, err := answers(out, words)
		if err != nil || strings.Join(got, " ") != "teh zzx" {
			t.Errorf("%s: %v %v", name, got, err)
		}
	}
	for _, bad := range []string{"", "usage: aspell\n", "@(#) x\n*\n\n"} {
		if got, err := answers(bad, words); err == nil {
			t.Errorf("%q: %v", bad, got)
		}
	}
}

func TestFind(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in is a shell script")
	}
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("HOME", t.TempDir())
	if _, err := Find("", ""); err == nil || !strings.Contains(err.Error(), "aspell, hunspell and ispell are not installed") {
		t.Error(err)
	}
	put := func(name string) {
		t.Helper()
		text := "#!/bin/sh\necho '@(#) stand-in'\necho \"$@\" > '" + dir + "/args'\nwhile read -r w; do case $w in ^teh) echo '# teh 1';; *) echo '*';; esac; echo; done\n"
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	put("ispell")
	put("hunspell")
	for _, c := range []struct{ name, lang, args string }{
		{"", "", "-a -i utf-8"}, {"auto", "en_GB", "-a -i utf-8 -d en_GB"}, {"ispell", "british", "-a -d british"},
		{"ispell", "../evil", "-a"}, {"ispell", "-x", "-a"}, {"ispell", "a b", "-a"},
	} {
		found, err := Find(c.name, c.lang)
		if err != nil {
			t.Fatal(err)
		}
		got, err := found.Unknown(context.Background(), []string{"the", "teh"})
		if err != nil || strings.Join(got, " ") != "teh" {
			t.Errorf("%+v: %v %v", c, got, err)
		}
		if args, _ := os.ReadFile(filepath.Join(dir, "args")); strings.TrimSpace(string(args)) != c.args {
			t.Errorf("%+v: called with %s", c, args)
		}
	}
	for _, name := range []string{"aspell", "./ispell", "rm"} {
		if _, err := Find(name, ""); err == nil {
			t.Errorf("found %s", name)
		}
	}
}
