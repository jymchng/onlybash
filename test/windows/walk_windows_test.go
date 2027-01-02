//go:build e2e

package windows

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/atotto/clipboard"
)

const ready = "← for agents" // in the footer once the prompt takes keys

// screens is the folder for the screens: ONLYBASH_WALK_SCREENS keeps them.
func screens(t *testing.T) string {
	dir := os.Getenv("ONLYBASH_WALK_SCREENS")
	if dir == "" {
		return t.TempDir()
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	return dir
}

// built are two programs, 1.0.0 and 99.0.0, and a server with the second as
// GitHub's newest release.
var built = sync.OnceValues(func() ([2][]byte, error) {
	var out [2][]byte
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return out, err
	}
	dir, err := os.MkdirTemp("", "ob-walk-")
	if err != nil {
		return out, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	for i, version := range []string{"1.0.0", "99.0.0"} {
		exe := filepath.Join(dir, "onlybash.exe")
		cmd := exec.Command("go", "build", "-ldflags", "-s -w -X main.version="+version+
			" -X github.com/jymchng/onlybash/internal/update.apiBase=http://"+l.Addr().String(), "-o", exe, "../../cmd/onlybash")
		if text, err := cmd.CombinedOutput(); err != nil {
			return out, fmt.Errorf("go build: %w\n%s", err, text)
		}
		if out[i], err = os.ReadFile(exe); err != nil {
			return out, err
		}
	}
	var archive bytes.Buffer
	z := zip.NewWriter(&archive)
	f, err := z.CreateHeader(&zip.FileHeader{Name: "onlybash.exe"}) // stored, which is faster
	if err == nil {
		_, err = f.Write(out[1])
	}
	if err != nil || z.Close() != nil {
		return out, fmt.Errorf("the archive: %w", err)
	}
	name := "onlybash_99.0.0_windows_" + runtime.GOARCH + ".zip"
	go func() {
		_ = http.Serve(l, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			at := "http://" + r.Host + "/files/"
			switch {
			case strings.HasSuffix(r.URL.Path, name):
				_, _ = w.Write(archive.Bytes())
			case strings.HasSuffix(r.URL.Path, "checksums.txt"):
				_, _ = fmt.Fprintf(w, "%x  %s\n", sha256.Sum256(archive.Bytes()), name)
			case strings.HasSuffix(r.URL.Path, "/latest"):
				_ = json.NewEncoder(w).Encode(map[string]any{"tag_name": "v99.0.0", "published_at": time.Now(), "assets": []any{
					map[string]string{"name": name, "browser_download_url": at + name},
					map[string]string{"name": "checksums.txt", "browser_download_url": at + "checksums.txt"}}})
			default:
				http.NotFound(w, r)
			}
		}))
	}()
	return out, nil
})

// walk is a person's home, a project and a stand-in model of its own.
type walk struct {
	t                         *testing.T
	prefix                    string
	home, state, project, exe string
	env                       []string
	job                       *job
	consoles                  []*console
	count                     int
}

func newWalk(t *testing.T, prefix, home, project string) *walk {
	t.Helper()
	programs, err := built()
	if err != nil {
		t.Fatal(err)
	}
	w := &walk{t: t, prefix: prefix, home: home, project: project, state: filepath.Join(home, ".onlybash"), exe: filepath.Join(home, "bin", "onlybash.exe"), job: newJob(t)}
	model := httptest.NewServer(http.HandlerFunc(standIn))
	t.Cleanup(func() {
		if t.Failed() {
			for _, c := range w.consoles {
				t.Logf("the screen of %s:\n%s", c.name, c.show(false))
			}
			b, err := os.ReadFile(filepath.Join(w.state, "daemon.log"))
			t.Logf("end of the daemon's log (%v):\n%s", err, b[max(0, len(b)-3000):])
		}
		for _, c := range w.consoles {
			c.close()
		}
		w.job.end()
		model.Close()
	})
	w.write(w.exe, string(programs[0]))
	w.write(filepath.Join(w.state, "settings.json"), `{"providers":{"openrouter":{"model":"standin-1","baseUrl":"`+model.URL+`/v1"}}}`)
	if err := os.MkdirAll(project, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{`AppData\Local\Temp`, `AppData\Roaming`} {
		if err := os.MkdirAll(filepath.Join(home, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, kv := range os.Environ() { // what a new window of a person has
		name, _, _ := strings.Cut(kv, "=")
		name = strings.ToUpper(name)
		if slices.ContainsFunc([]string{"GITHUB_", "RUNNER_", "ONLYBASH_", "ACTIONS_", "GO", "GH_", "MSYS", "MINGW"}, func(p string) bool { return strings.HasPrefix(name, p) }) ||
			slices.Contains([]string{"CI", "HOME", "USERPROFILE", "LOCALAPPDATA", "APPDATA", "TMP", "TEMP", "PATH", "TERM", "SHELL", "PWD", "LANG", "TZ"}, name) {
			continue
		}
		w.env = append(w.env, kv)
	}
	w.set("USERPROFILE", home)
	w.set("LOCALAPPDATA", home+`\AppData\Local`)
	w.set("APPDATA", home+`\AppData\Roaming`)
	w.set("TEMP", home+`\AppData\Local\Temp`)
	w.set("TMP", home+`\AppData\Local\Temp`)
	w.set("PATH", filepath.Dir(w.exe)+";"+os.Getenv("PATH"))
	w.set("WT_SESSION", "walk") // Windows Terminal's
	return w
}

func (w *walk) set(name, value string) {
	w.env = slices.DeleteFunc(w.env, func(kv string) bool {
		n, _, _ := strings.Cut(kv, "=")
		return strings.EqualFold(n, name)
	})
	w.env = append(w.env, name+"="+value)
}

func (w *walk) write(path, text string) {
	w.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		w.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		w.t.Fatal(err)
	}
}

// has fails when a file of the project does not hold exactly this.
func (w *walk) has(name, want string) {
	w.t.Helper()
	var got []byte
	for range 50 {
		if got, _ = os.ReadFile(filepath.Join(w.project, name)); string(got) == want {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	w.t.Errorf("%s holds %q, want %q", name, got, want)
}

// running are the ids of the walk's processes of this program.
func (w *walk) running(name string) (ids []uint32) {
	for id, path := range w.job.programs() {
		if strings.EqualFold(filepath.Base(path), name) {
			ids = append(ids, id)
		}
	}
	return ids
}

func (w *walk) starts(name string) {
	w.t.Helper()
	for end := time.Now().Add(20 * time.Second); len(w.running(name)) == 0; time.Sleep(100 * time.Millisecond) {
		if time.Now().After(end) {
			w.t.Errorf("%s never ran", name)
			return
		}
	}
}

// gone waits until no process of this program is left.
func (w *walk) gone(name, when string) {
	w.t.Helper()
	for end := time.Now().Add(10 * time.Second); len(w.running(name)) > 0; time.Sleep(100 * time.Millisecond) {
		if time.Now().After(end) {
			w.t.Errorf("%s: %d of %s still run", when, len(w.running(name)), name)
			return
		}
	}
}

func (w *walk) daemon() (pid int) {
	b, _ := os.ReadFile(filepath.Join(w.state, "daemon.lock"))
	var l struct{ PID int }
	_ = json.Unmarshal(b, &l)
	return l.PID
}

const (
	cmdExe     = `cmd.exe /D`
	powerShell = `powershell.exe -NoLogo -NoProfile`
)

// A day in cmd, in a folder with spaces and umlauts.
func TestDay(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	w := newWalk(t, "cmd", filepath.Join(root, "Jörg Müller"), filepath.Join(root, "Jörg Müller", "Größere Projekte", "Haus & Hof"))
	w.write(filepath.Join(w.project, "notes.txt"), "first line\r\nold über text\r\nlast line\r\n")
	for _, args := range [][]string{{"init", "-q"}, {"add", "."}, {"-c", "user.name=x", "-c", "user.email=x@example.com", "commit", "-qm", "one"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir, cmd.Env = w.project, w.env
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %s: %v %s", args[0], err, out)
		}
	}
	c := w.open("window", cmdExe, 100, 30)
	c.shows(">")
	c.press("onlybash<enter>")
	c.shows("Do you trust this folder?")
	c.save("first-start")
	time.Sleep(time.Second) // a new question takes no key but esc for 0.7 s
	c.press("<down>")
	c.press("<enter>")
	c.shows("How do you want to sign in?")
	c.save("sign-in")
	c.press("4")
	c.shows("API key for openrouter")
	c.press("sk-or-v1-walk-0123456789abcdef")
	c.save("key")
	c.press("<enter>")
	c.shows(ready)
	c.save("signed-in")
	c.press("hello from Windows<enter>")
	c.shows("You said: hello from Windows", ready)
	c.save("prompt")
	c.press("/exit <enter>")
	c.shows("onlybash --resume")
	c.save("left")

	c.press("onlybash --permission-mode manual<enter>")
	c.shows("manual mode on", ready)
	c.press("run: echo \"grüße\" > made.txt && cat made.txt<enter>")
	c.shows("Do you want to proceed?")
	c.save("question")
	time.Sleep(time.Second)
	c.press("<enter>")
	c.shows("The tool is done.", ready)
	c.save("command-ran")
	w.has("made.txt", "grüße\n")

	c.press("run: sed -b -i 's/old/new/' notes.txt<enter>")
	c.shows("Do you want to proceed?")
	time.Sleep(time.Second)
	c.press("<enter>")
	c.shows("ran 1 shell command", "sed -b -i", ready)
	w.has("notes.txt", "first line\r\nnew über text\r\nlast line\r\n")
	c.press("/diff <enter>")
	c.shows("notes.txt")
	c.save("diff")
	c.press("<down>")
	c.press("<enter>")
	c.shows("new über text")
	c.save("diff-of-a-file")
	c.press("<esc>")
	c.press("<esc>")
	c.shows(ready)
	c.press("/rewind <enter>")
	c.shows("Rewind to before a prompt")
	c.save("rewind")
	c.press("<enter>")
	time.Sleep(time.Second)
	c.save("rewind-choice")
	c.press("<enter>")
	c.shows("Restore 1 file")
	c.save("rewind-preview")
	c.press("<enter>")
	c.shows("Restored 1 file", ready)
	c.save("rewound")
	w.has("notes.txt", "first line\r\nold über text\r\nlast line\r\n")
	c.press("<ctrl+c>") // the prompt is back in the input

	c.press("<shift+tab>")
	c.save("mode")
	c.press("/exit <enter>")
	c.shows("onlybash --resume")

	c.press("cls<enter>")
	c.press("onlybash --permission-mode bypassPermissions<enter>")
	c.shows("bypass", ready)
	c.press("run: echo begun; sleep 97 | cat<enter>")
	c.shows("esc to interrupt")
	w.starts("sleep.exe")
	c.save("command-runs")
	c.press("<ctrl+c>")
	c.shows("Interrupted", ready)
	c.save("ctrl-c")
	w.gone("sleep.exe", "after ctrl+c")
	c.press("!sleep 96 | cat<enter>")
	w.starts("sleep.exe")
	c.press("<esc>")
	w.gone("sleep.exe", "after esc in a command of the person")
	c.shows("! for shell mode") // its line is back in the prompt
	c.save("own-command")
	c.press("<ctrl+u>")
	c.press("<esc>")
	c.shows("bypass", ready)

	c.press("!sleep 95 | cat<enter>")
	w.starts("sleep.exe")
	c.press("<ctrl+b>")
	c.shows("manually backgrounded", "1 shell", ready)
	c.save("own-command-in-background")
	c.press("<down>")
	c.press("<enter>")
	c.shows("x to stop")
	c.press("x")
	w.gone("sleep.exe", "after x on a command of the person in the background")
	c.press("<esc>")
	c.shows("was stopped by the user", "</task-notification>", ready) // and the turn that tells the agent is over
	c.save("own-command-stopped")

	deep := strings.Repeat("a long folder name/", 9)
	c.press("run: mkdir -p '" + deep + "' && printf deep > '" + deep + "file.txt'<enter>")
	c.shows("ran 1 shell command", ready)
	w.has(deep+"file.txt", "deep")
	c.save("long-path")

	c.press("background: echo in the background; sleep 98 | cat<enter>")
	c.shows("The tool is done.", ready)
	c.save("background")
	c.press("/tasks <enter>")
	c.save("tasks")
	c.press("<esc>")

	c.press("/resume <enter>")
	c.shows("hello from Windows")
	c.save("resume")
	c.press("<esc>")
	c.press("/copy <enter>")
	c.shows("to the clipboard (Windows)")
	if got, err := clipboard.ReadAll(); got != "The tool is done." {
		t.Errorf("the clipboard has %q, %v", got, err)
	}
	c.save("copy")

	// The daemon dies: what it ran ends with it.
	if p, err := os.FindProcess(w.daemon()); err != nil || p.Kill() != nil {
		t.Errorf("the daemon %d could not be stopped: %v", w.daemon(), err)
	}
	w.gone("sleep.exe", "after the daemon was killed")
	c.save("daemon-killed")
	c.press("hello again<enter>")
	c.shows("did not finish", "hello again", ready)
	c.save("daemon-back")

	// An update, with the program open in the other window.
	p := w.open("second", cmdExe, 100, 30)
	p.shows(">")
	p.press("onlybash update<enter>")
	p.shows("updated 1.0.0")
	p.save("update")
	p.press("onlybash version<enter>")
	p.shows("99.0.0")
	c.save("while-updated")
	c.press("after the update<enter>")
	c.shows("You said: after the update", ready)
	c.save("after-update")
	c.press("/exit <enter>")
	c.shows("onlybash --resume")
	c.press("cls<enter>")
	c.press("onlybash --continue<enter>")
	c.shows("You said: after the update", ready)
	c.save("new-version")
	c.press("<ctrl+c><ctrl+c>")
	c.save("left-by-ctrl-c")

	// And away with it.
	p.press("cls<enter>")
	p.press("onlybash doctor<enter>")
	time.Sleep(5 * time.Second)
	p.save("doctor")
	p.press("cls<enter>")
	p.press("onlybash stop<enter>")
	time.Sleep(3 * time.Second)
	p.press("rmdir /s /q \"%USERPROFILE%\\bin\" \"%USERPROFILE%\\.onlybash\"<enter>")
	time.Sleep(time.Second)
	p.press("onlybash version<enter>")
	p.shows("is not recognized")
	p.save("uninstalled")
	for _, d := range []string{filepath.Dir(w.exe), w.state} {
		if _, err := os.Stat(d); err == nil {
			t.Errorf("%s is still there", d)
		}
	}
	w.gone("onlybash.exe", "after the uninstall")
}

// PowerShell in a small window, without Git, in a folder of the network,
// with OnlyBash's home on another drive.
func TestNetworkFolderWithoutGit(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	project := filepath.Join(root, "ein Ordner mit einem wirklich langen Namen", strings.Repeat("noch tiefer ", 5)+"unten")
	share := `\\localhost\` + strings.Replace(project, ":", "$", 1)
	if err := os.MkdirAll(project, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(share); err != nil {
		t.Logf("no share here: %v", err)
		share = project
	}
	w := newWalk(t, "powershell", filepath.Join(root, "person"), share)
	if other, err := os.MkdirTemp(`C:\`, "ob-walk-"); err == nil && filepath.VolumeName(root) != "C:" {
		b, _ := os.ReadFile(filepath.Join(w.state, "settings.json"))
		w.state = filepath.Join(other, "home")
		w.write(filepath.Join(w.state, "settings.json"), string(b))
		w.set("ONLYBASH_HOME", w.state)
		t.Cleanup(func() { _ = os.RemoveAll(other) })
	} else {
		t.Logf("no other drive: %v", err)
	}
	w.set("ProgramFiles", filepath.Join(root, "programs"))
	w.set("ProgramW6432", filepath.Join(root, "programs")) // Windows makes the other one from it
	w.set("PATH", filepath.Dir(w.exe)+`;C:\Windows\System32;C:\Windows;C:\Windows\System32\WindowsPowerShell\v1.0`)
	w.set("OPENROUTER_API_KEY", "sk-or-v1-walk-0123456789abcdef")
	c := w.open("window", powerShell, 80, 30)
	c.shows(">")
	c.press("onlybash<enter>")
	c.shows("winget install Git.Git", ready)
	c.save("start")
	c.press("run: echo made > made.txt & type made.txt & cd<enter>")
	c.shows("nothing was run", "The tool is done.", ready)
	c.save("network-folder")
	c.press("!dir<enter>")
	c.shows("</bash-stderr>", ready)
	c.save("own-command")
	if text := c.show(false); strings.Contains(text, `C:\Windows`) {
		t.Errorf("it ran in another folder:\n%s", text)
	}
	c.press("/exit <enter>")
	c.shows("Resume this session")

	// The same folder by its drive.
	c.press("cd '" + project + "'<enter>")
	c.press("cls<enter>")
	c.press("onlybash<enter>")
	c.shows("winget install Git.Git", ready)
	c.press("run: echo made > made.txt & type made.txt & cd<enter>")
	c.shows("The tool is done.", ready)
	c.save("command")
	w.has("made.txt", "made  \r\n")
	c.press("!dir<enter>")
	c.shows("made.txt")
	c.press("/doctor <enter>")
	time.Sleep(5 * time.Second)
	c.save("doctor")
	c.resizeTo(60, 25)
	c.save("small")
	c.press("<esc>/exit <enter>")
	c.save("left")
	c.close()         // the X of the window
	w.set("PATH", "") // nothing more is started
}
