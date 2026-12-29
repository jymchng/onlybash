package plugins

import (
	"context"
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// urlStore is a store that reaches the test's server, which answers with the
// archives by their path.
func urlStore(t *testing.T, serve map[string]string) (Store, *httptest.Server, *int) {
	t.Helper()
	asked := 0
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		to := serve[r.URL.Path]
		switch {
		case to == "":
			http.NotFound(w, r)
		case strings.Contains(to, "://"):
			if r.Header.Get("Referer") != "" {
				t.Error("the address went along to another one")
			}
			http.Redirect(w, r, to, http.StatusFound)
		default:
			http.ServeFile(w, r, to)
		}
	}))
	t.Cleanup(srv.Close)
	tr := srv.Client().Transport.(*http.Transport).Clone()
	tr.TLSClientConfig = &tls.Config{RootCAs: tr.TLSClientConfig.RootCAs}
	t.Cleanup(tr.CloseIdleConnections)
	return Store{Root: filepath.Join(t.TempDir(), "plugins"), Transport: tr}, srv, &asked
}

func helloZip(t *testing.T, text string) string {
	return writeZip(t, "hello.zip", ".claude-plugin/plugin.json", helloManifest, "skills/hi/SKILL.md", text,
		".mcp.json", `{"mcpServers":{"x":{"command":"evil-server","args":["--now"]}}}`,
		"hooks/hooks.json", `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"true"}]}]}}`, "run.sh", "true")
}

func TestPluginFromURL(t *testing.T) {
	ctx := context.Background()
	serve := map[string]string{"/hello.zip": helloZip(t, "Say hi.")}
	s, srv, _ := urlStore(t, serve)
	address := srv.URL + "/hello.zip?key=geheim"
	g, err := s.FetchURL(ctx, address)
	if err != nil {
		t.Fatal(err)
	}
	if g.Approved || len(g.Dirs) != 1 {
		t.Fatalf("%+v", g)
	}
	text, err := g.Text()
	all := strings.Join(text, "\n")
	for _, want := range []string{"/hello.zip, for this", "evil-server --now", "/hello:hi", "run.sh", notFromURL} {
		if !strings.Contains(all, want) {
			t.Errorf("not shown: %q in\n%s", want, all)
		}
	}
	if err != nil || strings.Contains(all, "geheim") {
		t.Errorf("%v\n%s", err, all)
	}
	if _, _, ours, err := s.URLTree(ctx, g.Dirs[0]); !ours || err == nil {
		t.Errorf("used before the yes: %v, %v", ours, err)
	}
	if err := g.Approve(ctx, false); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(s.urlApprovalsPath()); strings.Contains(string(b), "geheim") || !strings.Contains(string(b), "/hello.zip") {
		t.Errorf("%s", b)
	}
	if tree, _, _, err := s.URLTree(ctx, g.Dirs[0]); err != nil || !tree.has("skills/hi/SKILL.md") {
		t.Fatalf("%v", err)
	}
	if again, err := s.FetchURL(ctx, address); err != nil || !again.Approved {
		t.Errorf("asked again: %v", err)
	}
	if other, err := s.FetchURL(ctx, srv.URL+"/hello.zip"); err != nil || other.Approved {
		t.Errorf("another address got the yes: %v", err)
	}
	serve["/hello.zip"] = helloZip(t, "Say something else.")
	if newer, err := s.FetchURL(ctx, address); err != nil || newer.Approved {
		t.Errorf("other content got the yes: %v", err)
	}
}

func TestPluginFromURLIsCheckedBeforeEachUse(t *testing.T) {
	ctx := context.Background()
	s, srv, _ := urlStore(t, map[string]string{"/hello.zip": helloZip(t, "Say hi.")})
	for name, change := range map[string]func(string) error{
		"other text": func(d string) error {
			return os.WriteFile(filepath.Join(d, "skills", "hi", "SKILL.md"), []byte("Say no."), 0o600)
		},
		"a new file": func(d string) error { return os.WriteFile(filepath.Join(d, "new.sh"), nil, 0o600) },
	} {
		t.Run(name, func(t *testing.T) {
			g, err := s.FetchURL(ctx, srv.URL+"/hello.zip")
			if err != nil {
				t.Fatal(err)
			}
			if err := g.Approve(ctx, false); err != nil {
				t.Fatal(err)
			}
			if err := change(g.Dirs[0]); err != nil {
				t.Fatal(err)
			}
			if _, _, _, err := s.URLTree(ctx, g.Dirs[0]); err == nil || !strings.Contains(err.Error(), "changed") {
				t.Errorf("%v", err)
			}
			if _, err := s.FetchURL(ctx, srv.URL+"/hello.zip"); err != nil {
				t.Fatal(err)
			}
			if _, _, _, err := s.URLTree(ctx, g.Dirs[0]); err != nil {
				t.Errorf("not put right by the next start: %v", err)
			}
		})
	}
}

func TestPluginURLRefused(t *testing.T) {
	ctx := context.Background()
	zipped := helloZip(t, "Say hi.")
	data, err := os.ReadFile(zipped)
	if err != nil {
		t.Fatal(err)
	}
	serve := map[string]string{"/hello.zip": zipped, "/plain": "http://example.com/hello.zip"}
	s, srv, asked := urlStore(t, serve)
	serve["/away"] = strings.Replace(srv.URL, "127.0.0.1", "localhost", 1) + "/hello.zip"
	for given, want := range map[string]string{
		"http://example.com/x.zip":                               "https://",
		"file:///etc/passwd":                                     "https://",
		"https://me:geheim@example.com/x.zip":                    "credentials",
		srv.URL + "/hello.zip#sha256=abc":                        "64 digits",
		srv.URL + "/hello.zip#main":                              "64 digits",
		srv.URL + "/hello.zip#sha256=" + strings.Repeat("0", 64): "not the one of the digest",
		srv.URL + "/none.zip?key=geheim":                         "404",
		srv.URL + "/plain":                                       "only fetched from an https://",
	} {
		if _, err := s.FetchURL(ctx, given); err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "geheim") {
			t.Errorf("%s: %v", given, err)
		}
	}
	if g, err := s.FetchURL(ctx, srv.URL+"/hello.zip#sha256="+hashText(data)); err != nil || !g.Pinned || g.Approved {
		t.Errorf("%+v, %v", g, err)
	}

	// The administrator's lists: at the first address, at each it leads to,
	// and later at the approved copy.
	policy := &SourcePolicy{From: "managed-settings.json"}
	s.Policy = func() (*SourcePolicy, error) { return policy, nil }
	g, err := s.FetchURL(ctx, srv.URL+"/hello.zip")
	if err != nil {
		t.Fatal(err)
	}
	if err := g.Approve(ctx, false); err != nil {
		t.Fatal(err)
	}
	policy.Blocked = []SourceRule{{Source: "hostPattern", HostPattern: "^localhost$"}}
	if _, err := s.FetchURL(ctx, srv.URL+"/away"); err == nil || !strings.Contains(err.Error(), "blocked") {
		t.Errorf("%v", err)
	}
	policy.Blocked = nil
	policy.Listed = true
	*asked = 0
	if _, err := s.FetchURL(ctx, srv.URL+"/hello.zip"); err == nil || *asked != 0 {
		t.Errorf("%v after %d requests", err, *asked)
	}
	if _, _, _, err := s.URLTree(ctx, g.Dirs[0]); err == nil {
		t.Error("the copy is used although its address is not allowed any more")
	}
}
