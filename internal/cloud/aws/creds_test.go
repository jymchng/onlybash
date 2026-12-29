package aws

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/cloud"
)

// noAWS is a home without credentials, on a machine that has none either:
// tests neither use nor look for real ones.
func noAWS(t *testing.T) (home string) {
	t.Helper()
	home = t.TempDir()
	for _, kv := range os.Environ() {
		if name, _, _ := strings.Cut(kv, "="); strings.HasPrefix(name, "AWS_") {
			t.Setenv(name, "")
		}
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("AWS_EC2_METADATA_DISABLED", "true")
	return home
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func resolved(t *testing.T) (Credentials, error) {
	t.Helper()
	return (&Chain{}).Credentials(context.Background())
}

func wantKeys(t *testing.T, c Credentials, err error, id, secret, token string) {
	t.Helper()
	if err != nil || c.AccessKeyID != id || c.SecretAccessKey != secret || c.SessionToken != token {
		t.Fatalf("got %q %q %q (%s), %v", c.AccessKeyID, c.SecretAccessKey, c.SessionToken, c.Source, err)
	}
}

// wantProblem checks a sentence for a person: what is wrong and what to do.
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
	for _, w := range []string{"SECRET-", "TOKEN-"} {
		if strings.Contains(err.Error(), w) {
			t.Errorf("a secret: %v", err)
		}
	}
}

func TestNoCredentials(t *testing.T) {
	noAWS(t)
	_, err := resolved(t)
	wantProblem(t, err, true, "no AWS credentials", "aws configure sso", "AWS_BEARER_TOKEN_BEDROCK")
	if Found() {
		t.Error("Found")
	}
}

func TestEnvironmentBeforeProfile(t *testing.T) {
	home := noAWS(t)
	write(t, home+"/.aws/credentials", "[default]\naws_access_key_id = FILE\naws_secret_access_key = SECRET-F\n")
	c, err := resolved(t)
	wantKeys(t, c, err, "FILE", "SECRET-F", "")
	t.Setenv("AWS_ACCESS_KEY_ID", "ENV")
	_, err = resolved(t)
	wantProblem(t, err, false, "Only one of")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "SECRET-E")
	t.Setenv("AWS_SESSION_TOKEN", "TOKEN-E")
	c, err = resolved(t)
	wantKeys(t, c, err, "ENV", "SECRET-E", "TOKEN-E")
	t.Setenv("AWS_CREDENTIAL_EXPIRATION", time.Now().Add(-time.Hour).Format(time.RFC3339))
	_, err = resolved(t)
	wantProblem(t, err, true, "expired", "the environment")
}

func TestProfileFiles(t *testing.T) {
	home := noAWS(t)
	write(t, home+"/.aws/config", "[default]\nregion = eu-west-1\n\n# a note\n[profile dev]\r\nregion=ap-southeast-2 # here\r\naws_access_key_id = CONFIG\naws_secret_access_key = SECRET-C\ns3 =\n    region = nested\n[dev2]\naws_access_key_id = WRONG\n")
	write(t, home+"/.aws/credentials", "[dev]\naws_access_key_id=CREDS\naws_secret_access_key=SECRET-D\naws_session_token=TOKEN-D\n")
	if r, from := Region(); r != "eu-west-1" || from != "profile default" {
		t.Errorf("%s %s", r, from)
	}
	if Found() {
		t.Error("a region alone is no credential")
	}
	t.Setenv("AWS_PROFILE", "dev")
	c, err := resolved(t)
	wantKeys(t, c, err, "CREDS", "SECRET-D", "TOKEN-D")
	if r, _ := Region(); r != "ap-southeast-2" || !Found() {
		t.Errorf("region %s", r)
	}
	t.Setenv("AWS_DEFAULT_REGION", "us-west-2")
	t.Setenv("AWS_REGION", "evil.example/x")
	if r, from := Region(); r != "us-west-2" || from != "AWS_DEFAULT_REGION" {
		t.Errorf("%s %s: a value that is no region counts as not set", r, from)
	}
	t.Setenv("AWS_PROFILE", "dev2")
	_, err = resolved(t)
	wantProblem(t, err, false, `no AWS profile "dev2"`, "aws configure --profile dev2")
	t.Setenv("AWS_PROFILE", "$(rm -rf x)")
	_, err = resolved(t)
	wantProblem(t, err, false, "--profile PROFILE")
}

const roleAnswer = `<AssumeRoleResponse xmlns="https://sts.amazonaws.com/doc/2011-06-15/"><AssumeRoleResult><Credentials>
<AccessKeyId>ROLE</AccessKeyId><SecretAccessKey>SECRET-R</SecretAccessKey><SessionToken>TOKEN-R</SessionToken><Expiration>%s</Expiration>
</Credentials></AssumeRoleResult></AssumeRoleResponse>`

func TestAssumedRole(t *testing.T) {
	home := noAWS(t)
	var asked atomic.Int32
	refuse := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		_ = r.ParseForm()
		if a := r.Header.Get("Authorization"); r.Form.Get("Action") != "AssumeRole" || r.Form.Get("RoleArn") != "arn:aws:iam::123456789012:role/dev" ||
			r.Form.Get("ExternalId") != "ext" || r.Form.Get("DurationSeconds") != "900" || r.Form.Get("RoleSessionName") != "onlybash" ||
			!strings.Contains(a, "Credential=BASE/") || !strings.Contains(a, "/eu-central-1/sts/aws4_request") {
			t.Errorf("%v %s", r.Form, a)
		}
		if refuse != "" {
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprintf(w, `<ErrorResponse><Error><Type>Sender</Type><Code>%s</Code><Message>TOKEN-R in it</Message></Error></ErrorResponse>`, refuse)
			return
		}
		fmt.Fprintf(w, roleAnswer, time.Now().Add(time.Hour).UTC().Format(time.RFC3339))
	}))
	defer srv.Close()
	t.Setenv("AWS_ENDPOINT_URL_STS", srv.URL)
	t.Setenv("AWS_PROFILE", "role")
	write(t, home+"/.aws/config", `[profile role]
role_arn = arn:aws:iam::123456789012:role/dev
source_profile = base
external_id = ext
duration_seconds = 900
region = eu-central-1
[profile base]
aws_access_key_id = BASE
aws_secret_access_key = SECRET-B
[profile mfa]
role_arn = arn:aws:iam::123456789012:role/dev
source_profile = base
mfa_serial = arn:aws:iam::123456789012:mfa/me
[profile a]
role_arn = arn:aws:iam::1:role/a
source_profile = b
[profile b]
role_arn = arn:aws:iam::1:role/b
source_profile = a
`)
	chain := &Chain{}
	for range 3 {
		c, err := chain.Credentials(context.Background())
		wantKeys(t, c, err, "ROLE", "SECRET-R", "TOKEN-R")
	}
	if asked.Load() != 1 {
		t.Errorf("asked %d times", asked.Load())
	}
	used, _ := chain.Credentials(context.Background())
	chain.Forget(Credentials{AccessKeyID: "another"})
	_, _ = chain.Credentials(context.Background())
	if asked.Load() != 1 {
		t.Error("another's refusal dropped them")
	}
	chain.Forget(used)
	_, _ = chain.Credentials(context.Background())
	if asked.Load() != 2 {
		t.Error("not looked up again")
	}
	for code, want := range map[string]string{"ExpiredToken": "aws sso login --profile base", "AccessDenied": "trust policy", "RequestExpired": "clock"} {
		refuse = code
		_, err := resolved(t)
		wantProblem(t, err, code == "ExpiredToken", code, want)
	}
	t.Setenv("AWS_PROFILE", "mfa")
	_, err := resolved(t)
	wantProblem(t, err, false, "MFA", "export-credentials --profile mfa")
	t.Setenv("AWS_PROFILE", "a")
	_, err = resolved(t)
	wantProblem(t, err, false, "leads back to itself")
}

// Credentials are renewed five minutes before they end, not after.
func TestRenewedBeforeTheyEnd(t *testing.T) {
	home := noAWS(t)
	asked := 0
	left := 4 * time.Minute
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked++
		fmt.Fprintf(w, strings.ReplaceAll(roleAnswer, "AssumeRole", "AssumeRoleWithWebIdentity"), time.Now().Add(left).UTC().Format(time.RFC3339))
	}))
	defer srv.Close()
	t.Setenv("AWS_ENDPOINT_URL", srv.URL)
	t.Setenv("AWS_ROLE_ARN", "arn:aws:iam::123456789012:role/web")
	t.Setenv("AWS_WEB_IDENTITY_TOKEN_FILE", home+"/token")
	write(t, home+"/token", "jwt\n")
	chain := &Chain{}
	for range 2 {
		c, err := chain.Credentials(context.Background())
		wantKeys(t, c, err, "ROLE", "SECRET-R", "TOKEN-R")
	}
	if asked != 2 {
		t.Errorf("asked %d times for credentials that end in 4 minutes", asked)
	}
	left = 6 * time.Minute
	for range 3 {
		_, _ = chain.Credentials(context.Background())
	}
	if asked != 3 {
		t.Errorf("asked %d times", asked)
	}
	t.Setenv("ONLYBASH_SKIP_AWS_CRED_CACHE", "1")
	_, _ = chain.Credentials(context.Background())
	if asked != 4 {
		t.Error("the switch for no cache")
	}
}

func TestSSO(t *testing.T) {
	home := noAWS(t)
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/federation/credentials" || r.URL.Query().Get("role_name") != "Dev" || r.URL.Query().Get("account_id") != "123456789012" || r.Header.Get("x-amz-sso_bearer_token") != "TOKEN-S" {
			t.Errorf("%s %v", r.URL, r.Header)
		}
		w.WriteHeader(status)
		fmt.Fprintf(w, `{"roleCredentials":{"accessKeyId":"SSO","secretAccessKey":"SECRET-S","sessionToken":"TOKEN-T","expiration":%d}}`, time.Now().Add(time.Hour).UnixMilli())
	}))
	defer srv.Close()
	t.Setenv("AWS_ENDPOINT_URL_SSO", srv.URL)
	t.Setenv("AWS_PROFILE", "dev")
	t.Setenv("PATH", t.TempDir()) // no aws
	write(t, home+"/.aws/config", "[profile dev]\nsso_session = corp\nsso_account_id = 123456789012\nsso_role_name = Dev\nregion = us-east-1\n[sso-session corp]\nsso_region = eu-west-1\nsso_start_url = https://corp.example/start\n[profile old]\nsso_start_url = https://corp.example/start\nsso_region = eu-west-1\nsso_account_id = 123456789012\nsso_role_name = Dev\n")
	_, err := resolved(t)
	wantProblem(t, err, true, `profile "dev" is over`, "aws sso login --profile dev", "awsAuthRefresh")
	token := func(key string, ends time.Time) {
		sum := sha1.Sum([]byte(key))
		write(t, home+"/.aws/sso/cache/"+hex.EncodeToString(sum[:])+".json", fmt.Sprintf(`{"accessToken":"TOKEN-S","expiresAt":%q,"refreshToken":"TOKEN-X"}`, ends.UTC().Format(time.RFC3339)))
	}
	token("corp", time.Now().Add(time.Hour))
	token("https://corp.example/start", time.Now().Add(time.Hour))
	for _, p := range []string{"dev", "old"} {
		t.Setenv("AWS_PROFILE", p)
		c, err := resolved(t)
		wantKeys(t, c, err, "SSO", "SECRET-S", "TOKEN-T")
	}
	status = http.StatusUnauthorized
	_, err = resolved(t)
	wantProblem(t, err, true, "is over")
	status = http.StatusForbidden
	_, err = resolved(t)
	wantProblem(t, err, false, "sso_role_name")
	token("https://corp.example/start", time.Now().Add(-time.Minute))
	_, err = resolved(t)
	wantProblem(t, err, true, "is over")
}

func TestCommands(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the commands are for sh")
	}
	home := noAWS(t)
	t.Setenv("AWS_PROFILE", "p")
	ends := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	write(t, home+"/out.json", `{"Version":1,"AccessKeyId":"PROC","SecretAccessKey":"SECRET-P","SessionToken":"TOKEN-P","Expiration":"`+ends+`"}`)
	write(t, home+"/nested.json", `{"Credentials":{"AccessKeyId":"NEST","SecretAccessKey":"SECRET-N","SessionToken":"TOKEN-N"}}`)
	write(t, home+"/.aws/config", "[profile p]\ncredential_process = cat out.json\n[profile bad]\ncredential_process = echo SECRET-Q; echo TOKEN-Q >&2; exit 3\n[profile text]\ncredential_process = echo SECRET-Q\n[profile login]\nlogin_session = arn:aws:iam::1:user/me\n")
	c, err := resolved(t) // it runs in the home folder, not in a project
	wantKeys(t, c, err, "PROC", "SECRET-P", "TOKEN-P")
	c, err = (&Chain{Export: "cat nested.json"}).Credentials(context.Background())
	wantKeys(t, c, err, "NEST", "SECRET-N", "TOKEN-N")
	t.Setenv("AWS_PROFILE", "bad")
	_, err = resolved(t)
	wantProblem(t, err, true, "exit status 3")
	t.Setenv("AWS_PROFILE", "text")
	_, err = resolved(t)
	wantProblem(t, err, false, "prints no AWS credentials")

	bin := t.TempDir()
	write(t, bin+"/aws", "#!/bin/sh\n[ \"$*\" = 'configure export-credentials --profile login --format process' ] && cat "+home+"/out.json\n")
	_ = os.Chmod(bin+"/aws", 0o700)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("AWS_PROFILE", "login")
	c, err = resolved(t)
	wantKeys(t, c, err, "PROC", "SECRET-P", "TOKEN-P")
	write(t, bin+"/aws", "#!/bin/sh\nexit 1\n")
	_, err = resolved(t)
	wantProblem(t, err, true, "aws login --profile login")

	t.Setenv("ONLYBASH_AWS_CHAIN_RESOLVE_TIMEOUT_MS", "200")
	_, err = (&Chain{Export: "sleep 20"}).Credentials(context.Background())
	wantProblem(t, err, false, "longer than 200ms", "ONLYBASH_AWS_CHAIN_RESOLVE_TIMEOUT_MS")
}

func TestMachineAndContainer(t *testing.T) {
	noAWS(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		creds := `{"Code":"Success","AccessKeyId":"META","SecretAccessKey":"SECRET-M","Token":"TOKEN-M","Expiration":"` + time.Now().Add(time.Hour).UTC().Format(time.RFC3339) + `"}`
		switch {
		case r.URL.Path == "/task" && r.Header.Get("Authorization") == "TOKEN-A":
			fmt.Fprint(w, creds)
		case r.Method == http.MethodPut && r.URL.Path == "/latest/api/token" && r.Header.Get("X-aws-ec2-metadata-token-ttl-seconds") != "":
			fmt.Fprint(w, "meta")
		case r.Header.Get("X-aws-ec2-metadata-token") != "meta":
			w.WriteHeader(http.StatusUnauthorized)
		case r.URL.Path == "/latest/meta-data/iam/security-credentials/":
			fmt.Fprint(w, "the-role")
		case r.URL.Path == "/latest/meta-data/iam/security-credentials/the-role":
			fmt.Fprint(w, creds)
		}
	}))
	defer srv.Close()
	t.Setenv("AWS_EC2_METADATA_SERVICE_ENDPOINT", srv.URL)
	if _, err := resolved(t); err == nil {
		t.Fatal("asked although AWS_EC2_METADATA_DISABLED is set")
	}
	t.Setenv("AWS_EC2_METADATA_DISABLED", "")
	c, err := resolved(t)
	wantKeys(t, c, err, "META", "SECRET-M", "TOKEN-M")
	t.Setenv("AWS_CONTAINER_CREDENTIALS_FULL_URI", srv.URL+"/task")
	t.Setenv("AWS_CONTAINER_AUTHORIZATION_TOKEN", "TOKEN-A")
	c, err = resolved(t)
	wantKeys(t, c, err, "META", "SECRET-M", "TOKEN-M")
	if c.Source != "the container's role" {
		t.Error(c.Source)
	}
	t.Setenv("AWS_CONTAINER_CREDENTIALS_FULL_URI", "http://evil.example/task")
	_, err = resolved(t)
	wantProblem(t, err, false, "no address of this machine")
}

// A caller that gives up does not end the search: the next one has it.
func TestSearchOutlivesItsCaller(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the command is for sh")
	}
	home := noAWS(t)
	write(t, home+"/run", "")
	chain := &Chain{Export: `echo x >> run; sleep 0.5; echo '{"AccessKeyId":"SLOW","SecretAccessKey":"SECRET-W"}'`}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := chain.Credentials(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	c, err := chain.Credentials(context.Background())
	wantKeys(t, c, err, "SLOW", "SECRET-W", "")
	if b, _ := os.ReadFile(home + "/run"); string(b) != "x\n" {
		t.Errorf("ran %q", b)
	}
}
