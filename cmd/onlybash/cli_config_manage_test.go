package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func configHome(t *testing.T) (home, project string) {
	t.Helper()
	home, project = t.TempDir(), t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	for _, k := range []string{"ONLYBASH_PROVIDER", "ONLYBASH_MODEL", "ONLYBASH_BASE_URL", "ONLYBASH_API_KEY", "ANTHROPIC_BASE_URL", "ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "ANTHROPIC_MODEL"} {
		t.Setenv(k, "")
	}
	t.Chdir(project)
	return home, project
}

// config set refuses invalid values before writing; scopes pick the file;
// get shows the value in effect and what it overrides.
func TestCLIConfigSetGetScopes(t *testing.T) {
	home, project := configHome(t)
	for _, bad := range [][]string{
		{"providers.x.api", "opnai"},
		{"permissions.defaultMode", "yolo"},
		{"providers.x.auth", "nope"},
		{"mode", "wild"},
	} {
		code, _, errOut := run("config", "set", bad[0], bad[1])
		if code == exitOK || !strings.Contains(errOut, "is not valid") || !strings.Contains(errOut, "nothing written") {
			t.Fatalf("set %v: %d %q", bad, code, errOut)
		}
	}
	if _, err := os.Stat(filepath.Join(home, "settings.json")); err == nil {
		t.Fatal("an invalid set wrote the file")
	}
	if code, _, errOut := run("config", "set", "model", "user-model"); code != exitOK {
		t.Fatal(errOut)
	}
	if code, out, errOut := run("config", "set", "--local", "model", "local-model"); code != exitOK || !strings.Contains(out, filepath.Join(".onlybash", "settings.local.json")) {
		t.Fatalf("%d %q %q", code, out, errOut)
	}
	if _, err := os.Stat(filepath.Join(project, ".onlybash", "settings.local.json")); err != nil {
		t.Fatal(err)
	}
	code, out, _ := run("config", "get", "model")
	if code != exitOK || !strings.HasPrefix(out, "local-model\n") || !strings.Contains(out, "overrides "+filepath.Join(home, "settings.json")+": user-model") {
		t.Fatalf("get:\n%s", out)
	}
	run("config", "set", "providers.gw.apiKey", "sk-secret")
	if _, out, _ := run("config", "get", "providers.gw"); strings.Contains(out, "sk-secret") {
		t.Fatalf("get printed the key:\n%s", out)
	}
	if code, _, _ := run("config", "unset", "--local", "model"); code != exitOK {
		t.Fatal("unset --local")
	}
	if _, out, _ := run("config", "get", "model"); !strings.HasPrefix(out, "user-model\n") {
		t.Fatalf("after unset:\n%s", out)
	}
}

// config check names the file and the bad value in a hand-edited file.
func TestCLIConfigCheck(t *testing.T) {
	home, _ := configHome(t)
	os.WriteFile(filepath.Join(home, "settings.json"), []byte(`{"providers":{"gw":{"api":"opnai","baseUrl":"localhost:4000"}}}`), 0o600)
	code, out, _ := run("config", "check")
	if code == exitOK || !strings.Contains(out, "✗ "+filepath.Join(home, "settings.json")) || !strings.Contains(out, `providers.gw.api: "opnai"`) || !strings.Contains(out, "providers.gw.baseUrl") {
		t.Fatalf("check:\n%s", out)
	}
	os.WriteFile(filepath.Join(home, "settings.json"), []byte(`{"provider":"gw","providers":{"gw":{"api":"anthropic","baseUrl":"http://localhost:4000","auth":"none"}}}`), 0o600)
	if code, out, _ := run("config", "check"); code != exitOK || !strings.Contains(out, "✓ provider gw") || !strings.Contains(out, "ready") {
		t.Fatalf("check ok:\n%s", out)
	}
}

// add-provider defines a provider in one step and lists its models.
func TestCLIConfigAddProvider(t *testing.T) {
	home, _ := configHome(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/models") {
			http.NotFound(w, r)
			return
		}
		io.WriteString(w, `{"data":[{"id":"gpt-6-luna"},{"id":"other"}]}`)
	}))
	defer srv.Close()
	code, out, errOut := run("config", "add-provider", "gw", "--api", "anthropic", "--base-url", srv.URL, "--auth", "none", "--use")
	if code != exitOK || !strings.Contains(out, "added provider gw") || !strings.Contains(out, "gw is now the active provider") || !strings.Contains(out, "✓ models: gpt-6-luna, other") {
		t.Fatalf("%d\n%s\n%s", code, out, errOut)
	}
	b, _ := os.ReadFile(filepath.Join(home, "settings.json"))
	for _, want := range []string{`"provider": "gw"`, `"auth": "none"`, `"discoverModels": true`} {
		if !strings.Contains(string(b), want) {
			t.Fatalf("missing %s in\n%s", want, b)
		}
	}
	if code, _, errOut := run("config", "add-provider", "bad", "--api", "grpc", "--base-url", srv.URL); code == exitOK || !strings.Contains(errOut, "is not valid") {
		t.Fatalf("bad api: %d %q", code, errOut)
	}
}
