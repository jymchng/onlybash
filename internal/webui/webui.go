// Package webui is the page of the browser UI (docs/web.md): plain HTML, CSS
// and JavaScript modules, embedded as they are. There is no build step, and
// nothing is loaded from another address.
package webui

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"
)

//go:embed dist
var dist embed.FS

// Policy is the page's Content-Security-Policy. Text of a conversation can be
// hostile: no inline script or style runs, nothing comes from or goes to
// another address, and with Trusted Types no string can become markup.
const Policy = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; connect-src 'self'; " +
	"base-uri 'none'; form-action 'none'; frame-ancestors 'none'; " +
	"require-trusted-types-for 'script'; trusted-types 'none'"

// types are written out: the types that Go knows depend on the computer.
var types = map[string]string{
	".html": "text/html; charset=utf-8",
	".css":  "text/css; charset=utf-8",
	".js":   "text/javascript; charset=utf-8",
	".svg":  "image/svg+xml",
}

type file struct {
	data       string
	mime, etag string
}

// Handler serves the page at /. It holds nothing of a conversation, so nobody
// has to be signed in to load it.
func Handler() http.Handler {
	files, _ := fs.Sub(dist, "dist") // fails only for a name that is not valid
	return handler(files)
}

func handler(fsys fs.FS) http.Handler {
	files := map[string]file{}
	_ = fs.WalkDir(fsys, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(fsys, name)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		files["/"+name] = file{string(data), types[path.Ext(name)], `"` + hex.EncodeToString(sum[:12]) + `"`}
		return nil
	})
	files["/"] = files["/index.html"]
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", Policy)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("Permissions-Policy", "camera=(), geolocation=(), microphone=()")
		f, ok := files[r.URL.Path]
		if !ok || f.mime == "" {
			http.Error(w, "There is no such page.", http.StatusNotFound)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			h.Set("Allow", "GET, HEAD")
			http.Error(w, "This page can only be read.", http.StatusMethodNotAllowed)
			return
		}
		h.Set("Content-Type", f.mime)
		h.Set("ETag", f.etag)
		// Asked for again each time, so that a new version never runs with
		// modules of the old one; what has not changed is a 304.
		h.Set("Cache-Control", "no-cache")
		http.ServeContent(w, r, "", time.Time{}, strings.NewReader(f.data))
	})
}
