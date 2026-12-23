package runtime

import (
	"strings"
	"testing"
)

// readOnlyTable has a line for every read-only program: why its arguments
// are looked at (from its manual) or not, what runs unasked and what asks.
var readOnlyTable = []struct {
	program, why string
	runs, asks   []string
}{
	{"rg", "--pre and --hostname-bin run a program, -z runs decompressors from PATH",
		[]string{"rg foo", "rg -n -i 'a.b' src", "rg -tgo -A3 foo", "rg -l foo -g '*.go'", "rg --files | head", "rg --hidden --glob '!x' foo", "rg -e --pre f", "rg -- --pre f", "rg foo src/*.go", "rg -uu foo", "rg foo 2>/dev/null", "rg 'a|b;c' src", "rg foo \\\n  src"},
		[]string{"rg \\\n--pre=./x foo", "rg --p\\\nre=./x foo", "rg \"\\\n--pre=./x\" foo", "rg 'a|b' --pre=./x", "rg --pre ./x foo", "rg --pre=./x foo", "rg --pr ./x foo", "rg '--pre' ./x foo", `rg --p"re" ./x foo`, `rg \--pre ./x foo`, "rg foo --pre-glob '*' --pre ./x", "rg --hostname-bin=./x foo", "rg -z foo", "rg -nz foo", "rg --search-zip foo", "rg $X foo", `rg "$_" foo`, "rg {--pre,./x} foo", "rg foo *", "rg foo [-]*", "rg --glob -- --pre=./x foo", "rg $'\\x2d-pre=./x' foo", "rg -A3 --unknown foo"}},
	{"ag", "--pager runs a program",
		[]string{"ag -l foo", "ag --hidden foo src"}, []string{"ag --pager ./x foo", "ag --pager=./x foo"}},
	{"sort", "--compress-program runs a program, -o writes",
		[]string{"sort f", "sort -k2,2n -t, f", "sort -rn", "sort -u f -", "sort --key=2 --reverse f", "sort -t$'\\t' -k2 f", "sort < f"},
		[]string{"sort --compress-program=./x f", "sort --compress-prog ./x f", "sort -S1k --comp=./x f", "sort -o out f", "sort -uoout f", "sort f -o f", "sort --output=out f", "sort --out out f", "sort *", "sort -T . f"}},
	{"uniq", "the second file is written",
		[]string{"uniq", "uniq -c f", "uniq -f 1 f", "uniq -c < f", "uniq -c 2>&1"}, []string{"uniq a b", "uniq -c 5 out", "uniq - out", "uniq -f1 a b", `uniq "5">/dev/null out`}},
	{"xxd", "the second file is written",
		[]string{"xxd f", "xxd -l 16 f", "xxd -l16 -c 8 f", "xxd -r -p f"}, []string{"xxd a b", "xxd -r a b", "xxd -c 8 a b"}},
	{"tree", "-o writes, -R writes 00Tree.html", []string{"tree", "tree -L 2 src", "tree -a -I node_modules", "tree --dirsfirst"},
		[]string{"tree -o f", "tree -Lo 2 f", "tree -aof", "tree -R -L 1"}},
	{"file", "-C writes a magic file, -m loads one, -z runs decompressors", []string{"file f", "file -b --mime-type f"},
		[]string{"file -C -m x", "file --compile", "file -m x f", "file -z f"}},
	{"less", "+!cmd runs a command, -o writes, -k loads keys", []string{"less f", "less -R f", "less -N +20 f"},
		[]string{"less '+!./x' f", "less +!./x f", "less ++!./x f", "less -oout f", "less -N -O out f", "less -x4oout f", "less --log-file=out f", "less -kx f"}},
	{"more", "as less", []string{"more f"}, []string{"more '+!./x' f", "more -oout f"}},
	{"date", "-s and a date set the clock", []string{"date", "date +%s", "date -u '+%Y'", "date -d '1 day ago' +%F", "date -Iseconds", "date -r f"},
		[]string{"date -s x", "date --set=x", "date --se x", "date 01010000", "date -us x"}},
	{"hostname", "a name sets it", []string{"hostname", "hostname -f"}, []string{"hostname x", "hostname -F f", "hostname -b x"}},
	{"env", "it runs its operand", []string{"env"}, []string{"env ./x", "env -i ls", "env -S ls"}},
	{"awk", "system, pipes and files in the program, -f, -i, -l, -o of gawk, -W exec of mawk",
		[]string{"awk '{print $1}' f", "awk -F: '{print $2}' f", "awk -F , -v n=1 'NR==n' f", "awk '/system/ {print}' f", "awk '/@/' f", "awk '{a=1; print a}' f", "awk 'NR==1 || /x/ {print $1; exit}' f", "awk '{x++}\nEND {print x}' f"},
		[]string{`awk 'BEGIN{system("./x")}'`, `awk 'BEGIN{system ("./x")}'`, "awk 'BEGIN{system\t(\"./x\")}'", `awk 'BEGIN{sys'tem' ("./x")}'`, `awk 'BEGIN{"./x" | getline}'`,
			`awk 'BEGIN{print "a" | "./x"}'`, `awk '{print > "out"}' f`, "awk -f x f", "awk -fx f", "awk --file=x f", "awk -i inplace 1 f", "awk -l x 1", "awk -oout 1", "awk -Wexec x", "awk -W exec x",
			`awk '@load "x"'`, `awk '@include "x"'`, `awk 'BEGIN{f="sys" "tem"; @f("./x")}'`, `awk 'BEGIN{@f("./x")}'`, `awk "BEGIN$_"`, "awk 'BEGIN{system \\\n(\"./x\")}'", "awk 'BEGIN{system\n(\"./x\")}'", "awk '{print |& \"./x\"}'", "awk '{print a||b | \"./x\"}'"}},
	{"sed", "e and s///e run, w and s///w write, -i writes, -f loads",
		[]string{"sed -n 5p f", "sed -n '1,20p' f", "sed 's/a/b/g' f", "sed -E 's#(a+)#x#' f", "sed -e 's/a/b/' -e '/x/d' f", "sed '$d' f", "sed -n '/a/,/b/p' f", "sed 's/[a-z]*$//' f", "sed -n '/a/{p}' f", "sed 1q f", "sed '/^$/d' f", "sed ':a' f", "sed 'y/ab/ba/' f",
			"sed -n '1p;3p' f", "sed 's/a/b/g; s/c/d/' f", "sed -n '/a/{p;q}' f", "sed ':a;N;$!ba;s/\\n/ /g' f", "sed -n '1p\n3p' f", "sed '1a foo\n2d' f", "sed '# note\ns/a/b/' f", "sed 's#(a|b)#x#;p' f", "sed -e 'p;p' -e d f"},
		[]string{"sed e f", "sed '1e ./x' f", "sed '1 e ./x' f", "sed 's/a/.\\/x/e' f", "sed 's/a/b/ge' f", "sed 's,a,b,e' f", "sed -n '/a/e ./x' f", "sed '\\,a,e ./x' f", "sed '1{e ./x\n}' f", "sed '1!e ./x' f",
			"sed 'p;e ./x' f", "sed 's/a/b/;w g' f", "sed ':a;e ./x' f", "sed 'ba;e ./x' f", "sed 'a foo\n1e ./x' f", "sed 'i foo\n1e ./x' f", "sed 'c foo\n1e ./x' f", "sed 'r g\n1e ./x' f", "sed 'R g\n1e ./x' f", "sed '#n\n1e ./x' f",
			"sed '#\\\n1e ./x' f", "sed 'a\\\nfoo\n1e ./x' f", "sed '{p;e ./x\n}' f", "sed '{p};e ./x' f", "sed 's/a/b\n1e ./x/' f", "sed 's/a/b/;s/c/d/e' f", "sed 's;a;b;e' f", "sed 's;a;b;;e ./x' f", "sed 'y/a/b/;w g' f", "sed 'p;;;1e ./x' f", "sed 'p #x\ne ./x' f", "sed -n 'p;p' -i f",
			"sed 'w out' f", "sed 's/a/b/w out' f", "sed 's/a/b/gw out' f", "sed 'W out' f", "sed -i s/a/b/ f", "sed -ni p f", "sed -n -i.bak p f", "sed --in-place p f", "sed --in p f", "sed -f x f", "sed -nf x f", "sed --file=x f",
			"sed -e p -e 'w out' f", "sed --expression='w out' f", `sed "$_" f`, "sed -I '' p f", "sed 's/[/]/x/e' f"}},
	{"find", "-exec, -ok run, -delete, -fprint and -fls write",
		[]string{"find . -name '*.go'", "find . -type f -size -5k", "find . -mtime -1 -print0", `find . \( -name a -o -name b \)`, "find . -maxdepth 2 -not -path './x/*'", "find . -newer f -printf '%p'", "find . -perm -111", "find -L . -empty", "find . ! -name x"},
		[]string{"find . -exec ./x", "find . -execdir ./x", "find . -ok ./x", "find . -okdir ./x", "find . -delete", "find . -fprint f", "find . -fprintf f a", "find . -fls f", "find . -fprint0 f", "find . '-delete'", `find . -d"elete"`, `find . \-delete`, "find . -name $X", "find . *", "find -- . -delete", "find . -name a -unknown"}},
	{"fd", "-x and -X run a program", []string{"fd foo", "fd -e go", "fd -t f -H foo src"}, []string{"fd -x ./x", "fd -X ./x", "fd -Hx ./x", "fd --exec=./x", "fd --exec-batch ./x", "fd --exe ./x"}},
	{"git", "grep -O runs a pager, --output writes, config NAME VALUE and reflog expire change the repository",
		[]string{"git status --short", "git diff --stat -- f", "git diff HEAD~1 -U5", "git log --oneline -5", "git log -n 3 --format='%h %s' -- f", "git log -S foo -p", "git show HEAD:f", "git show --stat HEAD", "git blame -L 1,5 f", "git grep -n foo -- '*.go'", "git grep -e foo", "git ls-files -o --exclude-standard",
			"git rev-parse --show-toplevel", "git config --get user.name", "git config --global --list", "git config -l", "git remote -v", "git branch -a", "git tag -l", "git tag", "git worktree list", "git worktree list --porcelain", "git reflog", "git reflog -5", "git cat-file -p HEAD", "git shortlog -sn", "git log --author=x --since='1 week ago'", "git diff --cached --name-only", "git describe --tags"},
		[]string{"git grep -O./x foo", "git grep -O ./x foo", "git grep -nO./x foo", "git grep -n5O./x foo", "git grep --open-files-in-pager=./x foo", "git grep --open=./x foo", "git grep '-O./x' foo", "git diff --output=out", "git log --output out", "git show --outp=out", "git blame --output=out f", "git shortlog --output=out",
			"git diff --ext-diff", "git show --textconv", "git cat-file --filters HEAD:f", "git config core.pager './x --get'", "git config core.fsmonitor ./x --get", "git config --get -e", "git config --edit", "git config x.y z", "git reflog expire --all", "git reflog delete HEAD@{1}", "git branch list", "git tag list", "git branch x", "git tag x", "git worktree add x",
			"git -c core.pager=./x log", "git -C x status", "git --exec-path=. log", "git log *", "git $X", "git"}},
	{"go", "vet -vettool, -toolexec run a program, env -w writes",
		[]string{"go vet ./...", "go vet -tags x ./...", "go list -m all", "go list -f '{{.Dir}}' ./...", "go list -json ./x", "go doc -all fmt", "go version", "go version -m f", "go env", "go env GOPATH GOOS", "go env -json"},
		[]string{"go vet -vettool=./x ./...", "go vet -vettool ./x ./...", "go vet --vettool=./x ./...", "go vet -toolexec=./x ./...", "go list -toolexec ./x ./...", "go list -export ./...", "go vet -fix ./...", "go env -w GOFLAGS=-toolexec=./x", "go env -u GOFLAGS", "go env GOFLAGS=x", "go doc -http", "go list -mod=mod ./...", "go -C x vet", "go"}},
	{"test [", "-v runs what is in the subscript of a name",
		[]string{"[ -f go.mod ]", `[ -n "$X" ]`, `[ "$X" = y ]`, "test -d internal && ls internal", `[ ! -f "$X" ]`, `[ ! "$X" = y ]`, "[ $? -eq 0 ]", `[ "$?" -ne 0 ]`, `[ "$X" ]`, "[ -f a -a -f b ]", "[ a -nt b ]", `[ "$A" -gt "$B" ]`, "test", `[ "$X" != -v ]`},
		[]string{`test -v 'a[$''(touch MADE)]'`, `test -v a[\$\(touch\ MADE\)]`, "[ -v x ]", "[ ! -v x ]", "test '-v' x", `test \-v x`, "test -R x", "[ -f a -o -v x ]", `test $X a`, `test "$X" a`, `test $X`, "[ -n $X ]",
			`[ "$X" "$Y" z ]`, `[ -n "$X" -a "$Y" z ]`, "test {-v,x}", "test -? x", "test $'\\x2dv' x", `test "$_" x`, "[ -f x", `test 'a[$''(./x)]' -eq 1`, "test \\\n-v x"}},
	{harmlessPrograms, "no option runs a program, writes a file or loads code",
		[]string{"ls *", "cat -A f", "tail -n +5 f", "grep -rn --include='*.go' x .", "grep foo *.go", "diff -u a b", "jq '.a' f", "wc -l *", "ps aux", "cut -d: -f1 f", "echo $X", "echo \"${HOME}\"", "echo 'a; b | c'", `printf '%s\n' "$X"`, `printf "$X\n"`, "printf '%d%%new' 5", `printf '%5.2f\n' 1`, `type "$X"`},
		[]string{"cat <(./x)", "echo `./x`", `echo "$(./x)"`, "echo ${X:=a}", "echo ${X@P}", "echo ${X:-$'\\x60./x\\x60'}", "ls\u00a0/../x", "ls\u00a0", "ls && ls\u00a0", "printf '%s%n' abc PATH; ls", "printf %n PATH", "printf '%-5ln' PATH", "printf -- '%n' PATH", "printf \"$_\" PATH", "printf '%%%n' PATH", "printf \\\n-v PATH .", "cat > out"}},
}

func TestReadOnlyArguments(t *testing.T) {
	t.Setenv("PATH", "")
	known := map[string]bool{}
	for _, c := range readOnlyTable {
		for _, p := range strings.Fields(c.program) {
			known[p] = true
		}
		for _, cmd := range c.runs {
			for _, line := range []string{cmd, "true && " + cmd, cmd + " | cat", "LANG=C " + cmd} {
				if strings.HasPrefix(line, "LANG=C") && strings.Contains(cmd, "|") {
					continue
				}
				if !readOnlyCommand(line, "/proj") {
					t.Errorf("%q asks", line)
				}
			}
		}
		for _, cmd := range c.asks {
			for _, line := range []string{cmd, "true && " + cmd, "cat f | " + cmd, cmd + " | cat", "LANG=C " + cmd} {
				if readOnlyCommand(line, "/proj") {
					t.Errorf("%q runs unasked: %s", line, c.why)
				}
			}
		}
	}
	for p := range readOnlyPrograms {
		if !known[p] {
			t.Errorf("%s is read-only and not in the table", p)
		}
	}
	// A quote that is still open, and what is behind a comment.
	for cmd, want := range map[string]bool{"rg 'a": false, `rg "a`: false, `rg a\`: false, "rg a # --pre=./x": true, "rg a#b --pre=./x": false, "rg a '#' --pre=./x": false} {
		if got := readOnlyCommand(cmd, "/proj"); got != want {
			t.Errorf("%q = %v", cmd, got)
		}
	}
}
