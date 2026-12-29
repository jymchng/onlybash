package webui

import (
	"io/fs"
	"math"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func get(t *testing.T, method, target string, header ...string) *http.Response {
	t.Helper()
	r := httptest.NewRequest(method, target, nil)
	for i := 0; i+1 < len(header); i += 2 {
		r.Header.Set(header[i], header[i+1])
	}
	w := httptest.NewRecorder()
	Handler().ServeHTTP(w, r)
	return w.Result()
}

// pageFiles is every served file by its name.
func pageFiles(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := fs.WalkDir(dist, "dist", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(dist, name)
		out[strings.TrimPrefix(name, "dist/")] = string(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestHeaders(t *testing.T) {
	t.Parallel()
	for _, target := range []string{"/", "/index.html", "/app.js", "/app.css", "/icon.svg", "/nothing", "/../webui.go"} {
		res := get(t, "GET", target)
		csp := res.Header.Get("Content-Security-Policy")
		for _, want := range []string{"default-src 'none'", "script-src 'self'", "style-src 'self'", "connect-src 'self'", "base-uri 'none'",
			"form-action 'none'", "frame-ancestors 'none'", "require-trusted-types-for 'script'", "trusted-types 'none'"} {
			if !strings.Contains(csp+";", want+";") {
				t.Errorf("%s: the policy lacks %q: %s", target, want, csp)
			}
		}
		if strings.Contains(csp, "unsafe") || strings.Contains(csp, "http") || strings.Contains(csp, "*") {
			t.Errorf("%s: %s", target, csp)
		}
		for name, want := range map[string]string{"X-Content-Type-Options": "nosniff", "Referrer-Policy": "no-referrer", "X-Frame-Options": "DENY"} {
			if res.Header.Get(name) != want {
				t.Errorf("%s: %s is %q", target, name, res.Header.Get(name))
			}
		}
	}
}

func TestServesItsFilesOnly(t *testing.T) {
	t.Parallel()
	for target, mime := range map[string]string{"/": "text/html; charset=utf-8", "/app.js": "text/javascript; charset=utf-8", "/app.css": "text/css; charset=utf-8", "/icon.svg": "image/svg+xml"} {
		res := get(t, "GET", target)
		if res.StatusCode != 200 || res.Header.Get("Content-Type") != mime || res.Header.Get("Cache-Control") != "no-cache" {
			t.Errorf("%s: %s %v", target, res.Status, res.Header)
		}
		if again := get(t, "GET", target, "If-None-Match", res.Header.Get("ETag")); again.StatusCode != http.StatusNotModified {
			t.Errorf("%s again: %s", target, again.Status)
		}
	}
	for _, target := range []string{"/nothing", "/dist/app.js", "/v1/sessions", "/web/me", "/webui.go"} {
		if res := get(t, "GET", target); res.StatusCode != http.StatusNotFound {
			t.Errorf("%s: %s", target, res.Status)
		}
	}
	if res := get(t, "POST", "/"); res.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("POST: %s", res.Status)
	}
}

// Nothing is loaded from elsewhere, nothing is inline, and no text can become
// markup: the browser refuses it by the policy, and it is not tried either.
func TestFilesKeepThePolicy(t *testing.T) {
	t.Parallel()
	files := pageFiles(t)
	address := regexp.MustCompile(`(?i)(https?:)?//[a-z0-9-]+(\.[a-z0-9-]+)+[^\s"'<>]*`)
	sinks := regexp.MustCompile(`innerHTML|outerHTML|insertAdjacentHTML|document\.write|DOMParser|setHTMLUnsafe|createContextualFragment|srcdoc|\beval\(|new Function|setTimeout\(\s*['"]|javascript:|importScripts|new Worker|serviceWorker`)
	refs := regexp.MustCompile(`(?:src|href)="([^"]*)"|(?:from|import)\s*\(?'([^']*)'`)
	for name, text := range files {
		for _, a := range address.FindAllString(text, -1) {
			if a != "http://www.w3.org/2000/svg" { // a name, not an address
				t.Errorf("%s: another address: %s", name, a)
			}
		}
		if m := sinks.FindString(text); m != "" {
			t.Errorf("%s: %s", name, m)
		}
		if types[path.Ext(name)] == "" {
			t.Errorf("%s: no type for it", name)
		}
		for _, m := range refs.FindAllStringSubmatch(text, -1) {
			if ref := m[1] + m[2]; !strings.HasPrefix(ref, "#") && files[strings.TrimPrefix(ref, "./")] == "" {
				t.Errorf("%s: %q is not here", name, ref)
			}
		}
	}
	page := files["index.html"]
	if m := regexp.MustCompile(`(?i)<style|\sstyle=|\son[a-z]+=|<script>|<base|<iframe|<meta http-equiv`).FindString(page); m != "" {
		t.Errorf("index.html: inline: %s", m)
	}
	for _, want := range []string{`<html lang="en">`, `name="viewport"`, `<title>`, `<main`, `role="status"`} {
		if !strings.Contains(page, want) {
			t.Errorf("index.html lacks %s", want)
		}
	}
	if strings.Contains(page, "user-scalable") || strings.Contains(page, "maximum-scale") {
		t.Error("the page must not forbid zooming")
	}
}

// Text has a contrast of 4.5:1 on each background it stands on, and the edge
// of a control 3:1, dark and light.
func TestContrast(t *testing.T) {
	t.Parallel()
	css := pageFiles(t)["app.css"]
	block := func(from string) map[string]string {
		_, rest, _ := strings.Cut(css, from)
		rest, _, _ = strings.Cut(rest, "}")
		out := map[string]string{}
		for _, m := range regexp.MustCompile(`--([a-z-]+):\s*(#[0-9a-f]{6})`).FindAllStringSubmatch(rest, -1) {
			out[m[1]] = m[2]
		}
		return out
	}
	light := func(hex string) float64 {
		l := 0.0
		for i, weight := range []float64{0.2126, 0.7152, 0.0722} {
			n, err := strconv.ParseUint(hex[1+2*i:3+2*i], 16, 8)
			if err != nil {
				t.Fatal(err)
			}
			c := float64(n) / 255
			if c <= 0.04045 {
				c /= 12.92
			} else {
				c = math.Pow((c+0.055)/1.055, 2.4)
			}
			l += weight * c
		}
		return l
	}
	for theme, from := range map[string]string{"dark": ":root {", "light": "(prefers-color-scheme: light)"} {
		colours := block(from)
		check := func(least float64, on string, names ...string) {
			for _, name := range names {
				if colours[name] == "" || colours[on] == "" {
					t.Errorf("%s: no colour %s or %s", theme, name, on)
					continue
				}
				a, b := light(colours[name]), light(colours[on])
				if ratio := (max(a, b) + 0.05) / (min(a, b) + 0.05); ratio < least {
					t.Errorf("%s: %s on %s is %.2f:1, less than %.1f", theme, name, on, ratio, least)
				}
			}
		}
		check(4.5, "bg", "text", "dim", "accent", "good", "warn", "bad")
		check(4.5, "raised", "text", "dim", "accent", "good", "warn", "bad")
		check(4.5, "said", "text", "dim")
		check(4.5, "accent", "on-accent")
		check(3, "bg", "edge", "accent")
		check(3, "raised", "edge")
	}
}

// The modules' own tests, for which a small stand-in for a document is enough.
func TestModules(t *testing.T) {
	t.Parallel()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	tests, _ := filepath.Glob("testdata/*.test.mjs")
	if len(tests) == 0 {
		t.Fatal("no tests of the modules")
	}
	if out, err := exec.Command(node, append([]string{"--test"}, tests...)...).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

// Every module is asked for at once, not each after the one that names it: on
// a slow connection each step costs as much as the whole page.
func TestModulesArePreloaded(t *testing.T) {
	page, err := dist.ReadFile("dist/index.html")
	if err != nil {
		t.Fatal(err)
	}
	list, err := fs.Glob(dist, "dist/*.js")
	if err != nil || len(list) < 5 {
		t.Fatal(list, err)
	}
	for _, f := range list {
		name := path.Base(f)
		if name != "boot.js" && !strings.Contains(string(page), `<link rel="modulepreload" href="`+name+`">`) {
			t.Errorf("%s is not preloaded", name)
		}
	}
}
