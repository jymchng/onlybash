// Package azure finds Microsoft Entra tokens as Azure's own libraries do
// (DefaultAzureCredential), from the public documentation.
package azure

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/calls"
	"github.com/jymchng/onlybash/internal/cloud"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/lazyregexp"
	"github.com/jymchng/onlybash/internal/netenv"
)

// Token is an access token. Nothing prints its value.
type Token struct {
	Value   string
	Expires time.Time
	// Source is where it came from, in a person's words.
	Source string
}

// Format, LogValue and MarshalJSON keep the value out of every text.
func (t Token) Format(f fmt.State, _ rune) { _, _ = fmt.Fprint(f, "[Azure token of "+t.Source+"]") }

// LogValue is Format for the log.
func (t Token) LogValue() slog.Value { return slog.StringValue(fmt.Sprint(t)) }

// MarshalJSON is Format for JSON.
func (t Token) MarshalJSON() ([]byte, error) { return json.Marshal(fmt.Sprint(t)) }

// Hide takes the value out of text.
func (t Token) Hide(text string) string {
	if t.Value == "" {
		return text
	}
	return strings.ReplaceAll(text, t.Value, "[token]")
}

// Chain finds tokens for one resource and keeps each until shortly before it
// ends.
type Chain struct {
	// Resource is what the token is for, such as https://ai.azure.com.
	Resource string

	keep cloud.Keeper[Token]
}

const (
	before  = 5 * time.Minute
	timeout = time.Minute
)

// Token returns a token to send.
func (c *Chain) Token(ctx context.Context) (Token, error) {
	return c.keep.Get(ctx, false, func() (Token, time.Time, error) {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		t, err := c.find(ctx)
		if err != nil && ctx.Err() != nil {
			err = &cloud.CredentialError{What: "Finding an Azure token took longer than " + timeout.String(), Do: "Check the network, then send it again."}
		}
		return t, t.Expires.Add(-before), err
	})
}

// Forget drops used after Azure refused it.
func (c *Chain) Forget(used Token) { c.keep.Forget(used) }

// SignInAgain is what to do about a sign-in that is over.
const SignInAgain = "Sign in again: az login"

var errNone = errors.New("no token here")

func (c *Chain) find(ctx context.Context) (Token, error) {
	// AZURE_TOKEN_CREDENTIALS leaves one half out, as in Azure's libraries.
	only := strings.ToLower(envvar.Get("AZURE_TOKEN_CREDENTIALS"))
	from := []func(context.Context) (Token, error){c.environment, c.workload, c.machine, c.cli}
	switch only {
	case "prod":
		from = from[:3]
	case "dev":
		from = from[3:]
	}
	for _, f := range from {
		if t, err := f(ctx); !errors.Is(err, errNone) {
			return t, err
		}
	}
	return Token{}, &cloud.CredentialError{What: "There is no Azure key and no Azure sign-in",
		Do: "Give the resource's key (Foundry portal, Endpoints and keys) with: onlybash auth login · or sign in with Azure's own tool: az login"}
}

// Found reports whether there is something to sign in with. No service is
// asked.
func Found() bool {
	if envvar.Set("AZURE_CLIENT_SECRET") || envvar.Set("AZURE_FEDERATED_TOKEN_FILE") || envvar.Set("IDENTITY_ENDPOINT") {
		return true
	}
	dir := envvar.Get("AZURE_CONFIG_DIR")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return false
		}
		dir = home + "/.azure"
	}
	st, err := os.Stat(dir + "/azureProfile.json") // az login writes it
	return err == nil && st.Size() > 60            // more than an empty list of subscriptions
}

var word = lazyregexp.New(`^[A-Za-z0-9.-]{1,100}$`)

// authority is where tokens come from: Entra, or a national cloud's.
func authority() (string, error) {
	tenant := envvar.Get("AZURE_TENANT_ID")
	if !word.MatchString(tenant) {
		return "", &cloud.CredentialError{What: "AZURE_TENANT_ID is not set, or is no tenant", Do: "Set AZURE_TENANT_ID beside AZURE_CLIENT_ID, then run: onlybash restart"}
	}
	host := "https://login.microsoftonline.com"
	if h := strings.TrimRight(envvar.Get("AZURE_AUTHORITY_HOST"), "/"); strings.HasPrefix(h, "https://") {
		host = h
	}
	return host + "/" + tenant + "/oauth2/v2.0/token", nil
}

// environment is a service principal with a secret.
func (c *Chain) environment(ctx context.Context) (Token, error) {
	secret := envvar.Get("AZURE_CLIENT_SECRET")
	if secret == "" || !envvar.Set("AZURE_CLIENT_ID") {
		return Token{}, errNone
	}
	return c.client(ctx, url.Values{"client_secret": {secret}}, "the service principal in AZURE_CLIENT_ID")
}

// workload is a pod's or a pipeline's identity: a token in a file.
func (c *Chain) workload(ctx context.Context) (Token, error) {
	file := envvar.Get("AZURE_FEDERATED_TOKEN_FILE")
	if file == "" || !envvar.Set("AZURE_CLIENT_ID") {
		return Token{}, errNone
	}
	jwt, err := os.ReadFile(file)
	if err != nil {
		return Token{}, &cloud.CredentialError{What: "The file in AZURE_FEDERATED_TOKEN_FILE cannot be read", Do: "Check the variable, then run: onlybash restart"}
	}
	return c.client(ctx, url.Values{"client_assertion_type": {"urn:ietf:params:oauth:client-assertion-type:jwt-bearer"}, "client_assertion": {strings.TrimSpace(string(jwt))}}, "the workload identity in AZURE_CLIENT_ID")
}

func (c *Chain) client(ctx context.Context, form url.Values, source string) (Token, error) {
	at, err := authority()
	if err != nil {
		return Token{}, err
	}
	form.Set("grant_type", "client_credentials")
	form.Set("client_id", envvar.Get("AZURE_CLIENT_ID"))
	form.Set("scope", c.Resource+"/.default")
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, at, strings.NewReader(form.Encode()))
	if err != nil {
		return Token{}, errNone
	}
	calls.SetHeader(r.Header, "Content-Type", "application/x-www-form-urlencoded")
	t, code, err := ask(web, r, source)
	if err != nil {
		return Token{}, &cloud.CredentialError{What: r.URL.Host + " does not answer, so there is no Azure token (" + reason(err) + ")", Do: "Check the network and the proxy, then send it again."}
	}
	if t.Value == "" {
		return Token{}, &cloud.CredentialError{What: "Microsoft Entra does not take " + source + code, Do: "Check AZURE_TENANT_ID, AZURE_CLIENT_ID and the secret, which may be over, then run: onlybash restart"}
	}
	return t, nil
}

var (
	web = &http.Client{Transport: netenv.Default(), Timeout: 30 * time.Second, CheckRedirect: noRedirect}
	// near is for the identity service of the machine: never through a proxy.
	near = &http.Client{Timeout: 10 * time.Second, CheckRedirect: noRedirect, Transport: &http.Transport{
		DialContext: (&net.Dialer{Timeout: time.Second}).DialContext, DisableKeepAlives: true,
	}}
)

func noRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

func reason(err error) string {
	var u *url.Error
	if errors.As(err, &u) {
		err = u.Err
	}
	return err.Error()
}

var aadsts = lazyregexp.New(`AADSTS[0-9]+`)

// ask sends r. Without a token, code is what the service says for a person to
// look up: never its message, which may name them.
func ask(client *http.Client, r *http.Request, source string) (t Token, code string, err error) {
	resp, err := client.Do(r)
	if err != nil {
		return t, "", err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return t, "", err
	}
	var out struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   any    `json:"expires_in"` // a number, or text
		ExpiresOn   any    `json:"expires_on"`
		Description string `json:"error_description"`
	}
	_ = json.Unmarshal(raw, &out)
	if resp.StatusCode != http.StatusOK || out.AccessToken == "" {
		if code = aadsts.FindString(out.Description); code == "" {
			code = errs.Errorf("HTTP %d", resp.StatusCode).Error()
		}
		return t, " (" + code + ")", nil
	}
	t = Token{Value: out.AccessToken, Source: source}
	if n := number(out.ExpiresOn); n > 0 {
		t.Expires = time.Unix(n, 0)
	} else {
		t.Expires = time.Now().Add(time.Duration(number(out.ExpiresIn)) * time.Second)
	}
	return t, "", nil
}

func number(v any) int64 {
	n, _ := strconv.ParseInt(strings.TrimSpace(fmt.Sprintf("%.0f", v)), 10, 64)
	if s, ok := v.(string); ok {
		n, _ = strconv.ParseInt(s, 10, 64)
	}
	return n
}

// machine is the managed identity of an app or a virtual machine at Azure.
func (c *Chain) machine(ctx context.Context) (Token, error) {
	q := url.Values{"resource": {c.Resource}}
	if id := envvar.Get("AZURE_CLIENT_ID"); id != "" {
		q.Set("client_id", id)
	}
	at, header, value := "http://169.254.169.254/metadata/identity/oauth2/token", "Metadata", "true"
	q.Set("api-version", "2018-02-01")
	if h := envvar.Get("AZURE_POD_IDENTITY_AUTHORITY_HOST"); h != "" {
		at = strings.TrimRight(h, "/") + "/metadata/identity/oauth2/token"
	}
	if e := envvar.Get("IDENTITY_ENDPOINT"); e != "" && envvar.Set("IDENTITY_HEADER") {
		at, header, value = e, "X-Identity-Header", envvar.Get("IDENTITY_HEADER")
		q.Set("api-version", "2019-08-01")
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, at+"?"+q.Encode(), nil)
	if err != nil {
		return Token{}, errNone
	}
	calls.SetHeader(r.Header, header, value)
	t, _, err := ask(near, r, "the machine's managed identity")
	if err != nil || t.Value == "" {
		return Token{}, errNone // no machine at Azure, or one without an identity
	}
	return t, nil
}

// cli asks Azure's own tool, which keeps the sign-in of az login.
func (c *Chain) cli(ctx context.Context) (Token, error) {
	if _, err := exec.LookPath("az"); err != nil {
		return Token{}, errNone
	}
	out, err := cloud.Command("az account get-access-token --output json --resource " + c.Resource).Output(ctx)
	if err != nil {
		return Token{}, &cloud.CredentialError{What: "Azure's tool az has no sign-in that works (" + err.Error() + ")", Do: SignInAgain + " · or give the resource's key"}
	}
	var got struct {
		AccessToken string `json:"accessToken"`
		ExpiresOn   int64  `json:"expires_on"`
		Local       string `json:"expiresOn"`
	}
	if json.Unmarshal(out, &got) != nil || got.AccessToken == "" {
		return Token{}, &cloud.CredentialError{What: "az account get-access-token prints no token", Do: "Run it in a terminal to see why. " + SignInAgain}
	}
	t := Token{Value: got.AccessToken, Source: "az login", Expires: time.Unix(got.ExpiresOn, 0)}
	if got.ExpiresOn == 0 { // an older az
		if t.Expires, err = time.ParseInLocation("2006-01-02 15:04:05", strings.Split(got.Local+".", ".")[0], time.Local); err != nil {
			t.Expires = time.Now().Add(10 * time.Minute)
		}
	}
	return t, nil
}
