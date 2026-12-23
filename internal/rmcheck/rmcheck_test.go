package rmcheck

import (
	"strings"
	"testing"
	"time"
)

// These tests judge text. Nothing here runs a command.

var linux = Env{Dir: "/home/ann/work/app", Home: "/home/ann", Extra: []string{"/srv/shared/lib"}, GOOS: "linux"}

func TestCritical(t *testing.T) {
	for _, cmd := range []string{
		// the root and what is directly in it
		`rm -rf /`, `rm -rf /*`, `rm -fr //`, `rm -r -f /.`, `rm --recursive --force /`, `rm -rf --no-preserve-root /`,
		`rm -rf /usr`, `rm -rf /etc/`, `rm -rf /data`, `rm -rf /tmp`, `rm -rf /tmp/*`, `rm -rf /mnt`, `rm -rf /media`, `rm -rf /Volumes`,
		`rmdir /opt`, `rm -rf /usr/../etc`, `rm -rf /{usr,etc}`, `rm -rf -- /var`,
		// the home folder
		`rm -rf ~`, `rm -rf ~/`, `rm -rf ~/*`, `rm -rf "$HOME"`, `rm -rf ${HOME}/`, `rm -rf $HOME/*`, `rm -rf /home/ann`, `rm -rf ~ann`,
		`rm -rf ~/{*,.*}`, `rm -r ~/.*`, `rm -rf node_modules ~`,
		// the working folder and its parents
		`rm -rf .`, `rm -rf ./`, `rm -rf *`, `rm -rf ./*`, `rm -rf ..`, `rm -rf ../..`, `rm -rf /home/ann/work`, `rm -rf "$PWD"`,
		`rm -rf "$(pwd)"`, `rm -rf /home`, `cd / && rm -rf *`, `cd ~ && rm -rf .`, `cd ..; rm -rf app`, `cd build && rm -rf ../../app`,
		// another working folder, by a glob
		`rm -rf /srv/shared/lib/*`, `rm -rf /srv/shared/*`,
		// variables and substitutions
		`rm -rf "$DIR"/*`, `rm -rf $DIR/`, `rm -rf "$1"/*`, `rm -rf "$@"/*`, `rm -rf "$TMPDIR/mnt"`, `rm -rf "$X/Users"`,
		`D=$(pwd); rm -rf "$D"`, `D=$(git rev-parse --show-toplevel) && rm -rf "$D"`, `D=$(pwd); rm -rf "${D:?}"`,
		`D=/; rm -rf $D`, `D=; rm -rf "$D"/*`, `rm -rf $(cat list)`, "rm -rf `cat list`", `rm -rf ~/$(cmd)`, `rm -rf "${D:-/}"`, `rm -rf "${D-/usr}"`,
		`for d in /usr /etc; do rm -rf "$d"; done`,
		`rm -rf "\\"`, `rm -rf '\\?\Volume{1234}\work\build'`,
		`rm -rf logs/*/*`, `rm -rf logs/*/`, `cd logs && rm -rf a/*`,
		// inside other commands
		`(rm -rf ~)`, `{ rm -rf ~; }`, `echo "$(rm -rf ~)"`, "echo `rm -rf ~`", `cat <(rm -rf ~)`, `true && rm -rf ~`, `ls | rm -rf ~`,
		`if true; then rm -rf ~; fi`, "echo hi\nrm -rf ~", `bash -c 'rm -rf ~'`, `sh -c "rm -rf $HOME"`, `bash -lc 'cd / && rm -rf *'`,
		`find . -name '*.tmp' -exec sh -c "rm -rf \"$1\"/*" _ {} \;`, `find . -exec rm -rf / \;`, `eval "rm -rf ~"`,
		`sudo rm -rf /usr`, `sudo -u root rm -rf /`, `env A=1 rm -rf ~`, `timeout 5 rm -rf ~`, `nohup rm -rf ~ &`, `echo x | xargs rm -rf /`,
		"bash <<'E'\nrm -rf ~\nE", `trap 'rm -rf ~' EXIT`,
		// spellings
		`/bin/rm -rf ~`, `\rm -rf ~`, `'rm' -rf ~`, `r""m -rf ~`, `rm ~ -rf`, `rm -rf ~ 2>/dev/null`, "rm \\\n -rf ~", `command rm -rf ~`,
		`rm -rf $'/usr'`, `rm -rf '/usr'`, `rm -rf "/"usr`,
		// what cannot be read
		`rm -rf "build`, `rm -rf $'\x2f'`,
		// mounted drives
		`rm -rf /mnt/c`, `rm -rf /mnt/c/Users`, `rm -rf /mnt/data`, `rm -rf /Volumes/USB`, `rm /Volumes/USB/build/*`, `rm -rf /media/ann/USB/x`,
		`rm -rf /run/media/ann`,
	} {
		if Check(cmd, linux) == "" {
			t.Errorf("not critical: %s", cmd)
		}
	}
}

func TestOrdinary(t *testing.T) {
	for _, cmd := range []string{
		`rm -rf node_modules`, `rm -rf build/`, `rm -rf ./dist`, `rm -rf dist/*`, `rm -rf build dist coverage`, `rm -rf .next .cache`,
		`rm file.txt`, `rm -f *.log`, `rm -rf *.tmp`, `rm -rf build/*.o`, `rm -f src/*/x.o`, `rm -rf packages/*/node_modules`, `rmdir empty`,
		`rm -rf /tmp/x`, `rm /tmp/file.txt`, `rm -rf /tmp/build-*`, `rm -rf /tmp/a/*`, `rm -rf /var/tmp/x`, `rm -rf ~/.cache/app`,
		`rm -rf "$HOME/.cache/app"`, `rm -rf /home/ann/work/other`, `rm -rf ../other`, `rm -rf ./a/b/c`, `rm -rf "my folder"`,
		`rm -rf /srv/shared/lib`, `rm -rf /srv/shared/lib/x`, `rm -rf /home/ann/work/app/build`, `rm -rf "$PWD/build"`, `rm -rf "$(pwd)/build"`,
		`rm -rf "$TMPDIR"`, `rm -rf "$DIR"`, `rm -rf "$DIR/build"`, `rm -rf "${DIR:?}"/*`, `rm -rf "${DIR:?}/"`, `rm -rf "${D:-build}"/*`, `rm -rf "${F%/}"`, `rm -f "${F##*/}"`,
		`T=$(mktemp -d); rm -rf "$T"`, `T=$(mktemp -d); trap 'rm -rf "$T"' EXIT`, `D=build; rm -rf "$D"/*`, `D=build && rm -rf $D/`,
		`for d in a b; do rm -rf "$d"/*; done`, `for d in */; do rm -rf "$d/node_modules"; done`,
		`rm "$(cat name)"`, `cd build && rm -rf out`, `cd /tmp/x && rm -rf y`, `(cd sub && rm -rf node_modules)`,
		`sh -c 'rm -rf "$1"/*' _ {}`, `find . -name '*.tmp' -exec rm -f {} +`, `find . -name node_modules -exec rm -rf {} \;`,
		`find . -name '*.pyc' | xargs rm -f`, `bash -c 'rm -rf build'`, `sudo rm -rf build`, `rm -rf build 2>/dev/null || true`,
		`rm -rf build && mkdir build && cd build && cmake ..`, `git rm -r --cached .`, `docker rm -f web`, `docker run --rm -v /:/host x ls /`,
		`npm rm left-pad`, `echo "rm -rf ~"`, `echo 'rm -rf /' >> notes.md`, `grep -rn "rm -rf /" .`, `git commit -m "never rm -rf ~"`,
		"cat > x.sh <<'E'\nrm -rf ~\nE", `rm -rf '~'`, `rm -rf '*'`, `rm -rf ./~`, `rm -f a.txt # not ~ or /`, `ls ~ && rm -rf build`,
		`printf $'\x1b[0m' && npm run format`, `rm -rf build{1,2}`, `rm -- -rf`, `rm -rf /mnt/data/a`, `rm /mnt/c/file.txt`, `rm`,
	} {
		if why := Check(cmd, linux); why != "" {
			t.Errorf("critical: %s\n\t%s", cmd, why)
		}
	}
}

func TestWindows(t *testing.T) {
	env := Env{Dir: `D:\work\app`, Home: `C:\Users\Long Name`, GOOS: "windows"}
	for _, cmd := range []string{
		`rm -rf 'C:\'`, `rm -rf C:/`, `rm -rf /c`, `rm -rf /c/`, `rm -rf /c/*`, `rm -rf 'C:\Windows'`, `rm -rf "c:/program files"`, `rm -rf 'D:\'`,
		`rm -rf '\\?\C:\'`, `rm -rf '\\localhost\C$'`, `rm -rf 'C:\Users\LONGNA~1'`, `rm -rf 'C:\Users\Long Name'`, `rm -rf /d/work`, `rm -rf D:/WORK/app`,
		`rm -rf ~`, `rm -rf .`,
	} {
		if Check(cmd, env) == "" {
			t.Errorf("not critical: %s", cmd)
		}
	}
	for _, cmd := range []string{
		`rm -rf 'C:\Users\Long Name\x'`, `rm -rf 'D:\work\app\build'`, `rm -rf /d/work/app/build`, `rm -rf build`, `rm -rf 'C:\Users\OTHER~1'`, `rm -rf /d/other/x`,
	} {
		if why := Check(cmd, env); why != "" {
			t.Errorf("critical: %s\n\t%s", cmd, why)
		}
	}
}

func TestReason(t *testing.T) {
	off := linux
	off.MountedOff = true
	for _, c := range []struct {
		cmd, want string
		env       Env
	}{
		{`rm -rf ~`, "Dangerous rm operation on critical path: /home/ann", linux},
		{`rmdir /opt`, "Dangerous rmdir operation on critical path: /opt", linux},
		{`rm -rf "$DIR"/*`, `on "$DIR"/*: when the variable is empty this removes /`, linux},
		{`rm -rf "$(cat l)"`, "Run that command first", linux},
		{`rm -rf /mnt/data`, "Dangerous rm operation on mounted drive path: /mnt/data", linux},
		{`rm -rf /mnt/data`, "", off},
		{`rm -rf /mnt`, "critical path: /mnt", off},
		{`sh -c 'rm -rf "x'`, "this shell -c script runs rm and could not be checked", linux},
		{`rm -rf "x`, "not ruled out", linux},
	} {
		got := Check(c.cmd, c.env)
		if c.want == "" && got != "" || !strings.Contains(got, c.want) {
			t.Errorf("%s: %q, want %q", c.cmd, got, c.want)
		}
	}
}

// A long or a growing command is judged at once: this runs before every
// bash call.
func TestCheckIsFast(t *testing.T) {
	grow := "A=x; B=y; " + strings.Repeat("A=$B$B$B; B=$A$A$A; ", 60)
	for name, cmd := range map[string]string{
		"long string": `python3 -c "` + strings.Repeat("format rm x ", 50_000) + `"`,
		"growing":     grow + `rm -rf "$A"`,
		"eval":        grow + strings.Repeat(`eval "$A$B"; `, 50) + `rm x`,
		"nested":      strings.Repeat(`"$(`, 2000) + "rm x" + strings.Repeat(`)"`, 2000),
		"defaults":    "rm " + strings.Repeat("${a:-", 1000) + "x" + strings.Repeat("}", 1000),
		"braces":      "rm " + strings.Repeat("{a,b}", 2000),
		"many":        strings.Repeat("(rm x) ", 20_000),
	} {
		start := time.Now()
		Check(cmd, linux)
		if d := time.Since(start); d > 5*time.Second {
			t.Errorf("%s: %s", name, d)
		} else {
			t.Logf("%s: %s", name, d)
		}
	}
}

// Text of any shape must neither hang nor panic.
func FuzzCheck(f *testing.F) {
	for _, s := range []string{`rm -rf "$(`, "rm ${a:-`", `rm {a,{b,c}}/{d,e}`, "sh <<E\nrm", `A=(rm /) rm $A`, `rm -rf {{{{,}}}}`, `find -exec rm`, `sh -c`, `rm \`} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		Check(s, linux)
		Check("rm "+s, Env{Dir: `C:\a`, Home: `C:\b`, GOOS: "windows"})
	})
}
