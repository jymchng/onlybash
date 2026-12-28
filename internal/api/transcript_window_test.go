package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

// putEntries creates a session whose transcript has n user entries
// "m0".."m<n-1>" and returns its id.
func putEntries(t *testing.T, h http.Handler, n int) string {
	t.Helper()
	agent := createTestAgent(t, h, fmt.Sprintf("tw%d", n))
	rec := doReq(t, h, "POST", "/v1/agents/"+agent.ID+"/sessions", map[string]any{}, nil)
	var sess core.Session
	decodeBody(t, rec, &sess)
	var es []map[string]any
	for i := 0; i < n; i++ {
		es = append(es, map[string]any{"role": "user", "content": fmt.Sprintf("m%d", i)})
	}
	if rec := doReq(t, h, "PUT", "/v1/sessions/"+sess.ID+"/transcript", map[string]any{"entries": es}, nil); rec.Code != 200 {
		t.Fatalf("put: %d %s", rec.Code, rec.Body.String())
	}
	return sess.ID
}

func windowContents(t *testing.T, body []byte) (w TranscriptWindow, contents []string) {
	t.Helper()
	if err := json.Unmarshal(body, &w); err != nil {
		t.Fatal(err)
	}
	for _, raw := range w.Entries {
		var e struct{ Content string }
		_ = json.Unmarshal(raw, &e)
		contents = append(contents, e.Content)
	}
	return w, contents
}

// PRD-049 S49-1: the transcript is sent as stored, with an ETag; a
// matching If-None-Match is a 304; a corrupt file is mended, and
// kept beside it (card #479).
func TestTranscriptBytesAndETag(t *testing.T) {
	t.Parallel()
	srv, _ := newTestAPI(t)
	h := srv.Handler()
	id := putEntries(t, h, 3)
	rec := doReq(t, h, "GET", "/v1/sessions/"+id+"/transcript", nil, nil)
	etag := rec.Header().Get("ETag")
	if rec.Code != 200 || etag == "" {
		t.Fatalf("get: %d etag %q", rec.Code, etag)
	}
	dir, _ := srv.transcriptDir(id)
	disk, _ := os.ReadFile(filepath.Join(dir, "transcript.json"))
	if rec.Body.String() != string(disk) {
		t.Fatal("body is not the stored file")
	}
	if rec := doReq(t, h, "GET", "/v1/sessions/"+id+"/transcript", nil, map[string]string{"If-None-Match": etag}); rec.Code != http.StatusNotModified {
		t.Fatalf("If-None-Match: %d", rec.Code)
	}
	_ = os.WriteFile(filepath.Join(dir, "transcript.json"), []byte(`{"entries": [`), 0o600)
	if rec := doReq(t, h, "GET", "/v1/sessions/"+id+"/transcript", nil, nil); rec.Code != http.StatusOK {
		t.Fatalf("corrupt: %d", rec.Code)
	}
	if kept, _ := os.ReadFile(filepath.Join(dir, "transcript.json.bak")); string(kept) != `{"entries": [` {
		t.Fatalf("kept: %q", kept)
	}
	_ = os.WriteFile(filepath.Join(dir, "transcript.json"), []byte(`{"entries": [`), 0o600)
	if rec := doReq(t, h, "GET", "/v1/sessions/"+id+"/transcript?tail=2", nil, nil); rec.Code != http.StatusOK {
		t.Fatalf("corrupt window: %d", rec.Code)
	}
}

// S49-2: tail and offset/limit return exactly the asked-for entries.
func TestTranscriptWindows(t *testing.T) {
	t.Parallel()
	srv, _ := newTestAPI(t)
	h := srv.Handler()
	id := putEntries(t, h, 1000)
	base := "/v1/sessions/" + id + "/transcript"
	w, got := windowContents(t, doReq(t, h, "GET", base+"?tail=3", nil, nil).Body.Bytes())
	if w.Total != 1000 || w.Offset != 997 || fmt.Sprint(got) != "[m997 m998 m999]" {
		t.Fatalf("tail: %+v %v", w, got)
	}
	w, got = windowContents(t, doReq(t, h, "GET", base+"?offset=10&limit=2", nil, nil).Body.Bytes())
	if w.Offset != 10 || fmt.Sprint(got) != "[m10 m11]" {
		t.Fatalf("window: %+v %v", w, got)
	}
	w, got = windowContents(t, doReq(t, h, "GET", base+"?tail=5000", nil, nil).Body.Bytes())
	if w.Offset != 0 || len(got) != 1000 || got[0] != "m0" {
		t.Fatalf("tail beyond: offset %d len %d", w.Offset, len(got))
	}
	if rec := doReq(t, h, "GET", base+"?tail=-1", nil, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad tail: %d", rec.Code)
	}
}
