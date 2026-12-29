package update

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// Card #501: on Windows the second update failed as long as a terminal or the
// daemon from before the first one was open: `.old` was its program, and a
// running program can neither be deleted nor replaced.
func TestUpdateAgainWhileOldProgramsRun(t *testing.T) {
	if os.Getenv("ONLYBASH_TEST_OLD_PROGRAM") != "" {
		_, _ = io.Copy(io.Discard, os.Stdin) // until the test is over
		return
	}
	self, err := os.ReadFile(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	exe := filepath.Join(dir, "onlybash.exe")
	if err := os.WriteFile(exe, self, 0o755); err != nil {
		t.Fatal(err)
	}
	for n := range 3 {
		cmd := exec.Command(exe, "-test.run=^TestUpdateAgainWhileOldProgramsRun$")
		cmd.Env = append(os.Environ(), "ONLYBASH_TEST_OLD_PROGRAM=1")
		in, err := cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = in.Close(); _ = cmd.Wait() })
		if err := replaceAs(exe, self, true); err != nil {
			t.Fatalf("update %d with the older programs running: %v", n+1, err)
		}
	}
	if runtime.GOOS == "windows" {
		if left, _ := filepath.Glob(exe + ".old*"); len(left) != 3 {
			t.Errorf("three programs run, moved aside: %v", left)
		}
	}
}

// A line that is slow is no reason to give up, one that is silent is.
func TestSlowAndSilentDownloads(t *testing.T) {
	defer func(d time.Duration) { stall = d }(stall)
	stall = 300 * time.Millisecond
	silent := make(chan struct{})
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/no-answer" {
			<-silent
			return
		}
		for range 10 {
			_, _ = io.WriteString(w, "x")
			w.(http.Flusher).Flush()
			time.Sleep(60 * time.Millisecond)
		}
		if r.URL.Path == "/stops" {
			<-silent
		}
	}))
	defer ts.Close()
	defer close(silent)
	if b, err := download(context.Background(), ts.URL+"/slow"); err != nil || len(b) != 10 {
		t.Errorf("a slow download: %d bytes, %v", len(b), err)
	}
	for _, p := range []string{"/no-answer", "/stops"} {
		_, err := download(context.Background(), ts.URL+p)
		if err == nil || !strings.Contains(err.Error(), "has sent nothing for") || !strings.Contains(err.Error(), "nothing was changed. Try again") {
			t.Errorf("%s: %v", p, err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(20*time.Millisecond, cancel)
	if _, err := download(ctx, ts.URL+"/no-answer"); err == nil || strings.Contains(err.Error(), "has sent nothing") {
		t.Errorf("stopped by hand: %v", err)
	}
}
