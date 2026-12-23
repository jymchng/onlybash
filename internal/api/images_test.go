package api

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

// PRD-073: a copied transcript brings the images it shows, and a session
// that is deleted takes its copies with it.
func TestCopiedTranscriptBringsImages(t *testing.T) {
	srv, _ := newTestAPI(t)
	h := srv.Handler()
	from, to := putEntries(t, h, 1), putEntries(t, h, 2)
	var pic bytes.Buffer
	_ = png.Encode(&pic, image.NewGray(image.Rect(0, 0, 3, 3)))
	sum := sha256.Sum256(pic.Bytes())
	name := hex.EncodeToString(sum[:])
	at := func(id string) string { return filepath.Join(srv.deps.Config.DataDir, "sessions", id, "images", name) }
	_ = os.MkdirAll(filepath.Dir(at(from)), 0o700)
	if err := os.WriteFile(at(from), pic.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	body := map[string]any{"images_from": from, "entries": []map[string]any{{"role": "tool", "content": "{}",
		"images": []map[string]any{{"sha256": name, "media_type": "image/png", "width": 3, "height": 3, "bytes": pic.Len()}}}}}
	if rec := doReq(t, h, "PUT", "/v1/sessions/"+to+"/transcript", body, nil); rec.Code != 200 {
		t.Fatalf("put: %d %s", rec.Code, rec.Body)
	}
	if got, _ := os.ReadFile(at(to)); !bytes.Equal(got, pic.Bytes()) {
		t.Errorf("not copied: %d bytes", len(got))
	}
	body["images_from"] = core.NewID("ses_")
	if rec := doReq(t, h, "PUT", "/v1/sessions/"+to+"/transcript", body, nil); rec.Code != 404 {
		t.Errorf("an unknown session: %d", rec.Code)
	}
	if rec := doReq(t, h, "DELETE", "/v1/sessions/"+to, nil, nil); rec.Code != 204 {
		t.Fatalf("delete: %d", rec.Code)
	}
	if _, err := os.Stat(filepath.Dir(at(to))); !os.IsNotExist(err) {
		t.Errorf("the copies of a deleted session are still there: %v", err)
	}
}
