package update

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// releasePage stands in for GitHub: one release, and what goes wrong with it.
func releasePage(t *testing.T, wrong string) (asked *[]string) {
	t.Helper()
	archive, name := anArchive(t), ArchiveName("v9.9.9")
	asked = new([]string)
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*asked = append(*asked, filepath.Base(r.URL.Path))
		switch filepath.Base(r.URL.Path) {
		case "latest":
			switch wrong {
			case "limit":
				w.WriteHeader(http.StatusForbidden)
			case "page":
				fmt.Fprint(w, "<html>Please sign in</html>")
			case "missing":
				fmt.Fprint(w, `{"tag_name":"v9.9.9","assets":[]}`)
			default:
				fmt.Fprintf(w, `{"tag_name":"v9.9.9","assets":[{"name":%q,"browser_download_url":"%s/%s"},{"name":"checksums.txt","browser_download_url":"%s/checksums.txt"}]}`, name, srv.URL, name, srv.URL)
			}
		case "checksums.txt":
			fmt.Fprintf(w, "%x  %s\n", sha256.Sum256(archive), name)
		default:
			switch wrong {
			case "cut":
				w.Header().Set("Content-Length", fmt.Sprint(len(archive)))
				w.Write(archive[:len(archive)/2])
			case "short":
				w.Write(archive[:len(archive)/2])
			case "gone":
				w.WriteHeader(http.StatusBadGateway)
			default:
				w.Write(archive)
			}
		}
	}))
	t.Cleanup(srv.Close)
	was := apiBase
	apiBase = srv.URL
	t.Cleanup(func() { apiBase = was })
	return asked
}

func anArchive(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	w := tar.NewWriter(z)
	body := []byte("#!/bin/sh\necho the new program\n")
	if err := w.WriteHeader(&tar.Header{Name: "onlybash", Mode: 0o755, Size: int64(len(body)), Uid: 1001, Gid: 1001}); err != nil {
		t.Fatal(err)
	}
	w.Write(body)
	w.Close()
	z.Close()
	return b.Bytes()
}

// Card #489: whatever goes wrong, the old program stays, nothing is left
// beside it, and a sentence says what to do.
func TestUpdateThatFails(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the archive there is a zip")
	}
	for wrong, says := range map[string]string{
		"":        "",
		"limit":   "GitHub answers no more requests from this address for now (HTTP 403)",
		"page":    "something else answers in GitHub's place",
		"missing": "its files may still be on their way",
		"cut":     "broke off after",
		"short":   "the download is damaged or was changed; nothing was installed",
		"gone":    "HTTP 502; nothing was changed. Try again later",
	} {
		t.Run("wrong_"+wrong, func(t *testing.T) {
			releasePage(t, wrong)
			exe := filepath.Join(t.TempDir(), "onlybash")
			if err := os.WriteFile(exe, []byte("old"), 0o755); err != nil {
				t.Fatal(err)
			}
			rel, err := Latest(context.Background())
			if err == nil {
				err = Install(context.Background(), rel, exe)
			}
			now, _ := os.ReadFile(exe)
			if says == "" {
				if err != nil || !strings.Contains(string(now), "the new program") {
					t.Fatalf("%v, program %q", err, now)
				}
			} else if err == nil || !strings.Contains(err.Error(), says) || string(now) != "old" {
				t.Errorf("says %v, not %q; program %q", err, says, now)
			}
			if left, _ := os.ReadDir(filepath.Dir(exe)); len(left) != 1 {
				t.Errorf("left behind: %v", left)
			}
		})
	}
}

// Without the right to write, that is said before anything is downloaded.
func TestUpdateWithoutTheRightToWrite(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("needs folders that this user cannot write to")
	}
	asked := releasePage(t, "")
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o755)
	rel, err := Latest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	err = Install(context.Background(), rel, filepath.Join(dir, "onlybash"))
	if err == nil || !strings.Contains(err.Error(), "use sudo") || len(*asked) != 1 {
		t.Errorf("%v after asking for %v", err, *asked)
	}
}

// install.sh with a tar that finds no room: a sentence, and the old program.
func TestInstallScriptThatCannotUnpack(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("a shell script")
	}
	script, err := filepath.Abs("../../install.sh")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	archive, name := anArchive(t), ArchiveName("v9.9.9")
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, d := range []string{"bin", "full", "to", "home"} {
		if err := os.Mkdir(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write(name, string(archive))
	write("checksums.txt", fmt.Sprintf("%x  %s\n", sha256.Sum256(archive), name))
	write("bin/curl", "#!/bin/sh\ncp \""+dir+"/${4##*/}\" \"$3\"\n") // curl -fsSL -o FILE URL
	write("full/tar", "#!/bin/sh\necho 'tar: onlybash: No space left on device' >&2\nexit 2\n")
	write("to/onlybash", "old")
	run := func(path string) (string, string) {
		cmd := exec.Command("sh", script)
		cmd.Env = []string{"PATH=" + path + dir + "/bin:/usr/bin:/bin", "HOME=" + dir + "/home", "TMPDIR=" + dir, "ONLYBASH_VERSION=v9.9.9", "ONLYBASH_INSTALL_DIR=" + dir + "/to"}
		out, _ := cmd.CombinedOutput()
		now, _ := os.ReadFile(filepath.Join(dir, "to/onlybash"))
		return string(out), string(now)
	}
	if out, now := run(dir + "/full:"); !strings.Contains(out, "cannot unpack") || !strings.Contains(out, "No space left on device") || !strings.Contains(out, "Nothing was changed") || now != "old" {
		t.Errorf("said %s; program %q", out, now)
	}
	if out, now := run(""); !strings.Contains(now, "the new program") {
		t.Errorf("said %s; program %q", out, now)
	}
	// Card #501: a link stays a link, and what it leads to is the new program.
	write("home/onlybash", "old")
	to := filepath.Join(dir, "to/onlybash")
	if err := errors.Join(os.Remove(to), os.Symlink("../home/onlybash", to)); err != nil {
		t.Fatal(err)
	}
	out, _ := run("")
	real, _ := os.ReadFile(filepath.Join(dir, "home/onlybash"))
	if fi, err := os.Lstat(to); err != nil || fi.Mode()&os.ModeSymlink == 0 || !strings.Contains(string(real), "the new program") {
		t.Errorf("a link: said %s; %v, it leads to %q", out, fi, real)
	}
}
