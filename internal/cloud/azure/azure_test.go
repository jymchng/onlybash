package azure

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/cloud"
)

// noAzure is a home without a sign-in, on a machine that has none either:
// tests neither use nor look for real ones.
func noAzure(t *testing.T) (home string) {
	t.Helper()
	home = t.TempDir()
	for _, kv := range os.Environ() {
		if name, _, _ := strings.Cut(kv, "="); strings.HasPrefix(name, "AZURE_") || strings.HasPrefix(name, "IDENTITY_") {
			t.Setenv(name, "")
		}
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("PATH", home) // no az
	t.Setenv("AZURE_POD_IDENTITY_AUTHORITY_HOST", "http://127.0.0.1:1")
	return home
}

func wantProblem(t *testing.T, err error, words ...string) {
	t.Helper()
	var e *cloud.CredentialError
	if !errors.As(err, &e) || e.Do == "" {
		t.Fatalf("got %#v", err)
	}
	for _, w := range words {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("%q is missing: %v", w, err)
		}
	}
	if strings.Contains(err.Error(), "SECRET") {
		t.Errorf("a secret: %v", err)
	}
}

func get() (Token, error) {
	return (&Chain{Resource: "https://ai.azure.com"}).Token(context.Background())
}

func TestNoSignIn(t *testing.T) {
	noAzure(t)
	_, err := get()
	wantProblem(t, err, "no Azure sign-in", "az login")
	if Found() {
		t.Error("Found")
	}
}

type toServer struct{ srv *httptest.Server }

func (s toServer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Host = r.URL.Host
	r.URL.Host = strings.TrimPrefix(s.srv.URL, "https://")
	return s.srv.Client().Transport.RoundTrip(r)
}

func TestServicePrincipal(t *testing.T) {
	home := noAzure(t)
	status, answer, form := 200, `{"access_token":"SECRET-1","expires_in":3599,"token_type":"Bearer"}`, "client_secret=SECRET-C"
	asked := 0
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		_ = r.ParseForm()
		if r.Host != "login.microsoftonline.com" || r.URL.Path != "/tenant-1/oauth2/v2.0/token" || r.Form.Get("scope") != "https://ai.azure.com/.default" ||
			r.Form.Get("grant_type") != "client_credentials" || r.Form.Get("client_id") != "app-1" || !strings.Contains(r.Form.Encode(), form) {
			t.Errorf("%s%s %v", r.Host, r.URL.Path, r.Form)
		}
		w.WriteHeader(status)
		fmt.Fprint(w, answer)
	}))
	defer srv.Close()
	old := web
	web = &http.Client{Transport: toServer{srv}}
	defer func() { web = old }()
	t.Setenv("AZURE_CLIENT_ID", "app-1")
	t.Setenv("AZURE_CLIENT_SECRET", "SECRET-C")
	_, err := get()
	wantProblem(t, err, "AZURE_TENANT_ID")
	t.Setenv("AZURE_TENANT_ID", "tenant-1")
	c := &Chain{Resource: "https://ai.azure.com"}
	for range 3 {
		tok, err := c.Token(context.Background())
		if err != nil || tok.Value != "SECRET-1" || time.Until(tok.Expires) < 50*time.Minute {
			t.Fatalf("%q %v", tok.Value, err)
		}
		if all := fmt.Sprintf("%v %+v %#v", tok, tok, &tok) + tok.LogValue().String() + tok.Hide(tok.Value); strings.Contains(all, "SECRET") {
			t.Error(all)
		}
	}
	if asked != 1 || !Found() {
		t.Errorf("asked %d times", asked)
	}
	status, answer = 401, `{"error":"invalid_client","error_description":"AADSTS7000222: The provided client secret keys for app 'SECRET' are expired."}`
	_, err = get()
	wantProblem(t, err, "AADSTS7000222", "AZURE_CLIENT_ID")

	status, answer, form = 200, `{"access_token":"SECRET-2","expires_in":3599}`, "client_assertion=jwt"
	t.Setenv("AZURE_CLIENT_SECRET", "")
	t.Setenv("AZURE_FEDERATED_TOKEN_FILE", home+"/token")
	_ = os.WriteFile(home+"/token", []byte("jwt\n"), 0o600)
	if tok, err := get(); err != nil || tok.Value != "SECRET-2" {
		t.Errorf("%q %v", tok.Value, err)
	}
}

func TestManagedIdentity(t *testing.T) {
	noAzure(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch {
		case r.URL.Path == "/metadata/identity/oauth2/token" && r.Header.Get("Metadata") == "true" && q.Get("resource") == "https://ai.azure.com":
			fmt.Fprintf(w, `{"access_token":"vm","expires_on":"%d"}`, time.Now().Add(time.Hour).Unix())
		case r.URL.Path == "/app" && r.Header.Get("X-Identity-Header") == "SECRET-H" && q.Get("api-version") == "2019-08-01":
			fmt.Fprintf(w, `{"access_token":"app","expires_on":%d}`, time.Now().Add(time.Hour).Unix())
		default:
			w.WriteHeader(400)
		}
	}))
	defer srv.Close()
	t.Setenv("AZURE_POD_IDENTITY_AUTHORITY_HOST", srv.URL)
	if tok, err := get(); err != nil || tok.Value != "vm" || time.Until(tok.Expires) < 50*time.Minute {
		t.Errorf("%q %v %v", tok.Value, tok.Expires, err)
	}
	t.Setenv("IDENTITY_ENDPOINT", srv.URL+"/app")
	t.Setenv("IDENTITY_HEADER", "SECRET-H")
	if tok, err := get(); err != nil || tok.Value != "app" {
		t.Errorf("%q %v", tok.Value, err)
	}
	t.Setenv("AZURE_TOKEN_CREDENTIALS", "dev")
	if _, err := get(); err == nil {
		t.Error("the person wants the sign-ins of a developer only")
	}
}

func TestAzureCLI(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in is for sh")
	}
	home := noAzure(t)
	az := func(script string) {
		if err := os.WriteFile(home+"/az", []byte("#!/bin/sh\n"+script), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", home+":/usr/bin:/bin")
	ends := time.Now().Add(time.Hour)
	az(fmt.Sprintf(`[ "$*" = "account get-access-token --output json --resource https://ai.azure.com" ] && echo '{"accessToken":"SECRET-Z","expires_on":%d,"tokenType":"Bearer"}'`, ends.Unix()))
	if tok, err := get(); err != nil || tok.Value != "SECRET-Z" || tok.Source != "az login" || tok.Expires.Unix() != ends.Unix() {
		t.Errorf("%q %v", tok.Value, err)
	}
	az(fmt.Sprintf(`echo '{"accessToken":"SECRET-Z","expiresOn":"%s.123456"}'`, ends.Format("2006-01-02 15:04:05")))
	if tok, err := get(); err != nil || tok.Expires.Unix() != ends.Unix() {
		t.Errorf("%v %v", tok.Expires, err)
	}
	az(`echo "SECRET: Please run 'az login'" >&2; exit 1`)
	_, err := get()
	wantProblem(t, err, "no sign-in that works", "az login")
}
