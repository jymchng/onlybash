//go:build e2e && linux

package e2e

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

// Card #489. testdata/homes has what released programs left in a person's home
// and in one project: conversations with files changed, a picture, subagents, a
// summary, a background session, rules, and from 0.8.170 on trust, hooks, a
// plugin and schedules. The program of today opens each of them.
//
// The released programs made them with a stand-in model. Only paths and the
// machine's name were replaced, so the computer has a new name now, and logs,
// locks, the daemon's key and the index files of the snapshots were left out.

// oldHome is one of them, unpacked, with a stand-in model of its own.
type oldHome struct {
	t         *testing.T
	exe       string
	dir, home string
	app       string
	env       []string
	ids       map[string]string // conversations by what was done in them
	mu        sync.Mutex
	asked     []string // what the model was sent
}

func storeName(project string) string { // as in internal/snapshot
	sum := sha256.Sum256([]byte(project))
	return hex.EncodeToString(sum[:])[:16]
}

func openOldHome(t *testing.T, archive string) *oldHome {
	t.Helper()
	exe, err := buildOnlyBash()
	if err != nil {
		t.Fatal(err)
	}
	dir, err := os.MkdirTemp("", "ob-old-") // not t.TempDir: the path of a control socket must be short
	if err != nil {
		t.Fatal(err)
	}
	h := &oldHome{t: t, exe: exe, dir: dir, home: filepath.Join(dir, "home")}
	h.app = filepath.Join(h.home, "app")
	model := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		h.mu.Lock()
		h.asked = append(h.asked, string(body))
		h.mu.Unlock()
		r.Body = io.NopCloser(bytes.NewReader(body))
		standIn(rw, r)
	}))
	t.Cleanup(func() {
		_, _ = h.run("stop")
		model.Close()
		_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, _ error) error {
			if d != nil && d.IsDir() {
				_ = os.Chmod(p, 0o700)
			}
			return nil
		})
		_ = os.RemoveAll(dir)
	})
	replace := strings.NewReplacer("/OLDHOME", h.home, "/OLDBOX", dir, storeName("/OLDHOME/app"), storeName(h.app),
		`"baseUrl": "http://127.0.0.1:18489/v1"`, `"baseUrl": "`+model.URL+`/v1"`)
	f, err := os.Open(archive)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	for r := tar.NewReader(z); ; {
		head, err := r.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		if head.Name == "ids.json" {
			if err := json.Unmarshal(b, &h.ids); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if !bytes.Contains(b, []byte{0}) {
			b = []byte(replace.Replace(string(b)))
		}
		to := filepath.Join(h.home, replace.Replace(filepath.FromSlash(head.Name)))
		if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(to, b, os.FileMode(head.Mode)); err != nil {
			t.Fatal(err)
		}
	}
	for _, d := range []string{"refs/heads", "refs/tags", "objects/info", "objects/pack"} { // git wants them, also empty
		for _, repo := range append(must(filepath.Glob(filepath.Join(h.home, ".onlybash/snapshots/*.git"))), filepath.Join(h.app, ".git")) {
			_ = os.MkdirAll(filepath.Join(repo, d), 0o755)
		}
	}
	h.env = []string{"HOME=" + h.home, "PATH=" + os.Getenv("PATH"), "XDG_RUNTIME_DIR=" + dir, "TERM=dumb", "LANG=C.UTF-8", "DISABLE_AUTOUPDATER=1"}
	return h
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func (h *oldHome) run(args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, h.exe, args...)
	cmd.Dir, cmd.Env = h.app, h.env
	cmd.WaitDelay = time.Second
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (h *oldHome) ok(args ...string) string {
	h.t.Helper()
	out, err := h.run(args...)
	if err != nil {
		h.t.Errorf("onlybash %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return out
}

// prompt runs a turn and returns what the model was sent for it.
func (h *oldHome) prompt(args ...string) (sent string) {
	h.t.Helper()
	h.mu.Lock()
	before := len(h.asked)
	h.mu.Unlock()
	h.ok(append([]string{"-p"}, args...)...)
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.asked) == before {
		h.t.Errorf("onlybash -p %q asked the model nothing", args)
		return ""
	}
	return h.asked[before]
}

func (h *oldHome) there(name string) bool {
	_, err := os.Stat(filepath.Join(h.app, name))
	return err == nil
}

// api calls the daemon as the program does.
func (h *oldHome) api(method, path, body string) string {
	h.t.Helper()
	var lock struct{ URL string }
	b, err := os.ReadFile(filepath.Join(h.home, ".onlybash/daemon.lock"))
	if err == nil {
		err = json.Unmarshal(b, &lock)
	}
	if err != nil {
		h.t.Fatal(err)
	}
	key, err := os.ReadFile(filepath.Join(h.home, ".onlybash/daemon/control.key"))
	if err != nil {
		h.t.Fatal(err)
	}
	req, err := http.NewRequest(method, lock.URL+path, strings.NewReader(body))
	if err != nil {
		h.t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(key)))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		h.t.Errorf("%s %s: %d %s", method, path, resp.StatusCode, out)
	}
	return string(out)
}

func TestHomesOfOldVersions(t *testing.T) {
	archives := must(filepath.Glob("testdata/homes/v*.tar.gz"))
	if len(archives) < 4 {
		t.Fatalf("only %d homes", len(archives))
	}
	for _, archive := range archives {
		version := strings.TrimSuffix(filepath.Base(archive), ".tar.gz")
		var patch int
		if _, err := fmt.Sscanf(version, "v0.8.%d", &patch); err != nil {
			t.Fatal(err)
		}
		t.Run(version, func(t *testing.T) {
			h := openOldHome(t, archive)
			asksTrust := patch >= 170 // from then on: trust, hooks, plugins, schedules, snapshots

			// Every conversation is listed and goes on with what was said.
			list := h.ok("session", "list", "--json")
			for about, said := range map[string]string{
				"files":    "printf changed",
				"image":    "red.png",
				"mention":  "red.png",
				"subagent": "child here",
				"defined":  "child here",
				"compact":  "SUMMARY-OF-THE-STANDIN",
				"todo":     "todo_write",
			} {
				id := h.ids[about]
				if id == "" || !strings.Contains(list, id) {
					t.Errorf("the conversation %s (%s) is not listed", about, id)
					continue
				}
				sent := h.prompt("--resume", id, "go on")
				if !strings.Contains(sent, said) {
					t.Errorf("%s goes on without %q:\n%.3000s", about, said, sent)
				}
				picture := about == "image" && patch >= 170 || about == "mention" && patch > 170 // 0.8.170 did not send a mentioned one
				if picture && !strings.Contains(sent, "data:image/png;base64,") {
					t.Errorf("%s goes on without the picture", about)
				}
			}
			if !strings.Contains(list, `"bgjob"`) {
				t.Errorf("the background session lost its name:\n%s", list)
			}

			// What was allowed is, what was refused or never asked is not.
			h.prompt("run: touch allowed-here")
			h.prompt("run: rm -f a.txt")
			h.prompt("run: mkdir made")
			if !h.there("allowed-here") || !h.there("a.txt") || h.there("made") {
				t.Errorf("rules: allowed %v, refused %v, never asked %v", h.there("allowed-here"), !h.there("a.txt"), h.there("made"))
			}

			// What was approved runs without a new question; hooks that nobody
			// approved do not run.
			ran, _ := os.ReadFile(filepath.Join(h.home, "hook.log"))
			hooks, plugins := h.ok("hooks", "list"), h.ok("plugin", "list")
			if asksTrust {
				if !strings.Contains(string(ran), "hook\n") || !strings.Contains(string(ran), "plugin\n") || strings.Contains(hooks, "needs approval") {
					t.Errorf("hooks that ran: %q\n%s", ran, hooks)
				}
				if !strings.Contains(plugins, "plug@local") || !strings.Contains(plugins, "enabled") {
					t.Errorf("plugins:\n%s", plugins)
				}
				if out, _ := h.run("trust"); !strings.Contains(out, "already") {
					t.Errorf("the folder is not trusted any more:\n%s", out)
				}
				schedules := h.ok("schedule", "list")
				if !regexp.MustCompile(`weekly.*active`).MatchString(schedules) || !regexp.MustCompile(`later.*active`).MatchString(schedules) {
					t.Errorf("schedules:\n%s", schedules)
				}
			} else if len(ran) > 0 || !strings.Contains(hooks, "needs approval") {
				t.Errorf("hooks that nobody approved ran: %q\n%s", ran, hooks)
			}
			if out := h.ok("mcp", "list"); strings.Contains(out, "approv") || strings.Contains(out, "sign in") || !strings.Contains(out, "proj") {
				t.Errorf("MCP servers ask again:\n%s", out)
			}

			// /rewind has the files of before.
			if asksTrust {
				var points struct {
					Prompts []struct {
						TaskID string `json:"task_id"`
						Files  int    `json:"files"`
						Can    bool   `json:"can_restore_files"`
					} `json:"prompts"`
				}
				if err := json.Unmarshal([]byte(h.api("GET", "/v1/sessions/"+h.ids["files"]+"/rewind", "")), &points); err != nil || len(points.Prompts) < 2 || !points.Prompts[1].Can {
					t.Fatalf("points to rewind to: %+v, %v", points, err)
				}
				h.api("POST", "/v1/sessions/"+h.ids["files"]+"/rewind", `{"scope":"both","task_id":"`+points.Prompts[1].TaskID+`"}`)
				if b, _ := os.ReadFile(filepath.Join(h.app, "a.txt")); string(b) != "one" {
					t.Errorf("a.txt is %q after a rewind, not what it was", b)
				}
			}

			// And all of it is there for the next start.
			h.ok("stop")
			again := h.ok("session", "list", "--json")
			for about, id := range h.ids {
				if !strings.Contains(again, id) {
					t.Errorf("after a restart the conversation %s is gone", about)
				}
			}
		})
	}
}
