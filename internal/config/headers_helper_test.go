package config

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/model"
)

// helperAt is a helper that prints the file at path, and counts its runs.
func helperAt(t *testing.T, text string) (h *headersHelper, write func(string), runs func() int) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the command is written for sh")
	}
	dir := t.TempDir()
	out, log := filepath.Join(dir, "out"), filepath.Join(dir, "log")
	write = func(s string) {
		if err := os.WriteFile(out, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(text)
	h = &headersHelper{command: "echo x >> '" + log + "'; cat '" + out + "'", limit: 20 * time.Second}
	return h, write, func() int { b, _ := os.ReadFile(log); return strings.Count(string(b), "x") }
}

func jwt(ends time.Duration) string {
	claims := fmt.Sprintf(`{"exp":%d}`, time.Now().Add(ends).Unix())
	return "Bearer e30." + base64.RawURLEncoding.EncodeToString([]byte(claims)) + ".sig"
}

func TestHeadersHelperRuns(t *testing.T) {
	h, write, runs := helperAt(t, `{"X-Gate":"one"}`)
	ctx := context.Background()
	want := func(value string, n int) {
		t.Helper()
		got, err := h.Headers(ctx)
		if err != nil || got["X-Gate"] != value || runs() != n {
			t.Fatalf("%v %v after %d runs, want %q after %d", got, err, runs(), value, n)
		}
	}
	want("one", 1)
	write(`{"X-Gate":"two"}`)
	want("one", 1) // not old yet
	h.at = h.at.Add(-6 * time.Minute)
	want("two", 2)
	write("broken")
	h.at = h.at.Add(-6 * time.Minute)
	want("two", 3) // the old ones stay
	want("two", 3) // and are not asked for at each request

	// A token that ends: with nothing better, no headers.
	write(`{"X-Gate":"` + jwt(time.Hour) + `"}`)
	h.at = h.at.Add(-6 * time.Minute)
	_, _ = h.Headers(ctx)
	write("broken")
	h.expires = time.Now().Add(20 * time.Second)
	want("", 5)
	want("", 5)
	h.failed = h.failed.Add(-time.Minute)
	short := jwt(20 * time.Second) // never had more time left
	write(`{"X-Gate":"` + short + `"}`)
	want(short, 6)
	want(short, 6)
}

func TestHeadersHelperRefuses(t *testing.T) {
	for _, text := range []string{"", "[]", "null", `{"X":1}`, `{"X":null}`, `{"X y":"1"}`, `{"X":"a\r\nY: b"}`, `{"authorization":"SECRET"}`,
		`{"Host":"SECRET"}`, `{"X-Api-Key":"SECRET"}`, `{"If-Match":"SECRET"}`, `{"Anthropic-Beta":"SECRET"}`} {
		h, _, _ := helperAt(t, text)
		if set, err := h.output(); err == nil || set != nil || strings.Contains(err.Error(), "SECRET") {
			t.Errorf("%s: %v %v", text, set, err)
		}
	}
	h := &headersHelper{command: "sleep 30", limit: 200 * time.Millisecond}
	if runtime.GOOS != "windows" {
		if _, err := h.output(); err == nil || !strings.Contains(err.Error(), "took over") {
			t.Errorf("%v", err)
		}
	}
}

// Through a provider: the headers go out, a refusal renews them, and the
// question itself is sent again whole.
func TestHeadersHelperRequests(t *testing.T) {
	h, write, runs := helperAt(t, `{"X-Gate":"old"}`)
	var asked atomic.Int32
	var elsewhere atomic.Bool
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { elsewhere.Store(true) }))
	defer other.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		body, _ := io.ReadAll(r.Body)
		switch {
		case !strings.Contains(string(body), "hello"):
			http.Error(w, "no question", http.StatusTeapot)
		case r.Header.Get("X-Gate") == "away":
			http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
		case r.Header.Get("X-Gate") != "new":
			http.Error(w, `{"error":{"message":"gate closed"}}`, http.StatusUnauthorized)
		default:
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"hi"},"finish_reason":"stop"}]}`)
		}
	}))
	defer srv.Close()
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(t.TempDir(), "none.json"))
	t.Setenv("ONLYBASH_MAX_RETRIES", "0")
	if err := os.WriteFile(SettingsPath(), []byte(`{"provider":"gw","customHeadersHelper":"`+strings.ReplaceAll(h.command, `"`, `\"`)+`","providers":{
		"gw":{"api":"openai","auth":"none","baseUrl":"`+srv.URL+`","model":"m"},"b":{"api":"openai","auth":"none","baseUrl":"`+srv.URL+`","model":"m"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	ask := func() error {
		p, err := model.NewFromConfig(cfg.ProviderConfig())
		if err != nil {
			t.Fatal(err)
		}
		_, err = p.Complete(context.Background(), model.Request{Messages: []model.Message{{Role: model.RoleUser, Content: "hello"}}})
		return err
	}
	if err := ask(); err == nil || asked.Load() != 1 || runs() != 2 {
		t.Fatalf("the same headers twice: %v, %d requests, %d runs", err, asked.Load(), runs())
	}
	write(`{"X-Gate":"new"}`)
	if err := ask(); err != nil || asked.Load() != 3 || runs() != 3 {
		t.Fatalf("%v, %d requests, %d runs", err, asked.Load(), runs())
	}
	if pc, err := cfg.ProviderConfigFor("b", ""); err != nil || pc.HTTPClient != nil {
		t.Errorf("another provider gets the headers: %v", err)
	}
	if pc, err := cfg.ProviderConfigFor("gw", "other"); err != nil || pc.HTTPClient == nil {
		t.Errorf("another model of it does not: %v", err)
	}
	away, _, _ := helperAt(t, `{"X-Gate":"away"}`)
	pc := cfg.ProviderConfig()
	pc.HTTPClient = model.ClientWithHeaders(away)
	p, _ := model.NewFromConfig(pc)
	if _, err := p.Complete(context.Background(), model.Request{Messages: []model.Message{{Role: model.RoleUser, Content: "hello"}}}); err == nil || elsewhere.Load() {
		t.Errorf("a redirect was followed: %v", err)
	}
}

// A path is a command of the shell, so a script needs no first line "#!"; one
// with blanks in it is started as it is.
func TestHeadersHelperPaths(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the scripts are written for sh")
	}
	for name, text := range map[string]string{
		"plain.sh":      "echo '{\"X-Gate\":\"abc\"}'\n",
		"with blank.sh": "#!/bin/sh\necho '{\"X-Gate\":\"abc\"}'\n",
	} {
		path := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(path, []byte(text), 0o700); err != nil {
			t.Fatal(err)
		}
		h := &headersHelper{command: path, limit: 20 * time.Second}
		if got, err := h.Headers(t.Context()); err != nil || got["X-Gate"] != "abc" {
			t.Errorf("%s: %v %v", name, got, err)
		}
	}
}
