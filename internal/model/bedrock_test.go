package model

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/cloud/aws"
)

// awsAt stands in for Amazon Bedrock as its public documentation describes
// it: signatures are checked on what arrived, answers are event streams.
type awsAt struct {
	*httptest.Server
	t      *testing.T
	creds  aws.Credentials
	key    string // a Bedrock API key instead
	answer func(w http.ResponseWriter, r *http.Request, body map[string]any)
	asked  []*http.Request
}

func bedrockStandIn(t *testing.T) *awsAt {
	t.Helper()
	home := t.TempDir()
	for _, kv := range os.Environ() {
		if name, _, _ := strings.Cut(kv, "="); strings.HasPrefix(name, "AWS_") {
			t.Setenv(name, "")
		}
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("AWS_EC2_METADATA_DISABLED", "true")
	s := &awsAt{t: t, creds: aws.Credentials{AccessKeyID: "AKIDEXAMPLE", SecretAccessKey: "wJalrXUtnFEMI/K7MDENG+bPxRfiCYEXAMPLEKEY", SessionToken: "TOKEN/of+a==session"}}
	t.Setenv("AWS_ACCESS_KEY_ID", s.creds.AccessKeyID)
	t.Setenv("AWS_SECRET_ACCESS_KEY", s.creds.SecretAccessKey)
	t.Setenv("AWS_SESSION_TOKEN", s.creds.SessionToken)
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.Close)
	return s
}

func (s *awsAt) config(o BedrockOptions) ProviderConfig {
	if o.Region == "" {
		o.Region = "eu-west-1"
	}
	o.BaseURL, o.Prefix, o.Profile = s.URL, RegionPrefix(o.Region, ""), s.t.Name()
	return ProviderConfig{Name: "bedrock", Wire: WireAnthropic, KeyOptional: true, Cloud: NewBedrock(o)}
}

func (s *awsAt) serve(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	s.asked = append(s.asked, r)
	if s.key != "" {
		if r.Header.Get("Authorization") != "Bearer "+s.key {
			awsRefuses(w, http.StatusForbidden, "AccessDeniedException", "Authentication failed: Please make sure your API Key is valid. "+r.Header.Get("Authorization"))
			return
		}
	} else if !s.signed(r, raw) {
		return
	}
	var body map[string]any
	_ = json.Unmarshal(raw, &body)
	s.answer(w, r, body)
}

// signed makes the signature again from what arrived.
func (s *awsAt) signed(r *http.Request, raw []byte) bool {
	got := r.Header.Get("Authorization")
	at, err := time.Parse("20060102T150405Z", r.Header.Get("X-Amz-Date"))
	if err != nil {
		s.t.Errorf("no date: %v", r.Header)
		return false
	}
	_, names, _ := strings.Cut(got, "SignedHeaders=")
	names, _, _ = strings.Cut(names, ",")
	again, _ := http.NewRequest(r.Method, "http://"+r.Host+r.URL.RequestURI(), nil)
	for name, v := range r.Header {
		if slices.Contains(strings.Split(names, ";"), strings.ToLower(name)) {
			again.Header[name] = v
		}
	}
	_, scope, _ := strings.Cut(got, "Credential="+s.creds.AccessKeyID+"/")
	parts := strings.Split(scope, "/")
	if len(parts) < 3 || parts[2] != "bedrock" {
		s.t.Errorf("signed as %q", got)
		return false
	}
	aws.Sign(again, raw, s.creds, parts[1], "bedrock", at)
	if again.Header.Get("Authorization") != got {
		s.t.Errorf("the signature is not for what arrived:\n%s\n%s", got, again.Header.Get("Authorization"))
		return false
	}
	return true
}

func awsRefuses(w http.ResponseWriter, status int, code, msg string) {
	w.Header().Set("X-Amzn-Errortype", code+":http://internal.amazon.com/coral/com.amazon.bedrock/")
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"message": msg})
}

func chunk(data string) []byte {
	p, _ := json.Marshal(map[string]string{"bytes": base64.StdEncoding.EncodeToString([]byte(data)), "p": "abcdefgh"})
	return aws.AppendEvent(nil, map[string]string{":event-type": "chunk", ":content-type": "application/json", ":message-type": "event"}, p)
}

var claudeEvents = []string{
	`{"type":"message_start","message":{"id":"msg_bdrk_1","type":"message","role":"assistant","model":"claude-x","content":[],"usage":{"input_tokens":12,"cache_creation_input_tokens":5,"cache_read_input_tokens":7,"output_tokens":1}}}`,
	`{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"","signature":""}}`,
	`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"Let me look"}}`,
	`{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"SIG=="}}`,
	`{"type":"content_block_stop","index":0}`,
	`{"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}}`,
	`{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"Héllo "}}`,
	`{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"there"}}`,
	`{"type":"content_block_stop","index":1}`,
	`{"type":"content_block_start","index":2,"content_block":{"type":"tool_use","id":"toolu_1","name":"bash","input":{}}}`,
	`{"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta","partial_json":"{\"command\":"}}`,
	`{"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta","partial_json":"\"ls\"}"}}`,
	`{"type":"content_block_stop","index":2}`,
	`{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":42}}`,
	`{"type":"message_stop","amazon-bedrock-invocationMetrics":{"inputTokenCount":12}}`,
}

func streams(w http.ResponseWriter, events []string) {
	w.Header().Set("Content-Type", aws.StreamType)
	for _, e := range events {
		_, _ = w.Write(chunk(e))
		w.(http.Flusher).Flush()
	}
}

const profileID = "eu.anthropic.claude-thing-9-v1:0"

// A whole turn: streaming, tools, a picture, thinking that goes back
// unchanged, the prompt cache and the betas.
func TestBedrockTurn(t *testing.T) {
	s := bedrockStandIn(t)
	var got map[string]any
	s.answer = func(w http.ResponseWriter, r *http.Request, body map[string]any) {
		got = body
		if r.URL.EscapedPath() != "/model/eu.anthropic.claude-thing-9-v1%3A0/invoke-with-response-stream" || r.Header.Get("X-Amzn-Bedrock-Service-Tier") != "flex" || r.Header.Get("X-Amzn-Bedrock-GuardrailVersion") != "1" {
			t.Errorf("%s %v", r.URL.EscapedPath(), r.Header)
		}
		streams(w, claudeEvents)
	}
	cfg := s.config(BedrockOptions{Tier: "flex"})
	cfg.Headers = map[string]string{"anthropic-beta": "one-beta, two-beta", "X-Amzn-Bedrock-GuardrailVersion": "1"}
	cfg.Reasoning = ReasoningConfig{Replay: ReplayThinking}
	p, err := NewFromConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	req := Request{Model: profileID, System: "Be brief.", MaxTokens: 1000, Effort: "high",
		Tools:    []ToolSchema{{Name: "bash", Description: "Runs a command", Parameters: map[string]any{"type": "object"}}},
		Messages: []Message{{Role: RoleUser, Content: "What is this?", Images: []Image{{MediaType: "image/png", Data: "iVBO"}}}},
		Cache:    PromptCache{TTL: "1h"}}
	text := ""
	ctx := WithBetas(context.Background(), "two-beta,three-beta")
	out, err := p.(StreamingProvider).CompleteStream(ctx, req, StreamHandler{Text: func(s string) { text += s }})
	if err != nil {
		t.Fatal(err)
	}
	if text != "Héllo there" || out.Message.Content != text || len(out.Message.ToolCalls) != 1 || out.Message.ToolCalls[0].Arguments != `{"command":"ls"}` || out.StopReason != "tool_use" {
		t.Errorf("%q %+v", text, out)
	}
	if u := out.Usage; u.InputTokens != 12 || u.OutputTokens != 42 || u.CacheRead != 7 || u.CacheWrite != 5 {
		t.Errorf("%+v", u)
	}
	for _, k := range []string{"model", "stream"} {
		if got[k] != nil {
			t.Errorf("%s is in the body", k)
		}
	}
	all, _ := json.Marshal(got)
	for _, w := range []string{`"anthropic_version":"bedrock-2023-05-31"`, `"anthropic_beta":["one-beta","two-beta","three-beta"]`, `"max_tokens":1000`,
		`"cache_control":{"ttl":"1h","type":"ephemeral"}`, `"media_type":"image/png"`, `"name":"bash"`, `"output_config":{"effort":"high"}`} {
		if !bytes.Contains(all, []byte(w)) {
			t.Errorf("%s is missing in %s", w, all)
		}
	}

	req.Messages = append(req.Messages, out.Message, Message{Role: RoleTool, ToolCallID: "toolu_1", Content: "a.txt"})
	if _, err := p.Complete(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if all, _ = json.Marshal(got); !bytes.Contains(all, []byte(`{"signature":"SIG==","thinking":"Let me look","type":"thinking"}`)) || !bytes.Contains(all, []byte(`"tool_use_id":"toolu_1"`)) {
		t.Errorf("the thinking did not go back: %s", all)
	}
}

func askCloud(cfg ProviderConfig, model string) (*Response, error) {
	p, err := NewFromConfig(cfg)
	if err != nil {
		return nil, err
	}
	return p.Complete(context.Background(), Request{Model: model, Messages: []Message{{Role: RoleUser, Content: "hi"}}})
}

func TestBedrockAPIKey(t *testing.T) {
	s := bedrockStandIn(t)
	s.key = "bedrock-api-key-abc"
	s.answer = func(w http.ResponseWriter, r *http.Request, _ map[string]any) {
		if r.Header.Get("X-Amz-Date") != "" || r.Header.Get("X-Amz-Security-Token") != "" {
			t.Errorf("signed too: %v", r.Header)
		}
		streams(w, claudeEvents)
	}
	cfg := s.config(BedrockOptions{})
	cfg.APIKey, cfg.KeySource = s.key, "$AWS_BEARER_TOKEN_BEDROCK"
	if _, err := askCloud(cfg, profileID); err != nil {
		t.Fatal(err)
	}
	cfg.APIKey = "bedrock-api-key-OLD"
	_, err := askCloud(cfg, profileID)
	wantWords(t, err, "refused the API key", "Correct the variable AWS_BEARER_TOKEN_BEDROCK", "12 hours")
	if strings.Contains(err.Error(), "OLD") {
		t.Errorf("the key is in %v", err)
	}
}

func wantWords(t *testing.T, err error, words ...string) {
	t.Helper()
	if err == nil {
		t.Fatal("no error")
	}
	for _, w := range words {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("%q is missing in: %v", w, err)
		}
	}
}

// What a person does wrong ends in a sentence that says what to do, and no
// credential is in it.
func TestBedrockMistakes(t *testing.T) {
	t.Setenv("ONLYBASH_MAX_RETRIES", "0")
	for _, c := range []struct {
		name       string
		status     int
		code, msg  string
		date       time.Duration
		words      []string
		kind       string
		down, says bool
	}{
		{"expired session", 403, "ExpiredTokenException", "The security token included in the request is expired", 0,
			[]string{"no longer takes the credentials of the environment", "AWS_SESSION_TOKEN", "onlybash restart"}, "authentication_failed", false, true},
		{"unknown key", 403, "UnrecognizedClientException", "The security token included in the request is invalid.", 0, []string{"no longer takes"}, "authentication_failed", false, true},
		{"clock", 403, "InvalidSignatureException", "Signature expired: 20260101T100000Z is now earlier than 20260101T101500Z (20260101T102000Z - 5 min.)", 20 * time.Minute,
			[]string{"clock of this computer is 20m behind AWS's", "Set this computer's clock"}, "authentication_failed", false, false},
		{"clock ahead", 403, "InvalidSignatureException", "Signature not yet current: 20260101T100000Z is still later than …", -2 * time.Hour, []string{"is 2h0m ahead of AWS's"}, "authentication_failed", false, false},
		{"wrong secret", 403, "InvalidSignatureException", "The request signature we calculated does not match. The Canonical String should have been 'POST\nx-amz-security-token:TOKEN/of+a==session'", 0,
			[]string{"do not belong together", "aws configure"}, "authentication_failed", false, false},
		{"no permission", 403, "AccessDeniedException", "User: arn:aws:iam::123456789012:user/me is not authorized to perform: bedrock:InvokeModelWithResponseStream on resource: x", 0,
			[]string{"may not use the model", "eu-west-1", "bedrock:InvokeModelWithResponseStream"}, "authentication_failed", false, true},
		{"no access", 403, "AccessDeniedException", "You don't have access to the model with the specified model ID.", 0,
			[]string{"no access to the model", "model catalog", "eu-west-1", "/model"}, "authentication_failed", true, true},
		{"form", 404, "ResourceNotFoundException", "Model use case details have not been submitted for this account.", 0, []string{"form about your use case", "Bedrock console"}, "", true, true},
		{"wrong region", 400, "ValidationException", "The provided model identifier is invalid.", 0,
			[]string{"has no model", "in the region eu-west-1", "AWS_REGION", "/model"}, "model_not_found", true, true},
		{"bare model", 400, "ValidationException", "Invocation of model ID x with on-demand throughput isn’t supported. Retry with an inference profile", 0, []string{"inference profile", "/model"}, "", true, true},
		{"no quota", 429, "ThrottlingException", "Too many tokens per day, please wait before trying again.", 0, []string{"quota", "Service Quotas"}, "rate_limit", false, true},
		{"too long", 400, "ValidationException", "Input is too long for requested model.", 0, []string{"too long for the model"}, "invalid_request", false, true},
		{"theirs", 500, "InternalServerException", "Oops", 0, []string{"a problem of its own"}, "server_error", true, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := bedrockStandIn(t)
			s.answer = func(w http.ResponseWriter, _ *http.Request, _ map[string]any) {
				if c.date != 0 {
					w.Header().Set("Date", time.Now().Add(c.date).UTC().Format(http.TimeFormat))
				}
				awsRefuses(w, c.status, c.code, c.msg)
			}
			_, err := askCloud(s.config(BedrockOptions{}), profileID)
			wantWords(t, err, c.words...)
			for _, secret := range []string{"TOKEN/", "wJalr", "AKID"} {
				if strings.Contains(err.Error(), secret) {
					t.Errorf("a credential: %v", err)
				}
			}
			if strings.Contains(err.Error(), " says: ") != c.says {
				t.Errorf("AWS's words: %v", err)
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

// A session that ends during the work is renewed in place, by looking the
// credentials up again or with the person's own command.
func TestBedrockSessionEnds(t *testing.T) {
	s := bedrockStandIn(t)
	home, _ := os.UserHomeDir()
	for _, k := range []string{"AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY", "AWS_SESSION_TOKEN"} {
		t.Setenv(k, "")
	}
	file := home + "/creds"
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", file)
	login := func(id string) string {
		return fmt.Sprintf("[default]\naws_access_key_id = %s\naws_secret_access_key = SECRET\naws_session_token = TOKEN\n", id)
	}
	_ = os.WriteFile(file, []byte(login("OLD")), 0o600)
	s.creds = aws.Credentials{AccessKeyID: "NEW", SecretAccessKey: "SECRET", SessionToken: "TOKEN"}
	s.answer = func(w http.ResponseWriter, _ *http.Request, _ map[string]any) { streams(w, claudeEvents) }
	inner := s.Server.Config.Handler
	refused := 0
	s.Server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.Header.Get("Authorization"), "Credential=OLD/") {
			refused++
			awsRefuses(w, http.StatusForbidden, "ExpiredTokenException", "The security token included in the request is expired")
			return
		}
		inner.ServeHTTP(w, r)
	})
	cfg := s.config(BedrockOptions{})
	_, err := askCloud(cfg, profileID)
	wantWords(t, err, "profile default", "aws sso login")
	if refused != 2 {
		t.Errorf("%d requests", refused)
	}
	_ = os.WriteFile(file, []byte(login("NEW")), 0o600) // signed in elsewhere
	if _, err := askCloud(cfg, profileID); err != nil {
		t.Fatal(err)
	}

	_ = os.WriteFile(file, []byte(login("OLD")), 0o600)
	_ = os.WriteFile(home+"/new", []byte(login("NEW")), 0o600)
	cfg = s.config(BedrockOptions{Refresh: "echo Open https://device.example/x && echo x >> ran && cp new creds"})
	var said []string
	ctx := WithRetryNotifier(context.Background(), func(i RetryInfo) { said = append(said, i.SignIn) })
	p, _ := NewFromConfig(cfg)
	if _, err := p.Complete(ctx, Request{Model: profileID, Messages: []Message{{Role: RoleUser, Content: "hi"}}}); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(said, "Open https://device.example/x") {
		t.Errorf("said %q", said)
	}
	if b, _ := os.ReadFile(home + "/ran"); string(b) != "x\n" {
		t.Errorf("ran %q", b)
	}
}

func TestBedrockStreamTrouble(t *testing.T) {
	t.Setenv("ONLYBASH_MAX_RETRIES", "1")
	defer func(d func(int) int) { streamBackoff = d }(streamBackoff)
	streamBackoff = func(int) int { return 1 }
	s := bedrockStandIn(t)
	n := 0
	trouble := func(w http.ResponseWriter) {}
	s.answer = func(w http.ResponseWriter, _ *http.Request, _ map[string]any) {
		if n++; n == 1 {
			trouble(w)
			return
		}
		streams(w, claudeEvents)
	}
	exception := func(code, msg string) []byte {
		return aws.AppendEvent(nil, map[string]string{":exception-type": code, ":message-type": "exception"}, []byte(`{"message":"`+msg+`"}`))
	}
	for name, c := range map[string]struct {
		do    func(w http.ResponseWriter)
		words string // "": it is sent again and works
	}{
		"cut inside a message": {func(w http.ResponseWriter) { streams(w, claudeEvents[:7]); _, _ = w.Write(chunk(claudeEvents[7])[:30]) }, ""},
		"damaged": {func(w http.ResponseWriter) {
			b := chunk(claudeEvents[0])
			b[40] ^= 1
			w.Header().Set("Content-Type", aws.StreamType)
			_, _ = w.Write(b)
		}, ""},
		"server's own": {func(w http.ResponseWriter) {
			streams(w, claudeEvents[:7])
			_, _ = w.Write(exception("internalServerException", "oops"))
		}, ""},
		"no content type": {func(w http.ResponseWriter) {
			w.Header()["Content-Type"] = nil
			for _, e := range claudeEvents {
				_, _ = w.Write(chunk(e))
			}
		}, ""},
		"throttled": {func(w http.ResponseWriter) {
			streams(w, claudeEvents[:1])
			_, _ = w.Write(exception("throttlingException", "slow down"))
		}, "slow down"},
		"refused": {func(w http.ResponseWriter) {
			streams(w, nil)
			_, _ = w.Write(exception("validationException", "bad input"))
		}, "bad input"},
		"a gateway": {func(w http.ResponseWriter) {
			w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
			fmt.Fprint(w, "data: {}\n\n")
		}, `content type "text/event-stream"`},
	} {
		n, trouble = 0, c.do
		out, err := askCloud(s.config(BedrockOptions{}), profileID)
		switch {
		case c.words != "":
			wantWords(t, err, c.words)
		case err != nil || out.Message.Content != "Héllo there":
			t.Errorf("%s: %+v %v", name, out, err)
		}
	}
}

func TestBedrockModels(t *testing.T) {
	s := bedrockStandIn(t)
	profile := func(id, model string, more string) string {
		return `{"inferenceProfileId":"` + id + `","inferenceProfileArn":"arn:aws:bedrock:eu-west-1:1:inference-profile/` + id + `","status":"ACTIVE","type":"SYSTEM_DEFINED","models":[{"modelArn":"arn:aws:bedrock:eu-west-1::foundation-model/` + model + `"}]` + more + `}`
	}
	deny := map[string]bool{}
	s.answer = func(w http.ResponseWriter, r *http.Request, _ map[string]any) {
		what := r.URL.Path + r.URL.Query().Get("type")
		if deny[what] {
			awsRefuses(w, 403, "AccessDeniedException", "User: x is not authorized to perform: bedrock:List…")
			return
		}
		switch what {
		case "/inference-profilesSYSTEM_DEFINED":
			if r.URL.Query().Get("nextToken") == "" {
				fmt.Fprint(w, `{"nextToken":"two+/=","inferenceProfileSummaries":[`+profile("global.anthropic.old", "anthropic.old", "")+`,`+profile("eu.anthropic.old", "anthropic.old", "")+`,`+profile("eu.other.llm", "other.llm", "")+`]}`)
				return
			}
			fmt.Fprint(w, `{"inferenceProfileSummaries":[`+profile("eu.anthropic.new", "anthropic.new", "")+`,`+profile("eu.anthropic.gone", "anthropic.gone", "")+`]}`)
		case "/inference-profilesAPPLICATION":
			fmt.Fprint(w, `{"inferenceProfileSummaries":[{"inferenceProfileId":"abc","inferenceProfileArn":"arn:aws:bedrock:eu-west-1:1:application-inference-profile/abc","status":"ACTIVE","type":"APPLICATION","models":[{"modelArn":"arn:aws:bedrock:eu-west-1::foundation-model/anthropic.new"}]}]}`)
		case "/foundation-models":
			fmt.Fprint(w, `{"modelSummaries":[
			 {"modelId":"anthropic.old","inputModalities":["TEXT"],"inferenceTypesSupported":["ON_DEMAND"],"responseStreamingSupported":true,"modelLifecycle":{"status":"LEGACY","startOfLifeTime":"2024-03-01T00:00:00Z"}},
			 {"modelId":"anthropic.new","inputModalities":["TEXT","IMAGE"],"inferenceTypesSupported":["INFERENCE_PROFILE"],"responseStreamingSupported":true,"modelLifecycle":{"status":"ACTIVE","startOfLifeTime":1767225600.5}},
			 {"modelId":"anthropic.gone","inferenceTypesSupported":["ON_DEMAND"],"modelLifecycle":{"startOfLifeTime":"2023-03-01T00:00:00Z","endOfLifeTime":"2024-03-01T00:00:00Z"}}]}`)
		default:
			t.Errorf("asked %s", r.URL)
		}
	}
	cfg := s.config(BedrockOptions{})
	infos, err := ListModelInfo(context.Background(), cfg)
	var ids, blind []string
	for _, i := range infos {
		ids = append(ids, i.ID)
		if i.NoVision {
			blind = append(blind, i.ID)
		}
	}
	want := []string{"eu.anthropic.new", "arn:aws:bedrock:eu-west-1:1:application-inference-profile/abc", "eu.anthropic.old", "global.anthropic.old", "anthropic.old"}
	if err != nil || !slices.Equal(ids, want) {
		t.Errorf("%q %v", ids, err)
	}
	if !slices.Equal(blind, []string{"eu.anthropic.old", "global.anthropic.old", "anthropic.old"}) {
		t.Errorf("take no picture: %q", blind)
	}
	deny["/foundation-models"], deny["/inference-profilesAPPLICATION"] = true, true
	if ids, err := ListModels(context.Background(), cfg); err != nil || len(ids) != 4 {
		t.Errorf("%q %v", ids, err)
	}
	deny["/inference-profilesSYSTEM_DEFINED"] = true
	_, err = ListModels(context.Background(), cfg)
	wantWords(t, err, "may not use the list of models", "bedrock:ListInferenceProfiles")
}

func TestBedrockAddresses(t *testing.T) {
	bedrockStandIn(t)
	for _, c := range []struct{ region, base, runtime, control string }{
		{"us-east-1", "", "https://bedrock-runtime.us-east-1.amazonaws.com", "https://bedrock.us-east-1.amazonaws.com"},
		{"cn-north-1", "", "https://bedrock-runtime.cn-north-1.amazonaws.com.cn", "https://bedrock.cn-north-1.amazonaws.com.cn"},
		{"us-east-1", "https://bedrock-runtime-fips.us-east-1.amazonaws.com/", "https://bedrock-runtime-fips.us-east-1.amazonaws.com", "https://bedrock-fips.us-east-1.amazonaws.com"},
		{"us-east-1", "https://gw.example/aws", "https://gw.example/aws", "https://gw.example/aws"},
	} {
		b := NewBedrock(BedrockOptions{Region: c.region, BaseURL: c.base})
		if b.runtimeURL() != c.runtime || b.controlURL() != c.control {
			t.Errorf("%+v: %s %s", c, b.runtimeURL(), b.controlURL())
		}
	}
	for region, want := range map[string]string{"us-east-1": "us", "us-gov-west-1": "us-gov", "eu-west-3": "eu", "ap-south-1": "apac", "sa-east-1": "global"} {
		if RegionPrefix(region, "") != want {
			t.Errorf("%s: %s", region, RegionPrefix(region, ""))
		}
	}
	if RegionPrefix("eu-west-1", "global") != "global" || RegionPrefix("us-gov-west-1", "global") != "us-gov" || RegionPrefix("eu-west-1", "mars") != "eu" {
		t.Error("the person's own choice")
	}
}

// A gateway that signs gets no signature, and a redirect takes no
// credentials anywhere.
func TestBedrockGateway(t *testing.T) {
	t.Setenv("ONLYBASH_MAX_RETRIES", "0")
	s := bedrockStandIn(t)
	other := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { t.Errorf("followed: %v", r.Header) }))
	defer other.Close()
	s.answer = func(w http.ResponseWriter, r *http.Request, _ map[string]any) {
		http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
	}
	if _, err := askCloud(s.config(BedrockOptions{}), profileID); err == nil {
		t.Error("no error")
	}
	s.Server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization")+r.Header.Get("X-Amz-Date")+r.Header.Get("X-Amz-Security-Token") != "" {
			t.Errorf("%v", r.Header)
		}
		streams(w, claudeEvents)
	})
	if _, err := askCloud(s.config(BedrockOptions{NoAuth: true}), profileID); err != nil {
		t.Error(err)
	}
}

func TestBedrockUnknownRegion(t *testing.T) {
	bedrockStandIn(t)
	t.Setenv("ONLYBASH_MAX_RETRIES", "0")
	cfg := ProviderConfig{Name: "bedrock", Wire: WireAnthropic, KeyOptional: true, Cloud: NewBedrock(BedrockOptions{Region: "eu-nowhere-9"}),
		HTTPClient: &http.Client{Transport: noSuchHost{}}}
	_, err := askCloud(cfg, profileID)
	wantWords(t, err, "no address of Bedrock for the region eu-nowhere-9", "AWS_REGION", "onlybash restart")
}

type noSuchHost struct{}

func (noSuchHost) RoundTrip(r *http.Request) (*http.Response, error) {
	return nil, &net.DNSError{Err: "no such host", Name: r.URL.Host, IsNotFound: true}
}
