//go:build !windows

package update

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// installer runs install.sh with a release that a curl of its own hands out.
type installer struct {
	t                *testing.T
	home, bin, other string // other comes before ~/.local/bin on the PATH
}

func newInstaller(t *testing.T) *installer {
	t.Helper()
	for _, tool := range []string{"sh", "tar", "awk", "sed"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(err)
		}
	}
	dir := t.TempDir()
	in := &installer{t: t, home: filepath.Join(dir, "home"), bin: filepath.Join(dir, "home", ".local", "bin"), other: filepath.Join(dir, "other")}
	in.write(filepath.Join(dir, "release", "onlybash"), "#!/bin/sh\n[ \"$1\" = version ] && echo 'onlybash 1.2.3 (commit x)'\nexit 0\n")
	in.write(filepath.Join(in.home, "x"), "")
	in.write(filepath.Join(in.other, "curl"), `#!/bin/sh
out= url=
while [ $# -gt 0 ]; do
	case "$1" in -o) out=$2; shift ;; -H) shift ;; http*) url=$1 ;; esac
	shift
done
case "$url" in
*/releases/latest) echo '{"tag_name": "v1.2.3"}' ;;
*/v1.2.3/onlybash_1.2.3_*.tar.gz) tar -czf "$out" -C '`+dir+`/release' onlybash ;;
*/v1.2.3/checksums.txt) cd "$(dirname "$out")" && { sha256sum *.tar.gz 2>/dev/null || shasum -a 256 *.tar.gz; } >"$out" ;;
*) echo "curl: (22) The requested URL returned error: 404" >&2; exit 22 ;;
esac
`)
	return in
}

func (in *installer) write(path, body string) {
	in.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		in.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		in.t.Fatal(err)
	}
}

func (in *installer) run(env ...string) (string, error) {
	in.t.Helper()
	cmd := exec.Command("sh", filepath.Join("..", "..", "install.sh"))
	cmd.Env = append([]string{"HOME=" + in.home, "PATH=" + in.other + ":" + "/usr/bin:/bin", "TMPDIR=" + in.t.TempDir()}, env...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (in *installer) must(out string, err error, want ...string) {
	in.t.Helper()
	if err != nil {
		in.t.Fatalf("%v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(in.bin, "onlybash")); err != nil {
		in.t.Fatal(err)
	}
	for _, w := range want {
		if !strings.Contains(out, w) {
			in.t.Errorf("no %q in:\n%s", w, out)
		}
	}
}

// What the installer says last is one thing to do, and it works in the
// terminals that are opened later, too (card #510).
func TestInstallerSaysWhatComesNext(t *testing.T) {
	for shell, file := range map[string]string{"/bin/bash": "~/.bashrc", "/usr/bin/zsh": "~/.zshrc", "/bin/sh": "~/.profile", "": "~/.profile"} {
		in := newInstaller(t)
		out, err := in.run("SHELL=" + shell)
		in.must(out, err, "✓ Installed onlybash 1.2.3", ">> "+file, "onlybash         # in the folder of a project; asks how to sign in\n")
		if strings.Contains(out, "auth login") {
			t.Errorf("%s: a new person has to choose among commands:\n%s", shell, out)
		}
	}
}

// Another onlybash that comes first on the PATH is the one that starts.
func TestInstallerFindsAnotherOnlyBash(t *testing.T) {
	in := newInstaller(t)
	out, err := in.run("SHELL=/bin/bash", "PATH="+in.other+":"+"/usr/bin:/bin"+":"+in.bin)
	in.must(out, err)
	if strings.Contains(out, "starts first") {
		t.Errorf("there is no other:\n%s", out)
	}
	old := filepath.Join(in.other, "onlybash")
	in.write(old, "#!/bin/sh\necho onlybash 0.7.0\n")
	out, err = in.run("SHELL=/bin/bash", "PATH="+in.other+":"+"/usr/bin:/bin"+":"+in.bin)
	in.must(out, err, "Another onlybash starts first: "+old+" (onlybash 0.7.0)", "rm '"+old+"'")
	// Not on the PATH yet: the line that adds the folder puts it first.
	if out, err = in.run("SHELL=/bin/bash"); strings.Contains(out, "starts first") {
		t.Errorf("%v:\n%s", err, out)
	}
}

// The version may be written as people write it.
func TestInstallerTakesAVersion(t *testing.T) {
	for _, v := range []string{"1.2.3", "v1.2.3"} {
		in := newInstaller(t)
		out, err := in.run("ONLYBASH_VERSION=" + v)
		in.must(out, err, "Downloading onlybash v1.2.3 ")
	}
	in := newInstaller(t)
	if out, err := in.run("ONLYBASH_VERSION=9.9.9"); err == nil || !strings.Contains(out, "There is no version 9.9.9") || strings.Contains(out, "HTTPS_PROXY") {
		t.Errorf("a version that does not exist: %v\n%s", err, out)
	}
	if out, err := in.run("ONLYBASH_INSTALL_DIR=/dev/null/x"); err == nil || !strings.Contains(out, "ONLYBASH_INSTALL_DIR") {
		t.Errorf("a folder that cannot be made: %v\n%s", err, out)
	}
}
