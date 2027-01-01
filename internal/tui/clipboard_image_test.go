package tui

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/runtime"
)

func testPNG(t *testing.T, side int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, side, 1))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// fakeClipboard answers for the tools: out maps a part of a command line to
// its output. A tool that is not in tools is not installed.
func fakeClipboard(goos, tools string, env, out map[string]string) clipboardSystem {
	return clipboardSystem{
		goos:   goos,
		getenv: func(k string) string { return env[k] },
		look: func(n string) (string, error) {
			if slices.Contains(strings.Fields(tools), n) {
				return n, nil
			}
			return "", exec.ErrNotFound
		},
		run: func(_ context.Context, limit int, name string, args ...string) ([]byte, error) {
			line := name + " " + strings.Join(args, " ")
			for part, o := range out {
				if strings.Contains(line, part) {
					if len(o) > limit {
						return nil, errTooLarge
					}
					return []byte(o), nil
				}
			}
			return nil, errors.New("exit status 1")
		},
	}
}

// Every system's tool, with and without a picture, on any system.
func TestClipboardPicture(t *testing.T) {
	pic := string(testPNG(t, 9))
	b64 := base64.StdEncoding.EncodeToString([]byte(pic)) + "\r\n"
	applePic := "«data PNGf" + strings.ToUpper(hex.EncodeToString([]byte(pic))) + "»\n"
	wayland, x11 := map[string]string{"WAYLAND_DISPLAY": "wayland-0"}, map[string]string{"DISPLAY": ":0"}
	wsl := map[string]string{"WSL_DISTRO_NAME": "Ubuntu"}
	ssh := map[string]string{"SSH_CONNECTION": "a 1 b 2"}
	type m = map[string]string
	for name, c := range map[string]struct {
		sys clipboardSystem
		why string // "" for the picture
	}{
		"wayland":              {fakeClipboard("linux", "wl-paste", wayland, m{"--list-types": "text/html\nimage/png\n", "--type image/png": pic}), ""},
		"x11":                  {fakeClipboard("linux", "xclip", x11, m{"TARGETS": "TARGETS\nimage/jpeg\n", "-t image/jpeg": pic}), ""},
		"text beside it":       {fakeClipboard("linux", "xclip", x11, m{"TARGETS": "UTF8_STRING\nimage/png\n", "-t image/png": pic}), noPicture},
		"empty":                {fakeClipboard("linux", "xclip", x11, nil), noPicture},
		"another format":       {fakeClipboard("linux", "wl-paste", wayland, m{"--list-types": "image/tiff\n"}), "The picture in the clipboard is image/tiff; PNG"},
		"too large":            {fakeClipboard("linux", "xclip", x11, m{"TARGETS": "image/png\n", "-t image/png": strings.Repeat("x", runtime.MaxPictureBytes+1)}), "larger than 33554432 bytes"},
		"no tool, wayland":     {fakeClipboard("linux", "dnf", wayland, nil), "needs wl-clipboard: sudo dnf install wl-clipboard"},
		"no tool, x11":         {fakeClipboard("linux", "apt-get", x11, nil), "needs xclip: sudo apt install xclip"},
		"no desktop":           {fakeClipboard("linux", "", nil, nil), "no desktop"},
		"ssh to linux":         {fakeClipboard("linux", "xclip", ssh, nil), "on the other computer"},
		"ssh to a mac":         {fakeClipboard("darwin", "", ssh, nil), "on the other computer"},
		"wsl":                  {fakeClipboard("linux", "powershell.exe", wsl, m{"powershell.exe": b64}), ""},
		"windows":              {fakeClipboard("windows", "", nil, m{"powershell.exe": b64}), ""},
		"windows, no picture":  {fakeClipboard("windows", "", nil, m{"powershell.exe": ""}), noPicture},
		"mac":                  {fakeClipboard("darwin", "", nil, m{"clipboard info": "«class PNGf», 90, TIFF picture, 200", "the clipboard as": applePic}), ""},
		"mac, pngpaste":        {fakeClipboard("darwin", "pngpaste", nil, m{"clipboard info": "TIFF picture, 200", "pngpaste -": pic}), ""},
		"mac, text":            {fakeClipboard("darwin", "", nil, m{"clipboard info": "«class utf8», 5, string, 5"}), noPicture},
		"mac, text beside it":  {fakeClipboard("darwin", "", nil, m{"clipboard info": "«class PNGf», 90, «class utf8», 5", "the clipboard as": applePic}), noPicture},
		"mac, a file's symbol": {fakeClipboard("darwin", "", nil, m{"clipboard info": "«class furl», 20, TIFF picture, 200", "the clipboard as": applePic}), noPicture},
	} {
		data, why := c.sys.picture(context.Background())
		if c.why == "" && (string(data) != pic || why != "") || c.why != "" && (data != nil || !strings.Contains(why, c.why)) {
			t.Errorf("%s: %d bytes, %q; want %q", name, len(data), why, c.why)
		}
	}
	for goos, want := range map[string]bool{"windows": true, "linux": false, "darwin": false} {
		if s := fakeClipboard(goos, "", nil, nil); s.pasteKey("alt+v") != want || !s.pasteKey("ctrl+v") {
			t.Errorf("%s: alt+v pastes: %v", goos, !want)
		}
	}
	if !fakeClipboard("linux", "", wsl, nil).pasteKey("alt+v") {
		t.Error("alt+v does not paste in WSL")
	}
}

// The real runner reads a program's output and stops at the limit.
func TestRunTool(t *testing.T) {
	t.Setenv("TEST_CLIPBOARD_TOOL", "100000")
	if out, err := runTool(context.Background(), 100000, os.Args[0]); err != nil || len(out) != 100000 {
		t.Errorf("%d bytes, %v", len(out), err)
	}
	if out, err := runTool(context.Background(), 99999, os.Args[0]); !errors.Is(err, errTooLarge) || out != nil {
		t.Errorf("over the limit: %d bytes, %v", len(out), err)
	}
}

// pressPaste is ctrl+v with sys's clipboard and text in it.
func pressPaste(t *testing.T, m model, sys clipboardSystem, text string) model {
	t.Helper()
	oldSys, oldText := systemClipboard, readClipboard
	defer func() { systemClipboard, readClipboard = oldSys, oldText }()
	systemClipboard, readClipboard = sys, func() (string, error) { return text, nil }
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlV})
	if cmd == nil {
		t.Fatal("ctrl+v did nothing")
	}
	return update(t, next.(model), answerOf(cmd))
}

// answerOf is the message of the one command in cmd that does something: the
// others only draw the screen again when a notice is over.
func answerOf(cmd tea.Cmd) tea.Msg {
	if cmd == nil {
		return nil
	}
	answer := make(chan tea.Msg, 1)
	var start func(tea.Cmd)
	start = func(c tea.Cmd) {
		if c == nil {
			return
		}
		switch msg := c().(type) {
		case tea.BatchMsg:
			for _, c := range msg {
				go start(c)
			}
		case exitDisarmMsg:
		default:
			select {
			case answer <- msg:
			default:
			}
		}
	}
	go start(cmd)
	return <-answer
}

func withPicture(pic []byte) clipboardSystem {
	return fakeClipboard("windows", "", nil, map[string]string{"powershell.exe": base64.StdEncoding.EncodeToString(pic)})
}

// ctrl+v puts a token in the prompt; the pictures whose tokens are still
// there are sent, and nothing is left behind.
func TestPastePictureIntoPrompt(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	var sent client.TaskSubmit
	var files []string
	status, blind := http.StatusAccepted, ""
	submits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/models":
			_, _ = w.Write([]byte(`{"provider":"p","model":"m","providers":[{"name":"p","models":["m"],"no_vision":[` + blind + `]}]}`))
		case r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/tasks"):
			submits++
			sent, files = client.TaskSubmit{}, nil
			_ = json.NewDecoder(r.Body).Decode(&sent)
			for _, n := range strings.Fields(sent.Metadata[core.MetaPastedImages]) {
				path := filepath.Join(config.PastedImagesDir(), n)
				b, err := os.ReadFile(path)
				if err != nil {
					t.Error(err)
				}
				files = append(files, string(b))
				if fi, err := os.Stat(path); err == nil && goruntime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
					t.Errorf("mode %v", fi.Mode())
				}
			}
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"task_id":"t_1"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	o := plainOpts()
	o.Client, o.AgentID, o.HistoryFile = client.New(srv.URL), "agt_1", filepath.Join(t.TempDir(), "history.jsonl")
	m := newModel(o)
	m.width, m.height = 120, 40
	one, two := testPNG(t, 9), testPNG(t, 10)

	m = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("compare  now")})
	m.input.SetCursor(len("compare "))
	m = pressPaste(t, m, withPicture(one), "")
	m = pressPaste(t, m, withPicture(two), "")
	if got := m.input.Value(); got != "compare [Image #1][Image #2] now" || m.input.Position() != len("compare [Image #1][Image #2]") {
		t.Fatalf("%q, cursor at %d", got, m.input.Position())
	}
	text := m.composedInput()
	if msg := m.submitTyped(text)(); len(files) != 2 || files[0] != string(one) || files[1] != string(two) || sent.Input != text {
		t.Errorf("sent %q with %d pictures: %#v", sent.Input, len(files), msg)
	}

	// Backspace takes the whole token, and its picture with it.
	m = update(t, m, tea.KeyMsg{Type: tea.KeyBackspace})
	if got := m.input.Value(); got != "compare [Image #1] now" {
		t.Fatalf("after backspace: %q", got)
	}
	if m.submitTyped(m.composedInput())(); len(files) != 1 || files[0] != string(one) {
		t.Errorf("sent %d pictures after one was deleted", len(files))
	}
	// What a menu puts in front of a picture leaves the token and the picture.
	front := m
	front.files = []string{"main.go"}
	front = pressKeys(t, typeText(t, pressKeys(t, front, tea.KeyMsg{Type: tea.KeyHome}), "@mai"), tea.KeyMsg{Type: tea.KeyTab})
	if got := front.composedInput(); got != "@main.go compare [Image #1] now" {
		t.Errorf("a file in front of a picture: %q", got)
	}
	if front.submitTyped(front.composedInput())(); len(files) != 1 || files[0] != string(one) {
		t.Errorf("a file in front of a picture: %d pictures sent", len(files))
	}
	if m.submitTyped("[Image #7] is text")(); len(files) != 0 || sent.Input != "[Image #7] is text" {
		t.Errorf("a typed token: %q with %d pictures", sent.Input, len(files))
	}

	// A refused submit, and a model that cannot see.
	_ = os.RemoveAll(config.PastedImagesDir())
	status = http.StatusBadRequest
	if _, ok := m.submitTyped("[Image #1]")().(turnErrMsg); !ok {
		t.Error("no error for a refused prompt")
	}
	if left, _ := os.ReadDir(config.PastedImagesDir()); len(left) != 0 {
		t.Errorf("%d files left", len(left))
	}
	status, blind = http.StatusAccepted, `"m"`
	before := submits
	msg, _ := m.submitTyped("[Image #1]")().(turnErrMsg)
	if msg.err == nil || !strings.Contains(msg.err.Error(), "the model m cannot see pictures") || submits != before {
		t.Errorf("a model without vision: %v, %d prompts sent", msg.err, submits-before)
	}
	if m.submitTyped("no picture")(); submits != before+1 {
		t.Error("a prompt without a picture was held back")
	}

	// The running turn takes text only, so the prompt waits.
	m.running, m.sessionID = true, "ses_1"
	m.queued = []string{"see [Image #1]"}
	if m.postToTurn("see [Image #1]") != nil || len(m.takeSteerable()) != 0 || len(m.queued) != 1 {
		t.Error("a picture was posted into the running turn")
	}

	// Another session's [Image #1] is another picture.
	m.recordInput("see [Image #1] here")
	if b, _ := os.ReadFile(o.HistoryFile); !strings.Contains(string(b), "see  here") {
		t.Errorf("history: %s", b)
	}
}

func TestPasteWithoutPicture(t *testing.T) {
	empty := fakeClipboard("linux", "apt-get", map[string]string{"DISPLAY": ":0"}, nil)
	m := newModel(plainOpts())
	if m = pressPaste(t, m, empty, "some text"); m.input.Value() != "some text" || m.toast != "" {
		t.Errorf("text: %q, notice %q", m.input.Value(), m.toast)
	}
	if m = pressPaste(t, m, empty, ""); m.input.Value() != "some text" || !strings.Contains(m.toast, "sudo apt install xclip") {
		t.Errorf("nothing: %q, notice %q", m.input.Value(), m.toast)
	}
	if m = pressPaste(t, m, withPicture([]byte("BM not a PNG")), ""); !strings.Contains(m.toast, "not a PNG, JPEG, GIF or WebP") {
		t.Errorf("notice %q", m.toast)
	}
	if m = pressPaste(t, m, withPicture([]byte("\x89PNG\r\n\x1a\n\x00\x00\x00\x0dIHDR\x00\x00\xea\x60\x00\x00\xea\x60")), ""); !strings.Contains(m.toast, "60000×60000") || m.input.Value() != "some text" {
		t.Errorf("notice %q", m.toast)
	}
	m.width, m.height, m.toast = 60, 30, ""
	m = pressPaste(t, m, fakeClipboard("linux", "", map[string]string{"SSH_TTY": "x"}, nil), "")
	if view := strings.Join(strings.Fields(m.View()), " "); m.toast != "" || !strings.Contains(view, "paste its full path") {
		t.Errorf("a notice wider than the window: %q, %s", m.toast, view)
	}
	o := plainOpts()
	o.RemoteServer = true
	if m = pressPaste(t, newModel(o), withPicture(testPNG(t, 9)), ""); m.input.Value() != "" || !strings.Contains(m.toast, "cannot be pasted for the server's computer") {
		t.Errorf("another server: %q, notice %q", m.input.Value(), m.toast)
	}
	m = newModel(plainOpts())
	m.enterShellMode()
	if m = pressPaste(t, m, withPicture(testPNG(t, 9)), ""); m.input.Value() != "" || m.toast == "" {
		t.Errorf("shell mode: %q, notice %q", m.input.Value(), m.toast)
	}
}
