package remote

import (
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/auth"
	"github.com/jymchng/onlybash/internal/config"
)

// A host with a certificate of a private authority: the reason names the
// setting, and with it the host answers, also for the proxy's transport.
func TestHostOfAPrivateAuthority(t *testing.T) {
	ts := infoServer(t, true, "tok", current)
	other := infoServer(t, true, "tok", current)
	file := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(file, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: ts.Certificate().Raw}), 0o600); err != nil {
		t.Fatal(err)
	}
	empty := filepath.Join(t.TempDir(), "none.pem")
	if err := os.WriteFile(empty, []byte("no certificate"), 0o600); err != nil {
		t.Fatal(err)
	}
	// The certificate is for 127.0.0.1 and example.com only.
	elsewhere := strings.Replace(other.URL, "127.0.0.1", "localhost", 1)
	r := reg(map[string]config.RemoteHost{
		"plain":     {URL: ts.URL, Token: "tok"},
		"box":       {URL: ts.URL, Token: "tok", CAFile: file},
		"elsewhere": {URL: elsewhere, Token: "tok", CAFile: file},
		"missing":   {URL: ts.URL, Token: "tok", CAFile: file + "x"},
		"empty":     {URL: ts.URL, Token: "tok", CAFile: empty},
	}, "")
	t.Cleanup(r.Close)
	for name, why := range map[string]string{"plain": "unknown authority (set caFile)", "elsewhere": "not localhost", "missing": "caFile: open", "empty": "holds no PEM certificate"} {
		if chk := r.Check(t.Context(), name, true); chk.Usable() || !strings.Contains(chk.Reason, why) {
			t.Errorf("%s: %+v", name, chk)
		}
	}
	if chk := r.Check(t.Context(), "box", true); !chk.Usable() {
		t.Fatalf("with caFile: %+v", chk)
	}
	tr, err := r.HTTPTransport(t.Context(), "box")
	if err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, ts.URL, http.NoBody)
	resp, err := tr.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
}

// A token that has expired is said to be refused, and the next one that
// `onlybash remote login` stores is used without a restart.
func TestExpiredTokenOfAHost(t *testing.T) {
	good := "first"
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+good {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"version":"v9","api_version":1,"machine_id":"m-b","capabilities":["sessions","events.stream"]}`))
	}))
	t.Cleanup(ts.Close)
	dir := t.TempDir()
	login := func(key string) {
		if err := auth.NewStore(dir).Put(AuthKey("box"), auth.Credential{Type: "remote", Key: key}); err != nil {
			t.Fatal(err)
		}
	}
	login("first")
	r := reg(map[string]config.RemoteHost{"box": {URL: ts.URL}}, dir)
	t.Cleanup(r.Close)
	if chk := r.Check(t.Context(), "box", false); !chk.Usable() {
		t.Fatalf("%+v", chk)
	}
	good = "second"
	chk := r.Check(t.Context(), "box", true)
	if chk.Status != StatusUnauthorized || !strings.Contains(chk.Reason, "refused the token") {
		t.Fatalf("expired: %+v", chk)
	}
	login("second")
	if chk := r.Check(t.Context(), "box", false); !chk.Usable() {
		t.Fatalf("the new token is not used: %+v", chk)
	}
}
