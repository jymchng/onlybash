package model

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
)

// googleAt stands in for Google Cloud as its public documentation describes
// it, the token included.
type googleAt struct {
	*httptest.Server
	t      *testing.T
	token  string // the one that is taken
	gives  string // the one that the machine's service account gets
	answer func(w http.ResponseWriter, r *http.Request, body map[string]any)
}

func vertexStandIn(t *testing.T) *googleAt {
	t.Helper()
	home := t.TempDir()
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		for _, p := range []string{"GOOGLE_", "GCLOUD_", "CLOUDSDK_", "ANTHROPIC_VERTEX", "VERTEX_", "CLOUD_ML"} {
			if strings.HasPrefix(name, p) {
				t.Setenv(name, "")
			}
		}
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("APPDATA", home)
	s := &googleAt{t: t, token: "ya29.good", gives: "ya29.good"}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/computeMetadata/") {
			w.Header().Set("Metadata-Flavor", "Google")
			fmt.Fprintf(w, `{"access_token":%q,"expires_in":3000}`, s.gives)
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+s.token {
			googleRefuses(w, 401, "UNAUTHENTICATED", "ACCESS_TOKEN_EXPIRED", "Request had invalid authentication credentials. "+r.Header.Get("Authorization"))
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		s.answer(w, r, body)
	}))
	t.Cleanup(s.Close)
	t.Setenv("GCE_METADATA_HOST", strings.TrimPrefix(s.URL, "http://"))
	return s
}

func (s *googleAt) config(o VertexOptions) ProviderConfig {
	o.BaseURL, o.File = s.URL+"/v1", s.t.Name()
	if o.Project == "" {
		o.Project = "p-one"
	}
	if o.Region == "" {
		o.Region = "global"
	}
	return ProviderConfig{Name: "vertex", Wire: WireAnthropic, KeyOptional: true, Cloud: NewVertex(o)}
}

func googleRefuses(w http.ResponseWriter, status int, code, reason, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	e := map[string]any{"code": status, "message": msg, "status": code}
	if reason != "" {
		e["details"] = []any{map[string]string{"@type": "type.googleapis.com/google.rpc.ErrorInfo", "reason": reason}}
	}
	_ = json.NewEncoder(w).Encode([]any{map[string]any{"error": e}})
}

func writeSSE(w http.ResponseWriter, events []string) {
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	for _, e := range events {
		var kind struct{ Type string }
		_ = json.Unmarshal([]byte(e), &kind)
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", kind.Type, e)
	}
}

func TestVertexTurn(t *testing.T) {
	s := vertexStandIn(t)
	var got map[string]any
	s.answer = func(w http.ResponseWriter, r *http.Request, body map[string]any) {
		got = body
		if r.URL.Path != "/v1/projects/p-one/locations/global/publishers/anthropic/models/claude-thing-9@20260101:streamRawPredict" || r.Header.Get("Anthropic-Beta") != "one-beta,two-beta" {
			t.Errorf("%s %v", r.URL.Path, r.Header)
		}
		writeSSE(w, claudeEvents)
	}
	cfg := s.config(VertexOptions{})
	cfg.Headers = map[string]string{"anthropic-beta": "one-beta"}
	cfg.Reasoning = ReasoningConfig{Replay: ReplayThinking}
	p, err := NewFromConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	req := Request{Model: "claude-thing-9@20260101", System: "Be brief.", MaxTokens: 1000,
		Tools:    []ToolSchema{{Name: "bash", Description: "Runs a command", Parameters: map[string]any{"type": "object"}}},
		Messages: []Message{{Role: RoleUser, Content: "What is this?", Images: []Image{{MediaType: "image/png", Data: "iVBO"}}}}}
	text := ""
	ctx := WithBetas(context.Background(), "two-beta")
	out, err := p.(StreamingProvider).CompleteStream(ctx, req, StreamHandler{Text: func(s string) { text += s }})
	if err != nil {
		t.Fatal(err)
	}
	if text != "Héllo there" || len(out.Message.ToolCalls) != 1 || out.Usage.CacheRead != 7 {
		t.Errorf("%q %+v", text, out)
	}
	all, _ := json.Marshal(got)
	if got["model"] != nil {
		t.Error("model is in the body")
	}
	for _, w := range []string{`"anthropic_version":"vertex-2023-10-16"`, `"stream":true`, `"cache_control"`, `"media_type":"image/png"`} {
		if !bytes.Contains(all, []byte(w)) {
			t.Errorf("%s is missing in %s", w, all)
		}
	}
	if bytes.Contains(all, []byte("anthropic_beta")) {
		t.Error("the betas are a header here")
	}
	req.Messages = append(req.Messages, out.Message, Message{Role: RoleTool, ToolCallID: "toolu_1", Content: "a.txt"})
	if _, err := p.(StreamingProvider).CompleteStream(ctx, req, StreamHandler{}); err != nil {
		t.Fatal(err)
	}
	if all, _ = json.Marshal(got); !bytes.Contains(all, []byte(`"signature":"SIG=="`)) {
		t.Errorf("the thinking did not go back: %s", all)
	}
}

// A token that Google no longer takes is replaced, or the person's command
// signs in, and the turn goes on.
func TestVertexSessionEnds(t *testing.T) {
	s := vertexStandIn(t)
	s.answer = func(w http.ResponseWriter, _ *http.Request, _ map[string]any) { writeSSE(w, claudeEvents) }
	s.gives = "ya29.old"
	_, err := askCloud(s.config(VertexOptions{}), "claude-x")
	wantWords(t, err, "no longer takes the credentials of the machine's service account", "gcloud auth application-default login")
	if strings.Contains(err.Error(), "ya29") {
		t.Errorf("the token is in %v", err)
	}
	cfg := s.config(VertexOptions{Region: "us"})
	s.token = "ya29.old"
	if _, err := askCloud(cfg, "claude-x"); err != nil {
		t.Fatal(err)
	}
	s.token, s.gives = "ya29.new", "ya29.new"
	if _, err := askCloud(cfg, "claude-x"); err != nil {
		t.Fatal(err)
	}
}

func TestVertexMistakes(t *testing.T) {
	t.Setenv("ONLYBASH_MAX_RETRIES", "0")
	for _, c := range []struct {
		name              string
		status            int
		code, reason, msg string
		words             []string
		kind              string
		down              bool
	}{
		{"role", 403, "PERMISSION_DENIED", "IAM_PERMISSION_DENIED", "Permission 'aiplatform.endpoints.predict' denied on resource '//aiplatform.googleapis.com/projects/p-one' (or it may not exist).",
			[]string{"may not use the model", "roles/aiplatform.user", "project p-one"}, "authentication_failed", false},
		{"api off", 403, "PERMISSION_DENIED", "SERVICE_DISABLED", "Agent Platform API has not been used in project 1 before or it is disabled.",
			[]string{"not switched on in the project p-one", "gcloud services enable aiplatform.googleapis.com"}, "authentication_failed", false},
		{"data sharing", 403, "PERMISSION_DENIED", "", "Model claude-x requires data sharing", []string{"data sharing", "Model Garden"}, "", true},
		{"project", 400, "INVALID_ARGUMENT", "CONSUMER_INVALID", "Project not found", []string{"does not know the project p-one", "ANTHROPIC_VERTEX_PROJECT_ID"}, "authentication_failed", false},
		{"not enabled", 404, "NOT_FOUND", "", "Publisher Model `x` was not found or your project does not have access to it.",
			[]string{`no model "claude-x"`, "location global", "Model Garden", "CLOUD_ML_REGION", "/model"}, "model_not_found", true},
		{"wrong region", 400, "FAILED_PRECONDITION", "", "Publisher Model is not servable in region europe-west9.", []string{"CLOUD_ML_REGION"}, "model_not_found", true},
		{"quota", 429, "RESOURCE_EXHAUSTED", "", "Quota exceeded for aiplatform.googleapis.com/online_prediction_input_tokens_per_minute_per_base_model", []string{"quota", "is used up", "Google Cloud console"}, "rate_limit", false},
		{"too long", 400, "INVALID_ARGUMENT", "", "Prompt is too long", []string{"too long for the model"}, "invalid_request", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := vertexStandIn(t)
			s.answer = func(w http.ResponseWriter, _ *http.Request, _ map[string]any) {
				googleRefuses(w, c.status, c.code, c.reason, c.msg)
			}
			_, err := askCloud(s.config(VertexOptions{}), "claude-x")
			wantWords(t, err, c.words...)
			if kind, _ := FailureKind(err); c.kind != "" && kind != c.kind {
				t.Errorf("kind %s", kind)
			}
			if errors.Is(err, ErrUnavailable) != c.down {
				t.Errorf("another model may do: %t", !c.down)
			}
		})
	}
	s := vertexStandIn(t)
	cfg := s.config(VertexOptions{})
	cfg.Cloud = NewVertex(VertexOptions{Region: "global"})
	_, err := askCloud(cfg, "claude-x")
	wantWords(t, err, "which Google Cloud project", "ANTHROPIC_VERTEX_PROJECT_ID")
}

func TestVertexAddresses(t *testing.T) {
	vertexStandIn(t)
	v := NewVertex(VertexOptions{Region: "global", Project: "p-one"})
	for region, want := range map[string]string{
		"global": "https://aiplatform.googleapis.com/v1", "eu": "https://aiplatform.eu.rep.googleapis.com/v1", "us": "https://aiplatform.us.rep.googleapis.com/v1",
		"us-east5": "https://us-east5-aiplatform.googleapis.com/v1",
	} {
		if v.root(region) != want {
			t.Errorf("%s: %s", region, v.root(region))
		}
	}
	t.Setenv("VERTEX_REGION_CLAUDE_HAIKU_4_5", "europe-west1")
	t.Setenv("VERTEX_REGION_CLAUDE_4_6_OPUS", "us-east5")
	t.Setenv("VERTEX_REGION_CLAUDE_4_6_SONNET", "evil.example/x")
	for model, want := range map[string]string{"claude-haiku-4-5@20251001": "europe-west1", "claude-opus-4-6": "us-east5", "claude-sonnet-4-6": "global", "claude-opus-5-6": "global", "other": "global"} {
		if got := v.regionOf(model); got != want {
			t.Errorf("%s: %s", model, got)
		}
	}
	t.Setenv("CLOUD_ML_REGION", "evil.example/")
	if VertexRegion() != "us-east5" {
		t.Error(VertexRegion())
	}
}

func TestVertexModels(t *testing.T) {
	s := vertexStandIn(t)
	s.answer = func(w http.ResponseWriter, r *http.Request, _ map[string]any) {
		if r.URL.Path != "/v1beta1/publishers/anthropic/models" || r.Header.Get("X-Goog-User-Project") != "p-one" {
			t.Errorf("%s %v", r.URL, r.Header)
		}
		if r.URL.Query().Get("pageToken") == "" {
			fmt.Fprint(w, `{"nextPageToken":"two/=","publisherModels":[{"name":"publishers/anthropic/models/claude-haiku-4-5","versionId":"20251001"},{"name":"publishers/anthropic/models/claude-opus-5-6","versionId":"default"}]}`)
			return
		}
		fmt.Fprint(w, `{"publisherModels":[{"name":"publishers/anthropic/models/claude-opus-5-5"}]}`)
	}
	ids, err := ListModels(context.Background(), s.config(VertexOptions{}))
	if want := []string{"claude-opus-5-6", "claude-opus-5-5", "claude-haiku-4-5@20251001"}; err != nil || !slices.Equal(ids, want) {
		t.Errorf("%q %v", ids, err)
	}
}
