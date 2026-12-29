package model

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/jymchng/onlybash/internal/calls"
	"github.com/jymchng/onlybash/internal/cloud"
	"github.com/jymchng/onlybash/internal/cloud/azure"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/lazyregexp"
)

// Azure is a resource of a person's own at Azure: OpenAI's models and others
// with the Chat Completions API, or Anthropic's with the Messages API (Wire
// says which). It is comparable by pointer, as Bedrock is.
type Azure struct {
	AzureOptions
	creds *azure.Chain
}

// AzureOptions is what a person can choose about it.
type AzureOptions struct {
	// Endpoint is the resource's address: https://NAME.openai.azure.com or
	// https://NAME.services.ai.azure.com, with or without the API's path.
	Endpoint string
	// APIVersion is a dated api-version, for the older addresses; "" for v1.
	APIVersion string
	// TokenEnv names the variable with a token that somebody else got.
	TokenEnv string
	// NoAuth sends requests without credentials, to a gateway that adds them.
	NoAuth bool
	// EndpointEnv is the variable that a message about the address names.
	EndpointEnv string
}

var (
	azuresMu sync.Mutex
	azures   = map[AzureOptions]*Azure{}
)

// NewAzure returns the Azure for o, which keeps its token.
func NewAzure(o AzureOptions) *Azure {
	azuresMu.Lock()
	defer azuresMu.Unlock()
	a := azures[o]
	if a == nil {
		a = &Azure{AzureOptions: o}
		resource := "https://ai.azure.com"
		if o.dated() {
			resource = "https://cognitiveservices.azure.com" // the older addresses' name
		}
		if u, err := url.Parse(o.Endpoint); err == nil && strings.HasSuffix(u.Hostname(), ".azure.us") {
			resource = "https://cognitiveservices.azure.us"
		}
		a.creds = &azure.Chain{Resource: resource}
		azures[o] = a
	}
	return a
}

var datedVersion = lazyregexp.New(`^20[0-9]{2}-[0-9]{2}-[0-9]{2}(-preview)?$`)

func (o AzureOptions) dated() bool { return datedVersion.MatchString(o.APIVersion) }

// root is the endpoint without the path of an API.
func (a *Azure) root() string {
	root := strings.TrimRight(a.Endpoint, "/")
	for _, path := range []string{"/v1", "/openai", "/anthropic"} {
		root = strings.TrimSuffix(root, path)
	}
	return strings.TrimRight(root, "/")
}

// chatURL is where a deployment of the Chat Completions API answers. An
// address that has an API's path already stays as it is.
func (a *Azure) chatURL(deployment string) string {
	base := strings.TrimRight(a.Endpoint, "/")
	switch whole := strings.Contains(base, "/openai/deployments/"); {
	case whole && a.dated():
		return base + "/chat/completions?api-version=" + a.APIVersion
	case whole, strings.HasSuffix(base, "/v1") && !strings.HasSuffix(base, "/openai/v1"):
		return base + "/chat/completions"
	case a.dated():
		return a.root() + "/openai/deployments/" + url.PathEscape(deployment) + "/chat/completions?api-version=" + a.APIVersion
	}
	at := a.root() + "/openai/v1/chat/completions"
	if v := a.APIVersion; v == "preview" || v == "latest" {
		at += "?api-version=" + v
	}
	return at
}

// responsesURL is where the Responses API answers, "" where there is none: at
// a gateway, and with the older API.
func (a *Azure) responsesURL() string {
	chat := a.chatURL("")
	if a.dated() || !strings.HasPrefix(chat, a.root()+"/openai/v1/") {
		return ""
	}
	return strings.Replace(chat, "/chat/completions", "/responses", 1)
}

// messagesURL is where Anthropic's models answer: a gateway's address, or the
// resource's with "/anthropic".
func (a *Azure) messagesURL() string {
	base := strings.TrimSuffix(strings.TrimRight(a.Endpoint, "/"), "/v1")
	if u, err := url.Parse(base); err == nil && u.Path == "" && strings.Contains(u.Hostname(), ".azure.") {
		base += "/anthropic"
	}
	return base + "/v1/messages"
}

func (a *Azure) signIn(context.Context, func(string)) (bool, error) { return false, nil }

func (a *Azure) newAttempt() cloudAttempt { return &azureAttempt{a: a} }

type azureAttempt struct {
	a    *Azure
	used azure.Token
}

func (t *azureAttempt) messages(ctx context.Context, cfg ProviderConfig, model string, body []byte) (*http.Request, error) {
	at := t.a.messagesURL()
	switch cfg.wire() {
	case WireOpenAI:
		at = t.a.chatURL(model)
	case WireResponses:
		at = t.a.responsesURL()
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, at, bytes.NewReader(body))
	if err != nil {
		return nil, &cloud.CredentialError{What: "The address of " + cfg.displayName() + " is not valid", Do: "Correct " + t.a.EndpointEnv + ", then run: onlybash restart"}
	}
	calls.SetHeader(r.Header, "Content-Type", "application/json")
	if cfg.wire() == WireAnthropic {
		calls.SetHeader(r.Header, "Anthropic-Version", "2023-06-01")
	}
	return r, t.authorize(ctx, cfg, r)
}

// authorize gives r the person's token, the resource's key, or a token of the
// person's sign-in, in this order.
func (t *azureAttempt) authorize(ctx context.Context, cfg ProviderConfig, r *http.Request) error {
	setSessionHeaders(r)
	for k, v := range cfg.Headers {
		calls.SetHeader(r.Header, k, v)
	}
	if more, _ := ctx.Value(betasKey{}).(string); more != "" && cfg.wire() == WireAnthropic {
		calls.SetHeader(r.Header, "Anthropic-Beta", strings.TrimPrefix(r.Header.Get("Anthropic-Beta")+","+more, ","))
	}
	switch v := envvar.Get(t.a.TokenEnv); {
	case v != "":
		t.used = azure.Token{Value: v, Source: t.a.TokenEnv}
	case cfg.APIKey != "":
		calls.SetHeader(r.Header, "Api-Key", cfg.APIKey)
		return nil
	case t.a.NoAuth:
		return nil
	default:
		var err error
		if t.used, err = t.a.creds.Token(ctx); err != nil {
			return err
		}
	}
	calls.SetHeader(r.Header, "Authorization", "Bearer "+t.used.Value)
	return nil
}

func (t *azureAttempt) stream(ProviderConfig, *http.Response) error { return nil }

func (t *azureAttempt) refused(cfg ProviderConfig, model string, resp *http.Response, raw []byte) (error, bool) { //nolint:revive // as Bedrock's
	raw = []byte(t.used.Hide(string(raw)))
	err := statusProblem(cfg, model, resp.Request.URL.String(), resp.StatusCode, raw)
	p, ok := err.(*Problem) //nolint:errorlint // statusProblem's own
	if !ok || errors.Is(p.kind, ErrContextOverflow) {
		return err, false
	}
	code, msg := refusal(resp.StatusCode, raw)
	low := strings.ToLower(code + " " + msg)
	h := fmt.Sprintf(" (HTTP %d)", resp.StatusCode)
	where := "at " + t.a.root()
	say := func(failure, what, do string) {
		p.What, p.Do, p.failure, p.noAPI, p.down = what+h, do, failure, false, false
	}
	const auth = "authentication_failed"
	switch {
	case t.used.Value != "" && strings.Contains(low, "custom subdomain"):
		say(auth, "This address takes a key only", "For a sign-in the resource needs a name of its own (a custom subdomain): use the address https://NAME.openai.azure.com, or give the resource's key.")
	case resp.StatusCode == http.StatusUnauthorized && t.used.Source == t.a.TokenEnv && t.used.Value != "":
		say(auth, "Azure does not take the token in "+t.a.TokenEnv+" "+where, "Put a new one there, then run: onlybash restart")
	case resp.StatusCode == http.StatusUnauthorized && t.used.Value != "":
		say(auth, "Azure does not take the token of "+t.used.Source+" "+where, azure.SignInAgain)
		t.a.creds.Forget(t.used)
		return p, true
	case resp.StatusCode == http.StatusUnauthorized:
		what, do := keyRefused(cfg, cfg.displayName(), h)
		say(auth, strings.TrimSuffix(what, h), strings.TrimRight(do, ". ")+". A key belongs to one resource: check that "+t.a.EndpointEnv+" ("+t.a.root()+") is that one.")
	case resp.StatusCode == http.StatusForbidden && strings.Contains(low, "network"):
		say(auth, "The resource "+where+" takes no requests from this network", "Use the network that it allows (often a VPN), or have this one allowed in the resource's settings.")
	case resp.StatusCode == http.StatusForbidden && t.used.Value != "":
		say(auth, "Your Azure identity ("+t.used.Source+") may not use "+orModels(model)+" "+where,
			"Ask whoever runs the resource for the role Foundry User or Cognitive Services User on it. A new role works after some minutes.")
	case strings.Contains(low, "deploymentnotfound"), strings.Contains(low, "deployment") && resp.StatusCode == http.StatusNotFound, strings.Contains(low, "unknown_model"):
		say("model_not_found", fmt.Sprintf("There is no deployment %q %s", model, where),
			"Use the name of the deployment, not of the model. One made just now works after some minutes. "+anotherModel)
		p.down = true
	case strings.Contains(low, "api version"), strings.Contains(low, "api-version"):
		say("invalid_request", "Azure does not know the api-version "+t.a.APIVersion, "Remove OPENAI_API_VERSION and apiVersion to use the current one, or set one that Azure lists, then run: onlybash restart")
	case resp.StatusCode == http.StatusTooManyRequests:
		p.What, p.Do = fmt.Sprintf("The deployment %q %s has used up its tokens per minute", model, where)+h,
			"Wait a little and send it again, pick another model with /model, or raise the deployment's quota in the Foundry portal."
	}
	return p, false
}

func (t *azureAttempt) unreachable(cfg ProviderConfig, err error) error {
	p, ok := connectionProblem(cfg, err).(*Problem) //nolint:errorlint // connectionProblem's own
	if !ok {
		return err
	}
	var dns *net.DNSError
	if errors.As(err, &dns) && dns.IsNotFound {
		p.What = "There is no Azure resource " + "at " + t.a.root()
	}
	p.Do = "Check the network, and the name of the resource in " + t.a.EndpointEnv + "; then run: onlybash restart"
	return p
}

// projectURL is the address of the resource's default project, "" for an
// address that is no resource.
func (a *Azure) projectURL() *url.URL {
	u, err := url.Parse(a.root())
	if err != nil {
		return nil
	}
	name, rest, _ := strings.Cut(u.Host, ".")
	switch {
	case rest == "openai.azure.com", rest == "services.ai.azure.com", rest == "cognitiveservices.azure.com":
		u.Host = name + ".services.ai.azure.com"
	case !a.NoAuth && u.Hostname() != "localhost" && !net.ParseIP(u.Hostname()).IsLoopback():
		return nil
	}
	u.Path += "/api/projects/_project"
	return u
}

// list is the deployments of the resource's default project, as the Foundry
// API gives them. Azure tells them to a sign-in, not to a key.
func (a *Azure) list(ctx context.Context, cfg ProviderConfig) ([]ModelInfo, error) {
	at := a.projectURL()
	if at == nil || cfg.APIKey != "" && !envvar.Set(a.TokenEnv) {
		return nil, a.noList(cfg)
	}
	var ids []string
	t := &azureAttempt{a: a}
	next := at.String() + "/deployments?api-version=v1"
	for range 20 {
		r, err := http.NewRequestWithContext(ctx, http.MethodGet, next, nil)
		if err != nil {
			return nil, err
		}
		if err := t.authorize(ctx, cfg, r); err != nil {
			if no := (*cloud.CredentialError)(nil); errors.As(err, &no) {
				return nil, credentialProblem(cfg, no)
			}
			return nil, err
		}
		resp, err := staying(clientOr(cfg.HTTPClient)).Do(r)
		if err != nil {
			return nil, t.unreachable(cfg, err)
		}
		raw, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
		_ = resp.Body.Close()
		switch {
		case err != nil:
			return nil, connectionProblem(cfg, err)
		case resp.StatusCode == http.StatusNotFound: // it has no project
			return nil, a.noList(cfg)
		case resp.StatusCode != http.StatusOK:
			problem, _ := t.refused(cfg, "", resp, raw)
			return nil, problem
		}
		var page struct {
			Value []struct {
				Name      string `json:"name"`
				Publisher string `json:"modelPublisher"`
				Model     string `json:"modelName"`
			} `json:"value"`
			Next string `json:"nextLink"`
		}
		if err := json.Unmarshal(raw, &page); err != nil {
			return nil, notAPIProblem(cfg, next, raw, err)
		}
		for _, d := range page.Value {
			anthropic := strings.EqualFold(d.Publisher, "anthropic")
			if d.Name != "" && anthropic == (cfg.wire() == WireAnthropic) && !strings.Contains(strings.ToLower(d.Model), "embedding") {
				ids = append(ids, d.Name)
			}
		}
		// The token goes to the same host only.
		n, err := url.Parse(page.Next)
		if page.Next == "" || err != nil || n.Host != at.Host || n.Scheme != at.Scheme {
			break
		}
		next = page.Next
	}
	sort.Strings(ids)
	ids = slices.Compact(ids)
	out := make([]ModelInfo, len(ids))
	for i, id := range ids {
		out[i].ID = id
	}
	return out, nil
}

func (a *Azure) noList(cfg ProviderConfig) error {
	who := cfg.displayName()
	return &Problem{who: who, What: "Azure does not list the deployments of this resource for a key", kind: ErrInvalidRequest,
		Do: "Name yours: onlybash config set providers." + who + `.models '["DEPLOYMENT"]' · or sign in with az login instead of the key.`}
}
