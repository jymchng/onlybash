package google

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/cloud"
)

// noGoogle is a home without credentials, on a machine that has none either:
// tests neither use nor look for real ones.
func noGoogle(t *testing.T) (home string) {
	t.Helper()
	home = t.TempDir()
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		for _, p := range []string{"GOOGLE_", "GCLOUD_", "CLOUDSDK_", "GCE_", "ANTHROPIC_VERTEX", "ONLYBASH_GOOGLE"} {
			if strings.HasPrefix(name, p) {
				t.Setenv(name, "")
			}
		}
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("APPDATA", home+"/.config")
	t.Setenv("NO_GCE_CHECK", "true")
	return home
}

func login(t *testing.T, home string, v any) {
	t.Helper()
	b, _ := json.Marshal(v)
	path := home + "/.config/gcloud/application_default_credentials.json"
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

// service is a token service. Its certificate is not Google's, so that the
// addresses are those of the test: the client is the test's.
func service(t *testing.T, h http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewTLSServer(h)
	old := client
	client = &http.Client{CheckRedirect: noRedirect, Transport: toServer{srv}}
	t.Cleanup(func() { client = old; srv.Close() })
	return srv
}

// toServer sends every request to the stand-in, whatever its host.
type toServer struct{ srv *httptest.Server }

func (s toServer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Host = r.URL.Host
	r.URL.Host = strings.TrimPrefix(s.srv.URL, "https://")
	r.URL.Scheme = "https"
	return s.srv.Client().Transport.RoundTrip(r)
}

func wantProblem(t *testing.T, err error, signIn bool, words ...string) {
	t.Helper()
	var e *cloud.CredentialError
	if !errors.As(err, &e) || e.Do == "" || e.SignIn != signIn {
		t.Fatalf("got %#v", err)
	}
	for _, w := range words {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("%q is missing: %v", w, err)
		}
	}
	if strings.Contains(err.Error(), "SECRET") || strings.Contains(err.Error(), "ya29") {
		t.Errorf("a secret: %v", err)
	}
}

func get(t *testing.T) (Token, error) {
	t.Helper()
	return (&Chain{}).Token(context.Background())
}

func TestOwnSignIn(t *testing.T) {
	home := noGoogle(t)
	_, err := get(t)
	wantProblem(t, err, true, "no Google credentials", "gcloud auth application-default login")
	if Found() {
		t.Error("Found")
	}
	login(t, home, map[string]string{"type": "authorized_user", "client_id": "id", "client_secret": "SECRET-C", "refresh_token": "SECRET-R", "quota_project_id": "the-project"})
	asked, answer, status := 0, `{"access_token":"ya29.one","expires_in":3599,"token_type":"Bearer"}`, 200
	service(t, func(w http.ResponseWriter, r *http.Request) {
		asked++
		_ = r.ParseForm()
		if r.Host != "oauth2.googleapis.com" || r.URL.Path != "/token" || r.Form.Get("grant_type") != "refresh_token" || r.Form.Get("refresh_token") != "SECRET-R" || r.Form.Get("client_secret") != "SECRET-C" {
			t.Errorf("%s %v", r.Host, r.Form)
		}
		w.WriteHeader(status)
		fmt.Fprint(w, answer)
	})
	c := &Chain{}
	for range 3 {
		tok, err := c.Token(context.Background())
		if err != nil || tok.Value != "ya29.one" || tok.Quota != "the-project" {
			t.Fatalf("%q %v", tok.Value, err)
		}
	}
	if asked != 1 {
		t.Errorf("asked %d times", asked)
	}
	answer = `{"access_token":"ya29.short","expires_in":200}` // renewed four minutes before the end
	tok, _ := c.Token(context.Background())
	c.Forget(tok)
	_, _ = c.Token(context.Background())
	_, _ = c.Token(context.Background())
	if asked != 3 {
		t.Errorf("asked %d times", asked)
	}
	status, answer = 400, `{"error":"invalid_grant","error_description":"Token has been expired or revoked. SECRET"}`
	_, err = get(t)
	wantProblem(t, err, true, "sign-in is over (invalid_grant)", "gcpAuthRefresh")
	if all := fmt.Sprintf("%v %+v %#v %s", tok, tok, tok, &tok) + tok.LogValue().String() + tok.Hide("x "+tok.Value); strings.Contains(all, "ya29") {
		t.Error(all)
	}
	if id, from := Project(); id != "the-project" || from == "" {
		t.Errorf("%s %s", id, from)
	}
	t.Setenv("GOOGLE_CLOUD_PROJECT", "other-one")
	t.Setenv("ANTHROPIC_VERTEX_PROJECT_ID", "claude-one")
	if id, from := Project(); id != "claude-one" || from != "ANTHROPIC_VERTEX_PROJECT_ID" {
		t.Errorf("%s %s", id, from)
	}
	t.Setenv("ANTHROPIC_VERTEX_PROJECT_ID", "../evil")
	if id, _ := Project(); id != "other-one" {
		t.Error(id)
	}
}

// The signed statement of a service account, checked with its public key.
func TestServiceAccount(t *testing.T) {
	home := noGoogle(t)
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, _ := x509.MarshalPKCS8PrivateKey(key)
	file := home + "/key.json"
	account := map[string]string{"type": "service_account", "project_id": "p-one", "client_email": "me@p-one.iam.gserviceaccount.com", "private_key_id": "kid1",
		"private_key": string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})), "token_uri": "https://oauth2.googleapis.com/token"}
	save := func() { b, _ := json.Marshal(account); _ = os.WriteFile(file, b, 0o600) }
	save()
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", file)
	status, answer := 200, `{"access_token":"ya29.sa","expires_in":3599}`
	service(t, func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		parts := strings.Split(r.Form.Get("assertion"), ".")
		if r.Form.Get("grant_type") != "urn:ietf:params:oauth:grant-type:jwt-bearer" || len(parts) != 3 {
			t.Errorf("%v", r.Form)
			return
		}
		sig, _ := base64.RawURLEncoding.DecodeString(parts[2])
		sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
		if err := rsa.VerifyPKCS1v15(&key.PublicKey, crypto.SHA256, sum[:], sig); err != nil {
			t.Error(err)
		}
		head, _ := base64.RawURLEncoding.DecodeString(parts[0])
		claims, _ := base64.RawURLEncoding.DecodeString(parts[1])
		var c struct {
			Iss, Scope, Aud string
			Iat, Exp        int64
		}
		_ = json.Unmarshal(claims, &c)
		if string(head) != `{"alg":"RS256","kid":"kid1","typ":"JWT"}` || c.Iss != account["client_email"] || c.Aud != account["token_uri"] || c.Scope != scope || c.Exp-c.Iat != 3600 {
			t.Errorf("%s %+v", head, c)
		}
		w.WriteHeader(status)
		fmt.Fprint(w, answer)
	})
	tok, err := get(t)
	if err != nil || tok.Value != "ya29.sa" {
		t.Fatalf("%q %v", tok.Value, err)
	}
	if id, _ := Project(); id != "p-one" {
		t.Error(id)
	}
	status, answer = 400, `{"error":"invalid_grant","error_description":"Invalid JWT: Token must be a short-lived token (60 minutes) and in a reasonable timeframe. Check your iat and exp values in the JWT claim."}`
	_, err = get(t)
	wantProblem(t, err, false, "clock of this computer")
	answer = `{"error":"invalid_grant","error_description":"Invalid JWT Signature."}`
	_, err = get(t)
	wantProblem(t, err, false, "key of the service account", "Make a new key")
	account["token_uri"] = "https://evil.example/token"
	save()
	_, err = get(t)
	wantProblem(t, err, false, "not Google's: https://evil.example", "Nothing was sent there", "ONLYBASH_GOOGLE_CREDENTIAL_HOSTS=evil.example")
	account["token_uri"] = "https://oauth2.googleapis.com.evil.example/token"
	save()
	_, err = get(t)
	wantProblem(t, err, false, "not Google's")
	account["private_key"] = "SECRET"
	save()
	_, err = get(t)
	wantProblem(t, err, false, "cannot be read")
	_ = os.WriteFile(file, []byte("SECRET {"), 0o600)
	_, err = get(t)
	wantProblem(t, err, false, "cannot be read")
	_ = os.Remove(file)
	_, err = get(t)
	wantProblem(t, err, false, "not there")
}

func TestWorkloadIdentity(t *testing.T) {
	home := noGoogle(t)
	_ = os.WriteFile(home+"/oidc", []byte(`{"id_token":"jwt-1"}`), 0o600)
	service(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		switch r.Host + r.URL.Path {
		case "sts.googleapis.com/v1/token":
			if s := string(body); !strings.Contains(s, "subject_token=jwt-1") || !strings.Contains(s, "token-exchange") || !strings.Contains(s, "audience=aud") {
				t.Error(s)
			}
			fmt.Fprint(w, `{"access_token":"ya29.sts","expires_in":3599}`)
		case "iamcredentials.googleapis.com/v1/projects/-/serviceAccounts/sa:generateAccessToken":
			if r.Header.Get("Authorization") != "Bearer ya29.sts" {
				t.Error(r.Header)
			}
			fmt.Fprintf(w, `{"accessToken":"ya29.imp","expireTime":%q}`, time.Now().Add(time.Hour).UTC().Format(time.RFC3339))
		default:
			t.Error(r.Host + r.URL.Path)
		}
	})
	ext := map[string]any{"type": "external_account", "audience": "aud", "subject_token_type": "urn:ietf:params:oauth:token-type:jwt", "token_url": "https://sts.googleapis.com/v1/token",
		"service_account_impersonation_url": "https://iamcredentials.googleapis.com/v1/projects/-/serviceAccounts/sa:generateAccessToken",
		"credential_source":                 map[string]any{"file": home + "/oidc", "format": map[string]string{"type": "json", "subject_token_field_name": "id_token"}}}
	login(t, home, ext)
	if tok, err := get(t); err != nil || tok.Value != "ya29.imp" || time.Until(tok.Expires) < 50*time.Minute {
		t.Errorf("%q %v", tok.Value, err)
	}
	ext["credential_source"] = map[string]any{"environment_id": "aws1", "url": "http://169.254.169.254/x"}
	login(t, home, ext)
	_, err := get(t)
	wantProblem(t, err, false, "cannot use this kind of workload identity")
	ext["credential_source"] = map[string]any{"url": "http://evil.example/x"}
	login(t, home, ext)
	_, err = get(t)
	wantProblem(t, err, false, "not Google's")
	login(t, home, map[string]string{"type": "gdch_service_account"})
	_, err = get(t)
	wantProblem(t, err, false, "cannot use the kind")
}

func TestMachine(t *testing.T) {
	noGoogle(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Metadata-Flavor") != "Google" || r.URL.Path != "/computeMetadata/v1/instance/service-accounts/default/token" {
			t.Errorf("%s %v", r.URL, r.Header)
		}
		w.Header().Set("Metadata-Flavor", "Google")
		fmt.Fprint(w, `{"access_token":"ya29.gce","expires_in":3000}`)
	}))
	defer srv.Close()
	t.Setenv("GCE_METADATA_HOST", strings.TrimPrefix(srv.URL, "http://"))
	if tok, err := get(t); err != nil || tok.Value != "ya29.gce" {
		t.Errorf("%q %v", tok.Value, err)
	}
}
