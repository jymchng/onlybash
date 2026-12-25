package model

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

var pixel = strings.Repeat("iVBORw0KGgo", 40) // stands in for base64 data

// imageTalk is two reads in one round, then an assistant reply and another.
func imageTalk() []Message {
	img := func(kind string) []Image { return []Image{{MediaType: kind, Data: pixel}} }
	return []Message{
		{Role: RoleUser, Content: "look"},
		{Role: RoleAssistant, ToolCalls: []ToolCall{{ID: "c1", Name: "read", Arguments: "{}"}, {ID: "c2", Name: "read", Arguments: "{}"}}},
		{Role: RoleTool, ToolCallID: "c1", Name: "read", Content: "one", Images: img("image/png")},
		{Role: RoleTool, ToolCallID: "c2", Name: "read", Content: "two", Images: img("image/jpeg"), Reminder: "note"},
		{Role: RoleAssistant, Content: "seen", ToolCalls: []ToolCall{{ID: "c3", Name: "bash", Arguments: "{}"}}},
		{Role: RoleTool, ToolCallID: "c3", Name: "bash", Content: "three"},
	}
}

func asJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(string(b), pixel, "DATA")
}

// S73-4: how each provider gets the images of a round.
func TestImageRequests(t *testing.T) {
	msgs := imageTalk()
	a := (&Anthropic{}).buildRequest(Request{Messages: msgs, Cache: PromptCache{Disabled: true}})
	o := (&OpenAI{}).buildRequest(Request{Messages: msgs})
	for name, c := range map[string]struct{ got, want string }{
		"anthropic": {asJSON(t, a.Messages[2:4]), `[{"role":"user","content":[{"type":"tool_result","tool_use_id":"c1","content":[{"type":"text","text":"one"},{"type":"image","source":{"type":"base64","media_type":"image/png","data":"DATA"}}]}]},` +
			`{"role":"user","content":[{"type":"tool_result","tool_use_id":"c2","content":[{"type":"text","text":"two"},{"type":"image","source":{"type":"base64","media_type":"image/jpeg","data":"DATA"}}]},{"type":"text","text":"note"}]}]`},
		"openai": {asJSON(t, o.Messages[2:6]), `[{"role":"tool","content":"one","tool_call_id":"c1","name":"read"},{"role":"tool","content":"two\n\nnote","tool_call_id":"c2","name":"read"},` +
			`{"role":"user","content":[{"type":"text","text":"The images of the tool results above, in order:"},{"type":"image_url","image_url":{"url":"data:image/png;base64,DATA"}},{"type":"image_url","image_url":{"url":"data:image/jpeg;base64,DATA"}}]},` +
			`{"role":"assistant","content":"seen","tool_calls":[{"id":"c3","type":"function","function":{"name":"bash","arguments":"{}"}}]}]`},
		"codex": {asJSON(t, codexInput(msgs)[3:5]), `[{"type":"function_call_output","call_id":"c1","output":[{"type":"input_text","text":"one"},{"type":"input_image","image_url":"data:image/png;base64,DATA"}]},` +
			`{"type":"function_call_output","call_id":"c2","output":[{"type":"input_text","text":"two\n\nnote"},{"type":"input_image","image_url":"data:image/jpeg;base64,DATA"}]}]`},
	} {
		if c.got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", name, c.got, c.want)
		}
	}
}

// A picture pasted into the prompt goes with the prompt's own text.
func TestPromptImageRequests(t *testing.T) {
	msgs := []Message{{Role: RoleUser, Content: "see [Image #1]", Reminder: "note", Images: []Image{{MediaType: "image/png", Data: pixel}}}}
	a := (&Anthropic{}).buildRequest(Request{Messages: msgs, Cache: PromptCache{Disabled: true}})
	o := (&OpenAI{}).buildRequest(Request{Messages: msgs})
	for name, c := range map[string]struct{ got, want string }{
		"anthropic": {asJSON(t, a.Messages), `[{"role":"user","content":[{"type":"text","text":"see [Image #1]"},{"type":"image","source":{"type":"base64","media_type":"image/png","data":"DATA"}},{"type":"text","text":"note"}]}]`},
		"openai":    {asJSON(t, o.Messages), `[{"role":"user","content":[{"type":"text","text":"see [Image #1]\n\nnote"},{"type":"image_url","image_url":{"url":"data:image/png;base64,DATA"}}]}]`},
		"codex":     {asJSON(t, codexInput(msgs)), `[{"type":"message","role":"user","content":[{"type":"input_text","text":"see [Image #1]\n\nnote"},{"type":"input_image","image_url":"data:image/png;base64,DATA"}]}]`},
	} {
		if c.got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", name, c.got, c.want)
		}
	}
}

// What each provider's list says about images; most say nothing.
func TestModelListsThatNameImages(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"data":[{"id":"plain"},
			{"id":"or-text","architecture":{"input_modalities":["text"]}},{"id":"or-image","architecture":{"input_modalities":["text","image"]}},
			{"id":"mi-text","capabilities":{"vision":false}},{"id":"mi-image","capabilities":{"vision":true}},
			{"id":"an-text","capabilities":{"image_input":{"supported":false}}},{"id":"an-image","capabilities":{"image_input":{"supported":true}}},
			{"id":"other","capabilities":["chat"],"architecture":"llama"}]}`)
	}))
	defer srv.Close()
	infos, err := ListModelInfo(context.Background(), ProviderConfig{Name: "x", Wire: WireOpenAI, BaseURL: srv.URL, APIKey: "k"})
	if err != nil {
		t.Fatal(err)
	}
	var blind []string
	for _, m := range infos {
		if m.NoVision {
			blind = append(blind, m.ID)
		}
	}
	if got := strings.Join(blind, " "); len(infos) != 8 || got != "an-text mi-text or-text" && got != "or-text mi-text an-text" {
		t.Errorf("%d models, without images: %s", len(infos), got)
	}
}

type visionServer struct {
	calls   atomic.Int64
	bodies  []string
	refusal func(w http.ResponseWriter, body string)
}

func (v *visionServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	v.calls.Add(1)
	v.bodies = append(v.bodies, string(b))
	if strings.Contains(string(b), pixel) {
		v.refusal(w, string(b))
		return
	}
	switch {
	case strings.HasSuffix(r.URL.Path, "/messages"):
		fmt.Fprint(w, `{"content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn"}`)
	case strings.HasSuffix(r.URL.Path, "/responses"):
		fmt.Fprint(w, `{"output":[{"type":"message","content":[{"type":"output_text","text":"ok"}]}],"status":"completed"}`)
	default:
		fmt.Fprint(w, `{"choices":[{"message":{"content":"ok"},"finish_reason":"stop"}]}`)
	}
}

func refuse(status int, body string) func(http.ResponseWriter, string) {
	return func(w http.ResponseWriter, _ string) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		fmt.Fprint(w, body)
	}
}

// S73-5: a refusal for the images is answered with one more request without
// them. A model that takes none is remembered; a refused picture is not.
func TestImageRefusal(t *testing.T) {
	for _, c := range []struct {
		name, provider string
		status         int
		body           string
		calls          int64 // for two turns
		text           string
	}{
		{"anthropic", "anthropic", 400, `{"error":{"message":"this model does not support image input"}}`, 3, noVisionText},
		{"one bad picture", "anthropic", 400, `{"error":{"message":"Could not process image"}}`, 4, imageRefusedText},
		{"openrouter", "openai", 404, `{"error":{"message":"No endpoints found that support image input"}}`, 3, noVisionText},
		{"deepseek", "openai", 400, `{"error":{"message":"Failed to deserialize the JSON body: unknown variant image_url, expected text"}}`, 3, noVisionText},
		{"text only server", "openai", 400, `{"error":{"message":"messages[4].content must be a string"}}`, 3, noVisionText},
		{"gateway with a list", "anthropic", 400, `{"error":{"message":"Supported content blocks are text, assistant tool_use, and user tool_result."}}`, 3, noVisionText},
		{"llama.cpp", "openai", 500, `{"error":{"message":"image input is not supported - hint: if this is unexpected, you may need to provide the mmproj"}}`, 3, noVisionText},
		{"chatgpt", "codex", 400, `{"detail":"image input is not supported by this model"}`, 3, noVisionText},
		{"other refusal", "openai", 400, `{"error":{"message":"bad tool name"}}`, 2, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			v := &visionServer{refusal: refuse(c.status, c.body)}
			srv := httptest.NewServer(v)
			defer srv.Close()
			cfg := ProviderConfig{Name: c.name, Model: "m", BaseURL: srv.URL, APIKey: "secret-key", HTTPClient: srv.Client()}
			var p Provider
			switch c.provider {
			case "anthropic":
				p, _ = NewAnthropic(cfg)
			case "openai":
				p, _ = NewOpenAI(cfg)
			default:
				cfg.TokenSource = func(context.Context) (string, string, error) { return "t", "a", nil }
				p = &Codex{cfg: cfg}
			}
			for turn := range 2 {
				req := Request{Messages: imageTalk()}
				resp, err := p.Complete(context.Background(), req)
				if c.text == "" {
					if !errors.Is(err, ErrInvalidRequest) {
						t.Fatalf("turn %d: %v", turn, err)
					}
					continue
				}
				if err != nil || resp.Message.Content != "ok" {
					t.Fatalf("turn %d: %v, %v", turn, resp, err)
				}
				if last := v.bodies[len(v.bodies)-1]; strings.Count(last, c.text) != 2 {
					t.Fatalf("turn %d: the request does not say why there is no image: %s", turn, last)
				}
				if len(req.Messages[2].Images) != 1 {
					t.Fatal("the caller's messages changed")
				}
			}
			if n := v.calls.Load(); n != c.calls {
				t.Errorf("%d requests, want %d", n, c.calls)
			}
		})
	}
}

// Servers that repeat the request they refuse must not put the data into
// errors, and printing or encoding an image must not either.
func TestImageDataNeverShown(t *testing.T) {
	for _, provider := range []string{"anthropic", "openai", "codex"} {
		v := &visionServer{refusal: func(w http.ResponseWriter, body string) {
			w.WriteHeader(422)
			fmt.Fprintf(w, `{"detail":"no good: %s"}`, pixel)
		}}
		srv := httptest.NewServer(v)
		cfg := ProviderConfig{Name: "echo-" + provider, Model: "m", BaseURL: srv.URL, APIKey: "k", HTTPClient: srv.Client()}
		var p Provider
		switch provider {
		case "anthropic":
			p, _ = NewAnthropic(cfg)
		case "openai":
			p, _ = NewOpenAI(cfg)
		default:
			cfg.TokenSource = func(context.Context) (string, string, error) { return "t", "a", nil }
			p = &Codex{cfg: cfg}
		}
		_, err := p.Complete(context.Background(), Request{Messages: imageTalk()})
		srv.Close()
		if err == nil || strings.Contains(err.Error(), pixel[:100]) {
			t.Errorf("%s: %v", provider, err)
		}
	}
	m := imageTalk()[2]
	b, _ := json.Marshal(m)
	for _, s := range []string{string(b), fmt.Sprintf("%v %+v %#v", m, m, m)} {
		if strings.Contains(s, "iVBOR") {
			t.Errorf("shows the data: %s", s)
		}
	}
}

// Card P17: only Anthropic's API gets a whole PDF file, and a refused one is
// left out without the pictures beside it.
func TestPDFRequests(t *testing.T) {
	msgs := []Message{{Role: RoleUser, Content: "see", Images: []Image{{MediaType: PDFType, Data: pixel}, {MediaType: "image/png", Data: pixel}}}}
	a := (&Anthropic{}).buildRequest(Request{Messages: msgs, Cache: PromptCache{Disabled: true}})
	if got := asJSON(t, a.Messages); !strings.Contains(got, `{"type":"document","source":{"type":"base64","media_type":"application/pdf","data":"DATA"}},{"type":"image"`) {
		t.Error(got)
	}
	for _, name := range []string{"anthropic", "openai"} {
		sent := []string{}
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			sent = append(sent, string(b))
			if strings.Contains(string(b), PDFType) {
				refuse(400, `{"error":{"message":"The PDF specified was not valid."}}`)(w, "")
				return
			}
			if name == "openai" {
				fmt.Fprint(w, `{"choices":[{"message":{"content":"ok"},"finish_reason":"stop"}]}`)
			} else {
				fmt.Fprint(w, `{"content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn"}`)
			}
		}))
		cfg := ProviderConfig{Name: "pdf " + name, Model: "m", BaseURL: srv.URL, APIKey: "k", HTTPClient: srv.Client()}
		var p Provider
		want, text := 2, pdfRefusedText
		if p, _ = NewAnthropic(cfg); name == "openai" {
			p, _ = NewOpenAI(cfg)
			want, text = 1, pdfNotTakenText
		}
		_, err := p.Complete(context.Background(), Request{Messages: msgs})
		srv.Close()
		last := sent[len(sent)-1]
		if err != nil || len(sent) != want || !strings.Contains(last, strings.ReplaceAll(text, `"`, `\"`)) || !strings.Contains(last, "image/png") {
			t.Errorf("%s: %v, %d requests, %.900s", name, err, len(sent), last)
		}
	}
	if len(msgs[0].Images) != 2 {
		t.Error("the caller's messages changed")
	}
}
