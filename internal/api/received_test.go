package api

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/runtime"
)

func put(srv *Server, path string, data []byte, length int64) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPut, path, bytes.NewReader(data))
	r.ContentLength = length
	w := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, r)
	return w
}

// Pictures and files of a terminal on another computer, and their limits.
func TestTakesPicturesAndFiles(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	srv, _ := newTestAPI(t)
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, 9, 9))); err != nil {
		t.Fatal(err)
	}
	id := func(i int) string { return strings.Repeat(string(rune('a'+i%6)), 31) + string(rune('0'+i/6)) }
	send := func(path string, data []byte) *httptest.ResponseRecorder {
		return put(srv, path, data, int64(len(data)))
	}

	for i := range maxWaitPictures {
		for range 2 { // sent again: it is there once
			if w := send("/v1/pictures/"+id(i), b.Bytes()); w.Code != http.StatusCreated {
				t.Fatalf("%d: %d %s", i, w.Code, w.Body)
			}
		}
	}
	if w := send("/v1/pictures/"+id(20), b.Bytes()); w.Code != http.StatusConflict {
		t.Errorf("one too many: %d %s", w.Code, w.Body)
	}
	// A turn takes one, and there is room again.
	if err := os.Remove(filepath.Join(config.SentImagesDir(), id(0))); err != nil {
		t.Fatal(err)
	}
	if w := send("/v1/pictures/"+id(20), b.Bytes()); w.Code != http.StatusCreated {
		t.Errorf("room again: %d %s", w.Code, w.Body)
	}
	// Two pictures that wait can be too much together.
	if err := os.Remove(filepath.Join(config.SentImagesDir(), id(2))); err != nil {
		t.Fatal(err)
	}
	srv.received.keep(id(20), maxWaitBytes)
	if w := send("/v1/pictures/"+id(2), b.Bytes()); w.Code != http.StatusConflict {
		t.Errorf("over 64 MB: %d %s", w.Code, w.Body)
	}
	srv.received.keep(id(20), int64(b.Len()))
	for name, c := range map[string]struct {
		w    *httptest.ResponseRecorder
		want int
	}{
		"not a picture":  {send("/v1/pictures/"+id(1), []byte("text")), http.StatusUnprocessableEntity},
		"a path as name": {send("/v1/pictures/..%2f..%2fx", b.Bytes()), http.StatusBadRequest},
		"too large":      {put(srv, "/v1/files/"+id(1), nil, runtime.MaxPictureBytes+1), http.StatusRequestEntityTooLarge},
		"more than said": {put(srv, "/v1/files/"+id(1), make([]byte, runtime.MaxPictureBytes+1), 1), http.StatusRequestEntityTooLarge},
		"no length":      {put(srv, "/v1/files/"+id(1), nil, -1), http.StatusLengthRequired},
		"cut off":        {put(srv, "/v1/files/"+id(1), []byte("ab"), 1), http.StatusCreated},
	} {
		if c.w.Code != c.want {
			t.Errorf("%s: %d %s", name, c.w.Code, c.w.Body)
		}
	}

	w := send("/v1/files/"+id(2)+"?name=..%2F..%2Fplan%20%28new%29.pdf", []byte("the plan"))
	var out struct{ Path string }
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	if want := filepath.Join(config.ReceivedDir(), id(2), ".._.._plan (new).pdf"); out.Path != want {
		t.Errorf("%d %s, want %s", w.Code, w.Body, want)
	}
	if got, err := os.ReadFile(out.Path); err != nil || string(got) != "the plan" {
		t.Errorf("%q %v", got, err)
	}

	var info struct{ Capabilities []string }
	_ = json.Unmarshal(doReq(t, srv.Handler(), http.MethodGet, "/v1/runtime/info", nil, nil).Body.Bytes(), &info)
	if !slices.Contains(info.Capabilities, CapabilityFiles) {
		t.Errorf("%v", info.Capabilities)
	}
	for in, want := range map[string]string{"": "file", "..": "file", "a/b\\c:d": "a_b_c_d", "x\n\x1b[1m.txt": "x__[1m.txt", "dot. ": "dot", strings.Repeat("ä", 150) + ".pdf": strings.Repeat("ä", 98) + ".pdf"} {
		if got := receivedName(in); got != want {
			t.Errorf("%q is %q, want %q", in, got, want)
		}
	}
	// No more than a few at once, and no more than the folder may hold.
	srv.received.open = receiveAtOnce
	if w := send("/v1/files/"+id(3), []byte("x")); w.Code != http.StatusTooManyRequests {
		t.Errorf("one more at once: %d %s", w.Code, w.Body)
	}
	srv.received.open = 0
	full := filepath.Join(config.ReceivedDir(), id(4), "big")
	if err := keepReceived(full, nil); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(full, maxReceivedBytes); err != nil {
		t.Fatal(err)
	}
	if w := send("/v1/files/"+id(3), []byte("x")); w.Code != http.StatusInsufficientStorage {
		t.Errorf("over 1 GB: %d %s", w.Code, w.Body)
	}
}
