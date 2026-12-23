package runtime

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	goruntime "runtime"
	"strings"
	"testing"
)

func TestReadCommands(t *testing.T) {
	for line, want := range map[string]string{
		"a b; c|d && e &f":                    "a b|c|d|e|f",
		"a 'x;y' \"p|q\" r\\;s":               `a 'x;y' "p|q" r\;s`,
		"a # b; c\nd":                         "a # b; c|d",
		"a $(b $(c)) d":                       "c|b $(c)|a $(b $(c)) d",
		"a \"$(b \"$(c)\")\"":                 "c|b \"$(c)\"|a \"$(b \"$(c)\")\"",
		"a `b` c":                             "b|a `b` c",
		"diff <(a) <(b)":                      "a|b|diff <(a) <(b)",
		"(a; b) && { c; }":                    "a|b|c|}",
		"while a; do b; done":                 "a|b|done",
		"X=1 Y=$(a) b":                        "a|b",
		"timeout -k 5 10 time -p nice -n 3 a": "a",
		"command -v a":                        "command -v a",
		"xargs -n1 a":                         "xargs -n1 a",
		"a <<E\nb; c\nE\nd":                   "a <<E|d",
		"a <<'E'\n$(b)\nE\nd":                 "a <<'E'|d",
		"a <<E\n$(b)\nE\nd":                   "a <<E|b|d",
		"a <<-E\nb\n\tE\nd":                   "a <<-E|d",
		"echo $((1<<2))\na":                   "echo $((1<<2))|a",
		"((x<<2))\na":                         "x<<2|a",
		"a \\\nb":                             "a \\\nb",
		"a 'open":                             "a 'open",
		"a $(open":                            "open|a $(open",
		"echo hi 2>&1 >&2":                    "echo hi 2>&1 >&2",
	} {
		var got []string
		for _, c := range readCommands(line) {
			got = append(got, c.text)
		}
		if s := strings.Join(got, "|"); s != want {
			t.Errorf("%q:\n got %q\nwant %q", line, s, want)
		}
	}
}

func TestFilesOf(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("paths are written for a POSIX shell")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	for line, want := range map[string]string{
		"cat a ../b /c ~/d '~/e'":      "r/p/a r/b r/c r" + home + "/d r/p/~/e",
		"cat $a *.go {b,c} -":          "",
		"cat -- -a":                    "r/p/-a",
		"/bin/cat a":                   "r/p/a",
		"grep -rn x a b":               "r/p/a r/p/b",
		"grep -e x -f pats a":          "r/p/pats r/p/a",
		"sed -i.bak s/a/b/ a":          "rw/p/a",
		"sed -ne 1p a":                 "r/p/a",
		"awk -f prog a":                "r/p/prog r/p/a",
		"a >b 2>>c <d <>e >|f >&g &>h": "w/p/b w/p/c r/p/d rw/p/e w/p/f w/p/g w/p/h",
		"a 2>&1 >&- <&3 <<<b":          "",
		"tee -a a b":                   "w/p/a w/p/b",
		"cp a b c":                     "r/p/a r/p/b w/p/c w/p/c/a w/p/c/b",
		"cp -t c a":                    "rw/p/c rw/p/a w/p/a/c",
		"mv a b":                       "rw/p/a w/p/b w/p/b/a",
		"chmod 600 a":                  "w/p/a",
		"dd if=a of=b":                 "r/p/a w/p/b",
		"cd s && cat a":                "r/p/a r/p/s/a",
		"cd /x; cd y; cat a":           "r/p/a r/x/a r/x/y/a",
		"rm a":                         "w/p/a",
		"python3 a":                    "",
	} {
		var got []string
		for _, f := range filesOf(readCommands(line), "/p") {
			s := ""
			if f.read {
				s += "r"
			}
			if f.write {
				s += "w"
			}
			got = append(got, s+f.paths[0])
		}
		if s := strings.Join(got, " "); s != want {
			t.Errorf("%q:\n got %s\nwant %s", line, s, want)
		}
	}
}

// A link that leads nowhere yet, a folder that is a link, and .. after one.
func TestFollowLinks(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("needs symbolic links")
	}
	base, _ := filepath.EvalSymlinks(t.TempDir())
	root, far := filepath.Join(base, "root"), filepath.Join(base, "far")
	for _, d := range []string{root, filepath.Join(far, "in")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for link, to := range map[string]string{"new": "none", "dir": filepath.Join(far, "in"), "loop": "loop"} {
		if err := os.Symlink(to, filepath.Join(root, link)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(far, "key"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{
		"new": root + "/none", "dir/x/y": far + "/in/x/y", "dir/../key": far + "/key", "plain": root + "/plain", "loop": root + "/loop",
	} {
		if got := linkTarget(root, root+"/"+path); got != want {
			t.Errorf("%s: %s, want %s", path, got, want)
		}
	}
	r := &PermissionRules{Deny: []string{"Read(//" + strings.TrimPrefix(far, "/") + "/key)"}}
	if d, _ := r.decide("bash", "cat dir/../key", root); d != ruleDeny {
		t.Error("cat dir/../key reads the file above the link's target")
	}
}

// Whatever the reader makes of a line, it does not panic, and a rule it adds
// nothing to is judged as before.
func FuzzReadCommands(f *testing.F) {
	for _, c := range ruleTable {
		f.Add(c.detail)
	}
	f.Add("a <<E $(b `c` \"d")
	f.Fuzz(func(t *testing.T, line string) {
		cmds := readCommands(line)
		filesOf(cmds, "/p")
		if len(cmds) == 0 && strings.Trim(line, " \t\r\n;&|()<>\\") != "" && !strings.ContainsAny(line, "#<>`$") {
			t.Errorf("%q has no command", line)
		}
	})
}

func TestReadCommandsNesting(t *testing.T) {
	line := strings.Repeat("$(", 20000) + "rm x" + strings.Repeat(")", 20000)
	if n := len(readCommands(line)); n == 0 {
		t.Error("nothing read")
	}
}

func BenchmarkDecide(b *testing.B) {
	root := b.TempDir()
	rules := map[string]*PermissionRules{
		"none":  {},
		"bash":  {Deny: []string{"Bash(rm -rf *)", "Bash(git push *)"}, Ask: []string{"Bash(git clean *)"}},
		"files": {Deny: []string{"Bash(rm -rf *)", "Read(./.env)", "Read(./secrets/**)", "Edit(.github/**)"}},
	}
	for _, line := range []string{"go test ./...", "cd web && cat package.json | grep -n version > out.txt 2>&1", strings.Repeat("echo \"$(cat a.txt)\" >> b.txt; ", 200)} {
		for _, name := range []string{"none", "bash", "files"} {
			b.Run(fmt.Sprintf("%s/%dB", name, len(line)), func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					rules[name].decide("bash", line, root)
				}
			})
		}
	}
}

func TestGlobMatch(t *testing.T) {
	for _, pattern := range []string{"", "*", "a", "a*", "*a", "a*a", "*a*", "a*b*a", "**", "a**b", "a.b*", "aba*ba"} {
		re := regexp.MustCompile("(?s)^" + strings.ReplaceAll(regexp.QuoteMeta(pattern), `\*`, ".*") + "$")
		for _, s := range []string{"", "a", "b", "aa", "ab", "aba", "abba", "a\nb", "a.b", "axb", "abab", "ababa", "aab", "ba"} {
			if got := globMatch(pattern, s); got != re.MatchString(s) {
				t.Errorf("%q on %q: %v", pattern, s, got)
			}
		}
	}
}
