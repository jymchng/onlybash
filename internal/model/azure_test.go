package model

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
)

// azureAt stands in for a resource at Azure as its public documentation
// describes it.
func azureStandIn(t *testing.T, answer http.HandlerFunc) (*httptest.Server, func(o AzureOptions, wire Wire) ProviderConfig) {
	t.Helper()
	home := t.TempDir()
	for _, kv := range os.Environ() {
		if name, _, _ := strings.Cut(kv, "="); strings.HasPrefix(name, "AZURE_") || strings.HasPrefix(name, "IDENTITY_") {
			t.Setenv(name, "")
		}
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("PATH", home) // no az
	srv := httptest.NewServer(answer)
	t.Cleanup(srv.Close)
	t.Setenv("AZURE_POD_IDENTITY_AUTHORITY_HOST", srv.URL+"/machine")
	return srv, func(o AzureOptions, wire Wire) ProviderConfig {
		o.Endpoint, o.EndpointEnv = srv.URL+o.Endpoint, "AZURE_OPENAI_ENDPOINT"
		return ProviderConfig{Name: "azure", Wire: wire, KeyOptional: true, Cloud: NewAzure(o)}
	}
}

const chatAnswer = `{"choices":[{"message":{"role":"assistant","content":"hello"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":1}}`

// The key goes into Azure's own header; the address has the deployment and
// the api-version when the person asks for a dated one, and the v1 path else.
func TestAzureOpenAIRequests(t *testing.T) {
	want, header := "", ""
	_, config := azureStandIn(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RequestURI() != want || r.Header.Get(header) == "" || r.Header.Get("Api-Key") != "" && r.Header.Get("Authorization") != "" {
			t.Errorf("%s %v, want %s", r.URL.RequestURI(), r.Header, want)
		}
		var body struct {
			Model  string
			Stream bool
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.Model != "my-deployment" {
			t.Errorf("model %q", body.Model)
		}
		if body.Stream {
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, `data: {"choices":[],"prompt_filter_results":[{"prompt_index":0}]}`+"\n\n"+`data: {"choices":[{"delta":{"content":"hel"}}]}`+"\n\n"+`data: {"choices":[{"delta":{"content":"lo"},"finish_reason":"stop"}]}`+"\n\ndata: [DONE]\n\n")
			return
		}
		fmt.Fprint(w, chatAnswer)
	})
	for _, c := range []struct{ path, version, want string }{
		{"", "", "/openai/v1/chat/completions"},
		{"/", "", "/openai/v1/chat/completions"},
		{"/openai/v1/", "", "/openai/v1/chat/completions"},
		{"", "preview", "/openai/v1/chat/completions?api-version=preview"},
		{"", "2024-10-21", "/openai/deployments/my-deployment/chat/completions?api-version=2024-10-21"},
		{"/openai", "2025-04-01-preview", "/openai/deployments/my-deployment/chat/completions?api-version=2025-04-01-preview"},
		{"", "2024-10-21&x=y", "/openai/v1/chat/completions"},
		{"/gateway/v1", "", "/gateway/v1/chat/completions"},
		{"/openai/deployments/my-deployment/", "2024-10-21", "/openai/deployments/my-deployment/chat/completions?api-version=2024-10-21"},
	} {
		want, header = c.want, "Api-Key"
		cfg := config(AzureOptions{Endpoint: c.path, APIVersion: c.version, TokenEnv: "AZURE_OPENAI_AD_TOKEN"}, WireOpenAI)
		cfg.APIKey = "the-key"
		p, err := NewFromConfig(cfg)
		if err != nil {
			t.Fatal(err)
		}
		req := Request{Model: "my-deployment", Messages: []Message{{Role: RoleUser, Content: "hi"}}}
		if out, err := p.Complete(context.Background(), req); err != nil || out.Message.Content != "hello" {
			t.Errorf("%+v %v", out, err)
		}
		text := ""
		if _, err := p.(StreamingProvider).CompleteStream(context.Background(), req, StreamHandler{Text: func(s string) { text += s }}); err != nil || text != "hello" {
			t.Errorf("%q %v", text, err)
		}
	}
	header = "Authorization"
	t.Setenv("AZURE_OPENAI_AD_TOKEN", "a-token")
	cfg := config(AzureOptions{APIVersion: "2024-10-21", TokenEnv: "AZURE_OPENAI_AD_TOKEN"}, WireOpenAI)
	cfg.APIKey = "the-key"
	want = "/openai/deployments/my-deployment/chat/completions?api-version=2024-10-21"
	if _, err := askCloud(cfg, "my-deployment"); err != nil {
		t.Error(err)
	}
}

// Anthropic's models at a Foundry resource: the Messages API with Azure's
// credentials. A token that ends is replaced within the turn.
func TestFoundryTurn(t *testing.T) {
	token, takes := "one", "Bearer one"
	_, config := azureStandIn(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/machine/") {
			fmt.Fprintf(w, `{"access_token":%q,"expires_in":"3599"}`, token)
			return
		}
		if r.Header.Get("Authorization") != takes {
			w.WriteHeader(401)
			fmt.Fprint(w, `{"error":{"code":"401","message":"Access denied due to invalid subscription key or wrong API endpoint."}}`)
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if r.URL.Path != "/anthropic/v1/messages" || r.Header.Get("Anthropic-Version") != "2023-06-01" || r.Header.Get("Anthropic-Beta") != "a-beta" || body["model"] != "my-claude" {
			t.Errorf("%s %v %v", r.URL.Path, r.Header, body)
		}
		writeSSE(w, claudeEvents)
	})
	p, err := NewFromConfig(config(AzureOptions{Endpoint: "/anthropic"}, WireAnthropic))
	if err != nil {
		t.Fatal(err)
	}
	ctx := WithBetas(context.Background(), "a-beta")
	turn := func() error {
		out, err := p.Complete(ctx, Request{Model: "my-claude", Messages: []Message{{Role: RoleUser, Content: "hi"}}})
		if err == nil && out.Message.Content != "Héllo there" {
			t.Errorf("%+v", out)
		}
		return err
	}
	if err := turn(); err != nil {
		t.Fatal(err)
	}
	token, takes = "two", "Bearer two"
	if err := turn(); err != nil {
		t.Fatal(err)
	}
	takes = "Bearer three"
	wantWords(t, turn(), "does not take the token of the machine's managed identity", "az login")
}

func TestFoundryAddresses(t *testing.T) {
	for endpoint, want := range map[string]string{
		"https://team.services.ai.azure.com/anthropic/": "https://team.services.ai.azure.com/anthropic/v1/messages",
		"https://team.services.ai.azure.com":            "https://team.services.ai.azure.com/anthropic/v1/messages",
		"https://gw.example/foundry/v1":                 "https://gw.example/foundry/v1/messages",
	} {
		if got := NewAzure(AzureOptions{Endpoint: endpoint}).messagesURL(); got != want {
			t.Errorf("%s: %s", endpoint, got)
		}
	}
}

func TestAzureMistakes(t *testing.T) {
	t.Setenv("ONLYBASH_MAX_RETRIES", "0")
	for _, c := range []struct {
		name    string
		status  int
		body    string
		token   bool
		version string
		words   []string
		kind    string
		down    bool
	}{
		{"key", 401, `{"error":{"code":"401","message":"Access denied due to invalid subscription key or wrong API endpoint. Make sure to provide a valid key"}}`, false, "", []string{"AZURE_OPENAI_ENDPOINT", "belongs to one resource"}, "authentication_failed", false},
		{"token", 401, `{"error":{"code":"Unauthorized","message":"Access token is missing, invalid, audience is incorrect, or have expired."}}`, true, "", []string{"does not take the token in MY_TOKEN", "onlybash restart"}, "authentication_failed", false},
		{"role", 403, `{"error":{"code":"PermissionDenied","message":"The principal lacks the required data action"}}`, true, "", []string{"may not use the model", "Cognitive Services User"}, "authentication_failed", false},
		{"network", 403, `{"error":{"code":"AccessDenied","message":"Access denied due to Virtual Network/Firewall rules."}}`, false, "", []string{"no requests from this network"}, "", false},
		{"deployment", 404, `{"error":{"code":"DeploymentNotFound","message":"The API deployment for this resource does not exist."}}`, false, "", []string{`no deployment "my-deployment"`, "name of the deployment, not of the model"}, "model_not_found", true},
		{"version", 400, `{"error":{"code":"BadRequest","message":"API version not supported"}}`, false, "2020-01-01", []string{"api-version 2020-01-01", "OPENAI_API_VERSION"}, "", false},
		{"quota", 429, `{"error":{"code":"RateLimitReached","message":"Requests have exceeded token rate limit"}}`, false, "", []string{"tokens per minute", "Foundry portal"}, "rate_limit", false},
		{"subdomain", 400, `{"error":{"code":"BadRequest","message":"Please provide a custom subdomain for token authentication, otherwise API key is required."}}`, true, "", []string{"takes a key only", "NAME.openai.azure.com"}, "authentication_failed", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, config := azureStandIn(t, func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(c.status)
				fmt.Fprint(w, c.body)
			})
			cfg := config(AzureOptions{APIVersion: c.version, TokenEnv: "MY_TOKEN"}, WireOpenAI)
			cfg.APIKey = "the-key"
			if c.token {
				t.Setenv("MY_TOKEN", "a-token")
			}
			_, err := askCloud(cfg, "my-deployment")
			wantWords(t, err, c.words...)
			if strings.Contains(err.Error(), "the-key") || strings.Contains(err.Error(), "a-token") {
				t.Errorf("a credential: %v", err)
			}
			if kind, _ := FailureKind(err); c.kind != "" && kind != c.kind {
				t.Errorf("kind %s", kind)
			}
			if errors.Is(err, ErrUnavailable) != c.down {
				t.Errorf("another model may do: %t", !c.down)
			}
		})
	}
}

// Azure tells the deployments to a sign-in only.
func TestAzureDeployments(t *testing.T) {
	var srv *httptest.Server
	srv, config := azureStandIn(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Header.Get("Authorization") != "Bearer a-token":
			t.Errorf("%v", r.Header)
		case r.URL.Path != "/api/projects/_project/deployments" || r.URL.Query().Get("api-version") != "v1":
			t.Errorf("%s", r.URL)
		case r.URL.Query().Get("page") == "":
			fmt.Fprintf(w, `{"value":[{"type":"ModelDeployment","name":"gpt-team","modelName":"gpt-x","modelPublisher":"OpenAI"},{"name":"vectors","modelName":"text-embedding-3-large","modelPublisher":"OpenAI"},
			  {"name":"claude-team","modelName":"claude-x","modelPublisher":"Anthropic"}],"nextLink":%q}`, srv.URL+"/api/projects/_project/deployments?api-version=v1&page=2")
		default:
			fmt.Fprint(w, `{"value":[{"name":"deep","modelName":"DeepSeek-X","modelPublisher":"DeepSeek"}],"nextLink":"https://evil.example/steal"}`)
		}
	})
	t.Setenv("MY_TOKEN", "a-token")
	for wire, want := range map[Wire][]string{WireOpenAI: {"deep", "gpt-team"}, WireAnthropic: {"claude-team"}} {
		if ids, err := ListModels(context.Background(), config(AzureOptions{TokenEnv: "MY_TOKEN"}, wire)); err != nil || !slices.Equal(ids, want) {
			t.Errorf("%q %v", ids, err)
		}
	}
	t.Setenv("MY_TOKEN", "")
	cfg := config(AzureOptions{TokenEnv: "MY_TOKEN"}, WireOpenAI)
	cfg.APIKey = "the-key"
	_, err := ListModels(context.Background(), cfg)
	wantWords(t, err, "does not list the deployments", "providers.azure.models", "az login")
	for endpoint, want := range map[string]string{
		"https://team.openai.azure.com/openai/v1/": "https://team.services.ai.azure.com/api/projects/_project", "https://gw.example/azure": "",
	} {
		got := NewAzure(AzureOptions{Endpoint: endpoint}).projectURL()
		if want == "" && got != nil || want != "" && got.String() != want {
			t.Errorf("%s: %v", endpoint, got)
		}
	}
}

// A deployment that takes tools only by way of the Responses API is asked
// there: at the resource's own address with the current API.
func TestAzureNamesTheResponsesAPI(t *testing.T) {
	var asked []string
	_, config := azureStandIn(t, func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.RequestURI()+" "+r.Header.Get("Authorization"))
		if !strings.HasSuffix(r.URL.Path, "/responses") {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":{"message":"Function tools with reasoning_effort are not supported for m in /v1/chat/completions. To use function tools, use /v1/responses or set reasoning_effort to 'none'.","type":"invalid_request_error"}}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, `data: {"type":"response.completed","response":{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"hi"}]}]}}`+"\n\n")
	})
	t.Setenv("AZURE_OPENAI_AD_TOKEN", "tok")
	for _, c := range []struct {
		path, version string
		works         bool
	}{{"", "", true}, {"/openai/v1", "preview", true}, {"", "2024-10-21", false}, {"/gateway/v1", "", false}} {
		asked = nil
		p, err := NewFromConfig(config(AzureOptions{Endpoint: c.path, APIVersion: c.version, TokenEnv: "AZURE_OPENAI_AD_TOKEN"}, WireOpenAI))
		if err != nil {
			t.Fatal(err)
		}
		out, err := p.Complete(context.Background(), Request{Model: "dep" + c.path + c.version, Effort: "high", Messages: []Message{{Role: RoleUser, Content: "hello"}}})
		last := asked[len(asked)-1]
		if works := err == nil && out.Message.Content == "hi"; works != c.works || works != strings.HasPrefix(last, "/openai/v1/responses") || !strings.HasSuffix(last, "Bearer tok") {
			t.Errorf("%+v: %v, asked %q", c, err, asked)
		}
	}
}
