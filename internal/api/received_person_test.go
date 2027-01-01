package api

import (
	"bytes"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
)

// proxied is a host that answers everything with 201.
type proxied struct{ RemoteHosts }

func (proxied) Proxy(w http.ResponseWriter, _ *http.Request, _, _ string) {
	w.WriteHeader(http.StatusCreated)
}

// A program that an agent started sends nothing, here or through this daemon
// to another computer.
func TestOnlyAPersonSendsFiles(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	srv, _ := newTestAPI(t)
	srv.SetRemoteHosts(proxied{})
	id := strings.Repeat("c", 32)
	for why, want := range map[string]int{"": http.StatusCreated, FromCommand: http.StatusForbidden, FromHidden: http.StatusForbidden} {
		srv.SetPersonCheck(func(*http.Request) string { return why })
		for _, p := range []string{"/v1/files/" + id, "/v1/remote/hosts/gpu/v1/files/" + id, "/v1/remote/hosts/gpu/v1/pictures/" + id, "/v1/remote/hosts/gpu/v1//files/" + id, "/v1/remote/hosts/gpu/v1/x/../files/" + id} {
			if w := put(srv, p, []byte("x"), 1); w.Code != want {
				t.Errorf("%q %s: %d %s, want %d", why, p, w.Code, w.Body, want)
			}
		}
		if w := put(srv, "/v1/pictures/"+id, []byte("x"), 1); (w.Code == http.StatusForbidden) != (why != "") {
			t.Errorf("%q, a picture: %d %s", why, w.Code, w.Body)
		}
		if w := doReq(t, srv.Handler(), http.MethodGet, "/v1/remote/hosts/gpu/v1/sessions", nil, nil); w.Code != http.StatusCreated {
			t.Errorf("%q, something else there: %d", why, w.Code)
		}
	}
	srv.SetPersonCheck(nil)
	r := httptest.NewRequest(http.MethodPut, "/v1/files/"+id, strings.NewReader("x"))
	r.Header.Set(core.ProgramHeader, "1") // as another computer's daemon says it
	w := httptest.NewRecorder()
	if srv.Handler().ServeHTTP(w, r); w.Code != http.StatusForbidden {
		t.Errorf("from a program on another computer: %d %s", w.Code, w.Body)
	}
}

// The folder holds so many files and no more; one that is sent again is no
// other one.
func TestReceivedFilesAreCounted(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	srv, _ := newTestAPI(t)
	id := strings.Repeat("a", 32)
	if w := put(srv, "/v1/files/"+id+"?name=x", nil, 0); w.Code != http.StatusCreated {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	for i := range 1999 {
		if err := os.WriteFile(filepath.Join(config.ReceivedDir(), id, strconv.Itoa(i)), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if w := put(srv, "/v1/files/"+id+"?name=x", nil, 0); w.Code != http.StatusCreated {
		t.Errorf("the same one again: %d %s", w.Code, w.Body)
	}
	if w := put(srv, "/v1/files/"+id+"?name=y", nil, 0); w.Code != http.StatusInsufficientStorage || !strings.Contains(w.Body.String(), "2000 received files") {
		t.Errorf("one too many: %d %s", w.Code, w.Body)
	}
}

// An hour after it came a picture goes, but not when its prompt is there and
// waits for its turn.
func TestAPictureWaitsForItsTurn(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	srv, _ := newTestAPI(t)
	agent := createTestAgent(t, srv.Handler(), "a")
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, 9, 9))); err != nil {
		t.Fatal(err)
	}
	queued, alone := strings.Repeat("a", 32), strings.Repeat("b", 32)
	send := func(name string) {
		t.Helper()
		if w := put(srv, "/v1/pictures/"+name, b.Bytes(), int64(b.Len())); w.Code != http.StatusCreated {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
	}
	send(queued)
	send(alone)
	if w := doReq(t, srv.Handler(), http.MethodPost, "/v1/agents/"+agent.ID+"/tasks", map[string]any{"input": "look", "metadata": map[string]string{core.MetaPastedImages: queued}}, nil); w.Code != http.StatusAccepted {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	for name, p := range srv.received.pictures {
		p.at = time.Now().Add(-2 * time.Hour)
		srv.received.pictures[name] = p
	}
	send(strings.Repeat("c", 32))
	for name, want := range map[string]bool{queued: true, alone: false} {
		if _, err := os.Stat(filepath.Join(config.SentImagesDir(), name)); (err == nil) != want {
			t.Errorf("%s: %v, want it there: %v", name, err, want)
		}
	}
}
