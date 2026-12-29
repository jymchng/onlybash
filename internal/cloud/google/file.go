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
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/calls"
	"github.com/jymchng/onlybash/internal/cloud"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/netenv"
)

// credentials is a credentials file of any of Google's kinds.
type credentials struct {
	Type      string `json:"type"`
	ProjectID string `json:"project_id"`
	Quota     string `json:"quota_project_id"`

	// service_account
	Email    string `json:"client_email"`
	Key      string `json:"private_key"`
	KeyID    string `json:"private_key_id"`
	TokenURI string `json:"token_uri"`

	// authorized_user
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	RefreshToken string `json:"refresh_token"`

	// external_account
	Audience    string `json:"audience"`
	SubjectType string `json:"subject_token_type"`
	TokenURL    string `json:"token_url"`
	UserProject string `json:"workforce_pool_user_project"`
	From        struct {
		File          string            `json:"file"`
		URL           string            `json:"url"`
		Headers       map[string]string `json:"headers"`
		EnvironmentID string            `json:"environment_id"`
		Format        struct {
			Type  string `json:"type"`
			Field string `json:"subject_token_field_name"`
		} `json:"format"`
	} `json:"credential_source"`

	// external_account and impersonated_service_account
	Impersonate string       `json:"service_account_impersonation_url"`
	Delegates   []string     `json:"delegates"`
	Source      *credentials `json:"source_credentials"`
}

func read(path string) (*credentials, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var k credentials
	if err := json.Unmarshal(raw, &k); err != nil {
		return nil, errs.Errorf("not JSON") // the error has a part of the file
	}
	return &k, nil
}

const (
	scope    = "https://www.googleapis.com/auth/cloud-platform"
	tokenURL = "https://oauth2.googleapis.com/token" //nolint:gosec // an address
	stsURL   = "https://sts.googleapis.com/v1/token"
	noKind   = "Use a sign-in of your own (gcloud auth application-default login) or the key of a service account."
)

func (k *credentials) token(ctx context.Context, source string, depth int) (Token, error) {
	var t Token
	var err error
	switch k.Type {
	case "service_account":
		t, err = k.serviceAccount(ctx, source)
	case "authorized_user":
		t, err = exchange(ctx, tokenURL, url.Values{"grant_type": {"refresh_token"}, "client_id": {k.ClientID}, "client_secret": {k.ClientSecret}, "refresh_token": {k.RefreshToken}}, source)
	case "external_account":
		t, err = k.external(ctx, source)
	case "impersonated_service_account":
		if k.Source == nil || depth > 3 || k.Impersonate == "" {
			return Token{}, &cloud.CredentialError{What: "The Google credentials of " + source + " are not complete", Do: noKind}
		}
		if t, err = k.Source.token(ctx, source, depth+1); err == nil {
			t, err = k.impersonated(ctx, t)
		}
	default:
		return Token{}, &cloud.CredentialError{What: "OnlyBash cannot use the kind of Google credentials in " + source, Do: noKind}
	}
	t.Quota = k.Quota
	return t, err
}

func (k *credentials) serviceAccount(ctx context.Context, source string) (Token, error) {
	at := tokenURL
	if k.TokenURI != "" {
		at = k.TokenURI
	}
	jwt, err := k.jwt(at, time.Now())
	if err != nil {
		return Token{}, &cloud.CredentialError{What: "The private key of " + source + " cannot be read", Do: "Make a new key of the service account in the Google Cloud console, and use its file unchanged."}
	}
	return exchange(ctx, at, url.Values{"grant_type": {"urn:ietf:params:oauth:grant-type:jwt-bearer"}, "assertion": {jwt}}, source)
}

// jwt is the signed statement (RFC 7523) that Google trades for a token.
func (k *credentials) jwt(audience string, now time.Time) (string, error) {
	block, _ := pem.Decode([]byte(k.Key))
	if block == nil {
		return "", errors.New("no PEM")
	}
	key, err := x509.ParsePKCS1PrivateKey(block.Bytes)
	if err != nil {
		other, _ := x509.ParsePKCS8PrivateKey(block.Bytes)
		var ok bool
		if key, ok = other.(*rsa.PrivateKey); !ok {
			return "", errors.New("no RSA key")
		}
	}
	part := func(v map[string]any) string {
		b, _ := json.Marshal(v)
		return base64.RawURLEncoding.EncodeToString(b)
	}
	head := map[string]any{"alg": "RS256", "typ": "JWT"}
	if k.KeyID != "" {
		head["kid"] = k.KeyID
	}
	text := part(head) + "." + part(map[string]any{"iss": k.Email, "scope": scope, "aud": audience, "iat": now.Unix(), "exp": now.Add(time.Hour).Unix()})
	sum := sha256.Sum256([]byte(text))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	return text + "." + base64.RawURLEncoding.EncodeToString(sig), err
}

// external trades the token of another identity provider for Google's.
func (k *credentials) external(ctx context.Context, source string) (Token, error) {
	var raw []byte
	var err error
	switch from := k.From; {
	case from.File != "":
		raw, err = os.ReadFile(from.File)
	case from.URL != "" && from.EnvironmentID == "":
		var r *http.Request
		if r, err = http.NewRequestWithContext(ctx, http.MethodGet, from.URL, nil); err != nil {
			break
		}
		if err = trusted(r.URL, true); err != nil {
			return Token{}, err
		}
		for name, v := range from.Headers {
			calls.SetHeader(r.Header, name, v)
		}
		var status int
		if status, raw, err = send(r); err == nil && status != http.StatusOK {
			err = errs.Errorf("HTTP %d", status)
		}
	default:
		return Token{}, &cloud.CredentialError{What: "OnlyBash cannot use this kind of workload identity (" + source + "): only a token from a file or an address", Do: noKind}
	}
	if err != nil {
		return Token{}, expired("The token for "+source+" cannot be read", "The program that writes it may not run: "+k.From.File+k.From.URL)
	}
	subject := strings.TrimSpace(string(raw))
	if k.From.Format.Type == "json" {
		var m map[string]any
		_ = json.Unmarshal(raw, &m)
		subject, _ = m[k.From.Format.Field].(string)
	}
	at := stsURL
	if k.TokenURL != "" {
		at = k.TokenURL
	}
	form := url.Values{"grant_type": {"urn:ietf:params:oauth:grant-type:token-exchange"}, "audience": {k.Audience}, "scope": {scope},
		"requested_token_type": {"urn:ietf:params:oauth:token-type:access_token"}, "subject_token_type": {k.SubjectType}, "subject_token": {subject}}
	if k.UserProject != "" {
		opt, _ := json.Marshal(map[string]string{"userProject": k.UserProject})
		form.Set("options", string(opt))
	}
	t, err := exchange(ctx, at, form, source)
	if err == nil && k.Impersonate != "" {
		t, err = k.impersonated(ctx, t)
	}
	return t, err
}

// impersonated is a token of the service account that by may act as.
func (k *credentials) impersonated(ctx context.Context, by Token) (Token, error) {
	body, _ := json.Marshal(map[string]any{"scope": []string{scope}, "delegates": k.Delegates})
	r, err := post(ctx, k.Impersonate, "application/json", string(body))
	if err != nil {
		return Token{}, err
	}
	calls.SetHeader(r.Header, "Authorization", "Bearer "+by.Value)
	status, raw, err := send(r)
	if err != nil {
		return Token{}, noAnswer(r.URL.Host, err)
	}
	var out struct {
		AccessToken string    `json:"accessToken"`
		ExpireTime  time.Time `json:"expireTime"`
	}
	if status != http.StatusOK || json.Unmarshal(raw, &out) != nil || out.AccessToken == "" {
		return Token{}, &cloud.CredentialError{What: "Google does not let " + by.Source + " act as the service account" + httpStatus(status),
			Do: "Your identity needs the role Service Account Token Creator (roles/iam.serviceAccountTokenCreator) on it."}
	}
	return Token{Value: out.AccessToken, Expires: out.ExpireTime, Source: by.Source}, nil
}

func httpStatus(n int) string { return errs.Errorf(" (HTTP %d)", n).Error() }

func post(ctx context.Context, at, kind, body string) (*http.Request, error) {
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, at, strings.NewReader(body))
	if err != nil {
		return nil, &cloud.CredentialError{What: "An address in Google's credentials file is not valid", Do: SignInAgain}
	}
	calls.SetHeader(r.Header, "Content-Type", kind)
	return r, trusted(r.URL, false)
}

// exchange asks a token service for a token.
func exchange(ctx context.Context, at string, form url.Values, source string) (Token, error) {
	r, err := post(ctx, at, "application/x-www-form-urlencoded", form.Encode())
	if err != nil {
		return Token{}, err
	}
	status, raw, err := send(r)
	if err != nil {
		return Token{}, noAnswer(r.URL.Host, err)
	}
	var out struct {
		AccessToken string  `json:"access_token"`
		ExpiresIn   float64 `json:"expires_in"`
		Error       string  `json:"error"`
		Description string  `json:"error_description"`
	}
	_ = json.Unmarshal(raw, &out)
	if status == http.StatusOK && out.AccessToken != "" {
		return Token{Value: out.AccessToken, Expires: time.Now().Add(time.Duration(out.ExpiresIn) * time.Second), Source: source}, nil
	}
	code := httpStatus(status)
	if out.Error != "" && strings.Trim(out.Error, "abcdefghijklmnopqrstuvwxyz_") == "" {
		code = " (" + out.Error + ")"
	}
	low := strings.ToLower(out.Description)
	switch {
	case strings.Contains(low, "iat") && strings.Contains(low, "exp") || strings.Contains(low, "reasonable timeframe"):
		return Token{}, &cloud.CredentialError{What: "Google does not take the time in the request" + code, Do: "The clock of this computer is probably wrong. Set it to the right time, then send it again."}
	case form.Get("refresh_token") != "":
		return Token{}, expired("The Google sign-in is over"+code, SignInAgain)
	case form.Get("assertion") != "":
		return Token{}, &cloud.CredentialError{What: "Google does not take the key of the service account in " + source + code, Do: "It may be deleted or disabled. Make a new key in the Google Cloud console."}
	}
	return Token{}, expired("Google does not take the token of the other identity provider"+code, "Check the audience in the credentials file, and that the token is not over. "+SignInAgain)
}

func noAnswer(host string, err error) error {
	return &cloud.CredentialError{What: host + " does not answer, so there is no Google token (" + reason(err) + ")", Do: "Check the network and the proxy, then send it again."}
}

// reason is err without the address, which may have a token in it.
func reason(err error) string {
	var u *url.Error
	if errors.As(err, &u) {
		err = u.Err
	}
	return err.Error()
}

// trusted refuses to send a credential to an address that is not Google's: a
// credentials file from somebody else could name any. local: a program on this
// computer may give a token.
func trusted(u *url.URL, local bool) error {
	host := strings.ToLower(u.Hostname())
	loopback := host == "localhost" || net.ParseIP(host).IsLoopback()
	metadata := host == "metadata.google.internal" || host == "169.254.169.254"
	if u.Scheme == "https" && (host == "googleapis.com" || strings.HasSuffix(host, ".googleapis.com")) || local && (loopback || metadata) {
		return nil
	}
	for _, h := range strings.Split(envvar.Get("ONLYBASH_GOOGLE_CREDENTIAL_HOSTS"), ",") {
		if h = strings.ToLower(strings.TrimSpace(h)); h != "" && (h == host && u.Port() == "" || h == strings.ToLower(u.Host)) && (u.Scheme == "https" || loopback) {
			return nil
		}
	}
	return &cloud.CredentialError{What: "Google's credentials file names an address that is not Google's: " + u.Scheme + "://" + u.Host,
		Do: "Nothing was sent there. If it is your company's token service, set ONLYBASH_GOOGLE_CREDENTIAL_HOSTS=" + u.Host + " in the shell, then run: onlybash restart"}
}

var client = &http.Client{Transport: netenv.Default(), Timeout: 30 * time.Second, CheckRedirect: noRedirect}

func noRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

func send(r *http.Request) (int, []byte, error) {
	resp, err := client.Do(r)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return resp.StatusCode, raw, err
}

// machine asks the metadata server of a machine at Google.
func machine(ctx context.Context) (Token, error) {
	host := envvar.Get("GCE_METADATA_HOST")
	if host == "" {
		if envvar.Truthy("NO_GCE_CHECK") {
			return Token{}, errors.New("switched off")
		}
		host = "metadata.google.internal"
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+host+"/computeMetadata/v1/instance/service-accounts/default/token", nil)
	if err != nil {
		return Token{}, err
	}
	calls.SetHeader(r.Header, "Metadata-Flavor", "Google")
	resp, err := (&http.Client{Transport: &http.Transport{}, CheckRedirect: noRedirect}).Do(r) // never through a proxy
	if err != nil {
		return Token{}, err
	}
	defer resp.Body.Close()
	var out struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Metadata-Flavor") != "Google" || json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out) != nil || out.AccessToken == "" {
		return Token{}, errors.New("no metadata server")
	}
	return Token{Value: out.AccessToken, Expires: time.Now().Add(time.Duration(out.ExpiresIn) * time.Second), Source: "the machine's service account"}, nil
}
