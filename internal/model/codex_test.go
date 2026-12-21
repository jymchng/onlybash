package model

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCodexStreamWithoutContentType(t *testing.T) {
	var got map[string]any
	var hdr http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hdr = r.Header.Clone()
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &got)
		// Measured: a successful stream may carry no content-type.
		w.Header()["Content-Type"] = nil
		_, _ = io.WriteString(w, "event: response.created\ndata: {\"type\":\"response.created\"}\n\n"+
			"data: {\"type\":\"response.output_text.delta\",\"delta\":\"Hel\"}\n\n"+
			"data: {\"type\":\"response.output_text.delta\",\"delta\":\"lo\"}\n\n"+
			"data: {\"type\":\"response.output_item.done\",\"item\":{\"type\":\"function_call\",\"name\":\"bash\",\"arguments\":\"{\\\"cmd\\\":\\\"ls\\\"}\",\"call_id\":\"c1\"}}\n\n"+
			"data: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\",\"usage\":{\"input_tokens\":7,\"output_tokens\":3}}}\n\n")
	}))
	defer srv.Close()
	p, err := NewFromConfig(ProviderConfig{Name: "chatgpt", Wire: WireCodex, Model: "gpt-5", BaseURL: srv.URL,
		TokenSource: func(context.Context) (string, string, error) { return "tok", "acct", nil }})
	if err != nil {
		t.Fatal(err)
	}
	resp, err := p.Complete(context.Background(), Request{System: "be brief", Effort: "medium",
		Messages: []Message{{Role: RoleUser, Content: "hi"}},
		Tools:    []ToolSchema{{Name: "bash", Parameters: map[string]any{"type": "object"}}}})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Message.Content != "Hello" || len(resp.Message.ToolCalls) != 1 || resp.Message.ToolCalls[0].ID != "c1" ||
		resp.Usage.InputTokens != 7 || resp.StopReason != "tool_use" {
		t.Fatalf("resp = %+v", resp)
	}
	if r, _ := got["reasoning"].(map[string]any); r["effort"] != "medium" {
		t.Fatalf("reasoning = %v", got["reasoning"])
	}
	if got["store"] != false || got["stream"] != true || got["instructions"] != "be brief" {
		t.Fatalf("body = %v", got)
	}
	if hdr.Get("chatgpt-account-id") != "acct" || hdr.Get("Authorization") != "Bearer tok" || hdr.Get("openai-beta") == "" {
		t.Fatalf("headers = %v", hdr)
	}
	tools := got["tools"].([]any)[0].(map[string]any)
	if tools["type"] != "function" || tools["name"] != "bash" {
		t.Fatalf("tools not flat: %v", tools)
	}
}

func TestOpenAIExactBaseURLAndListModels(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		if r.Header.Get("api-key") != "k" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = io.WriteString(w, `{"data":[{"id":"b-model"},{"id":"a-model"}]}`)
	}))
	defer srv.Close()
	ids, err := ListModels(context.Background(), ProviderConfig{Name: "gemini", Wire: WireOpenAI,
		BaseURL: srv.URL + "/v1beta/openai", ExactBaseURL: true, APIKey: "k", AuthHeader: "api-key"})
	if err != nil {
		t.Fatal(err)
	}
	// The provider's own order is kept: its first model is the default.
	if len(ids) != 2 || ids[0] != "b-model" || paths[0] != "/v1beta/openai/models" {
		t.Fatalf("ids %v paths %v", ids, paths)
	}
}

func TestCodexHTTPErrorNamesTheCause(t *testing.T) {
	err := codexHTTPError(400, "gpt-5", []byte(`{"error":{"message":"The model gpt-5 does not exist or you do not have access to it.","type":"invalid_request_error","code":"model_not_found"}}`))
	if s := err.Error(); !strings.Contains(s, `model "gpt-5" is not available`) || !strings.Contains(s, "/model") {
		t.Fatalf("err = %v", err)
	}
	err = codexHTTPError(400, "x", []byte(`{"detail":"Instructions are not valid"}`))
	if s := err.Error(); !strings.Contains(s, "Instructions are not valid") {
		t.Fatalf("err = %v", err)
	}
}

func TestCodexPickerVisibilityAndPriority(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/models" || r.URL.Query().Get("client_version") != "0.177.3" {
			t.Errorf("unexpected catalogue URL %s", r.URL)
		}
		_, _ = io.WriteString(w, `{"models":[{"slug":"internal","visibility":"hide","priority":0},{"id":"legacy"},{"slug":"second","visibility":"list","priority":4},{"slug":"first","visibility":"list","priority":1},{"slug":"tied","priority":4}],"data":[{"id":"internal"},{"id":"first"},{"id":"extra"}]}`)
	}))
	defer srv.Close()
	ids, err := ListModels(context.Background(), ProviderConfig{Name: "chatgpt", Wire: WireCodex, BaseURL: srv.URL, TokenSource: func(context.Context) (string, string, error) { return "token", "account", nil }})
	if err != nil || strings.Join(ids, ",") != "first,second,tied,legacy,extra" {
		t.Fatalf("ids %v, err %v", ids, err)
	}
}

func TestCodexStreamNestedUsageLimitDiagnostic(t *testing.T) {
	t.Parallel()

	const message = "You've hit your usage limit. Try again later."
	stream := "event: error\ndata: {\"type\":\"error\",\"error\":{\"type\":\"usage_limit_reached\",\"message\":\"" + message + "\"}}\n\n"
	_, err := parseCodexStream(strings.NewReader(stream), "gpt-5", &streamState{})
	if err == nil {
		t.Fatal("expected an error for nested usage_limit_reached SSE event")
	}
	if diagnostic := err.Error(); !strings.Contains(diagnostic, "usage_limit_reached") || !strings.Contains(diagnostic, message) {
		t.Fatalf("nested SSE diagnostic lost: got %q; want usage_limit_reached and %q", diagnostic, message)
	}
}

func TestCodexSignInGuidanceUsesCodexCommand(t *testing.T) {
	t.Parallel()
	_, missing := NewCodex(ProviderConfig{})
	refused := codexHTTPError(http.StatusUnauthorized, "test-model", []byte(`{"error":{"message":"expired"}}`))
	for _, err := range []error{missing, refused} {
		if err == nil || !strings.Contains(err.Error(), "onlybash auth login codex") || strings.Contains(err.Error(), "auth login chatgpt") {
			t.Fatalf("guidance: %v", err)
		}
	}
}
