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

// refusingServer answers a request at a level of takes ("-" is none) and
// refuses every other with the error object that refuse gives. In a stream of
// the Responses API the refusal can come as an event with HTTP 200.
func refusingServer(t *testing.T, wire Wire, asEvent bool, takes string, refuse func(level string) map[string]any) (ask func(level string) (*Response, error), sent *[]string) {
	t.Helper()
	sent = &[]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body struct {
			Effort    string                  `json:"reasoning_effort"`
			Config    struct{ Effort string } `json:"output_config"`
			Reasoning struct{ Effort string } `json:"reasoning"`
		}
		_ = json.Unmarshal(raw, &body)
		level := firstNonEmpty(body.Effort, body.Config.Effort, body.Reasoning.Effort, "-")
		*sent = append(*sent, level)
		if !strings.Contains(" "+takes+" ", " "+level+" ") {
			said := refuse(level)
			if asEvent {
				w.Header().Set("Content-Type", "text/event-stream")
				b, _ := json.Marshal(map[string]any{"type": "response.failed", "response": map[string]any{"status": "failed", "error": said}})
				_, _ = io.WriteString(w, "event: response.failed\ndata: "+string(b)+"\n\n")
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"type": "error", "error": said})
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"content":[{"type":"text","text":"pong"}],"stop_reason":"end_turn","choices":[{"message":{"role":"assistant","content":"pong"},"finish_reason":"stop"}],"output":[{"type":"message","content":[{"type":"output_text","text":"pong"}]}]}`)
	}))
	t.Cleanup(srv.Close)
	p, err := NewFromConfig(ProviderConfig{Name: "gw", Wire: wire, BaseURL: srv.URL, APIKey: "k", Model: "m",
		TokenSource: func(context.Context) (string, string, error) { return "t", "a", nil }})
	if err != nil {
		t.Fatal(err)
	}
	return func(level string) (*Response, error) {
		*sent = nil
		return p.(StreamingProvider).CompleteStream(t.Context(), Request{Effort: level, Messages: []Message{{Role: RoleUser, Content: "ping"}}}, StreamHandler{Text: func(string) {}})
	}, sent
}

// The refusals that providers send, to the answer after them: many name the
// field only in param, or not at all (card #539).
func TestRefusalsOfTheEffort(t *testing.T) {
	said := func(message string, more ...any) func(string) map[string]any {
		return func(level string) map[string]any {
			out := map[string]any{"type": "invalid_request_error", "message": strings.ReplaceAll(message, "LEVEL", level)}
			for i := 0; i < len(more); i += 2 {
				out[more[i].(string)] = more[i+1]
			}
			return out
		}
	}
	const lowToHigh = "Invalid value: 'LEVEL'. Supported values are: 'low', 'medium', and 'high'."
	for name, c := range map[string]struct {
		wires  []Wire
		events bool
		refuse func(string) map[string]any
		takes  string
		level  string
		sent   string
		named  string
	}{
		"param reasoning_effort":                {[]Wire{WireOpenAI}, false, said(lowToHigh, "param", "reasoning_effort", "code", "invalid_value"), "low medium high -", "max", "max high", "low medium high"},
		"param reasoning.effort":                {[]Wire{WireResponses, WireCodex}, false, said(lowToHigh, "param", "reasoning.effort", "code", "invalid_value"), "low medium high -", "max", "max high", "low medium high"},
		"param reasoning.effort, in the stream": {[]Wire{WireResponses, WireCodex}, true, said(lowToHigh, "param", "reasoning.effort", "code", "invalid_value"), "low medium high -", "max", "max high", "low medium high"},
		"a level of one's own":                  {[]Wire{WireOpenAI}, false, said(lowToHigh, "param", "reasoning_effort", "code", "invalid_value"), "low medium high -", "turbo", "turbo -", "low medium high"},
		"a level of one's own, Responses":       {[]Wire{WireResponses, WireCodex}, false, said(lowToHigh, "param", "reasoning.effort", "code", "invalid_value"), "low medium high -", "turbo", "turbo -", "low medium high"},
		"unsupported value":                     {[]Wire{WireOpenAI}, false, said("Unsupported value: 'LEVEL' is not supported with the 'gpt-5' model.", "param", "reasoning_effort", "code", "unsupported_value"), "low medium high -", "xhigh", "xhigh high", ""},
		"unsupported value, Responses":          {[]Wire{WireResponses, WireCodex}, false, said("Unsupported value: 'LEVEL' is not supported with the 'gpt-5' model.", "param", "reasoning.effort", "code", "unsupported_value"), "low medium high -", "xhigh", "xhigh high", ""},
		"xAI":                                   {[]Wire{WireOpenAI, WireResponses, WireCodex}, false, said("Invalid reasoning effort."), "low high -", "max", "max xhigh high", ""},
		"xAI, one it knows":                     {[]Wire{WireOpenAI}, false, said("Invalid reasoning effort."), "low -", "high", "high medium low", ""},
		"no param, the level quoted":            {[]Wire{WireOpenAI}, false, said(lowToHigh, "param", nil, "code", "invalid_value"), "low medium high -", "max", "max high", "low medium high"},
		"no param, unsupported":                 {[]Wire{WireOpenAI}, false, said("Unsupported value: 'LEVEL' is not supported with the 'm' model.", "param", nil), "low medium high -", "xhigh", "xhigh high", ""},
		"only the code says it":                 {[]Wire{WireOpenAI}, false, said("Ungültige Anfrage.", "param", "reasoning_effort", "code", "unsupported_value"), "low medium high -", "max", "max xhigh high", ""},
		"only the code says the field":          {[]Wire{WireOpenAI}, false, said("Ungültige Anfrage.", "param", "reasoning_effort", "code", "unsupported_parameter"), "-", "max", "max -", ""},
		"OpenRouter":                            {[]Wire{WireOpenAI}, false, said("Provider returned error", "code", 400, "metadata", map[string]any{"raw": `{"error":{"message":"Invalid value: 'max'. Supported values are: 'low', and 'high'.","param":"reasoning_effort"}}`}), "low high -", "max", "max high", "low high"},
		"Anthropic":                             {[]Wire{WireAnthropic}, false, said("output_config.effort: Input should be 'low', 'medium' or 'high'"), "low medium high -", "max", "max high", "low medium high"},
		"Anthropic, the level":                  {[]Wire{WireAnthropic}, false, said("This model does not support effort level 'LEVEL'. Supported levels: high, low, medium."), "low medium high -", "max", "max high", "high low medium"},
		"Anthropic, param":                      {[]Wire{WireAnthropic}, false, said("Invalid value: 'LEVEL'.", "param", "output_config.effort"), "low medium high -", "max", "max xhigh high", ""},
	} {
		for _, wire := range c.wires {
			t.Run(name+"/"+string(wire), func(t *testing.T) {
				ask, sent := refusingServer(t, wire, c.events, c.takes, c.refuse)
				resp, err := ask(c.level)
				if err != nil {
					t.Fatalf("sent %v: %v", *sent, err)
				}
				if got := strings.Join(*sent, " "); got != c.sent {
					t.Errorf("sent %s, want %s", got, c.sent)
				}
				if r := resp.EffortRefused; r == nil || r.Effort != c.level || strings.Join(r.Takes, " ") != c.named {
					t.Errorf("told %+v, want %q", r, c.named)
				}
				// The next conversation begins where this one ended.
				if _, err = ask(c.level); err != nil || len(*sent) != 1 {
					t.Errorf("the next one sent %v, %v", *sent, err)
				}
			})
		}
	}
}

// Another refusal is shown as it came, and the request is not sent again.
func TestRefusalsOfSomethingElse(t *testing.T) {
	for name, said := range map[string]map[string]any{
		"another field":            {"message": "Invalid value: 'nope'. Supported values are: 'low', 'high'.", "param": "text.verbosity", "code": "invalid_value"},
		"the same word, elsewhere": {"message": "Invalid value: 'max'. Supported values are: 'low', 'high'.", "param": "text.verbosity", "code": "invalid_value"},
		"no param, another word":   {"message": "Invalid value: 'nope'. Supported values are: 'low', 'high'.", "param": nil},
		"no param, part of a word": {"message": "Invalid value: 'maximum'. Supported values are: 'low', 'high'."},
		"no param, not refused":    {"message": "The word 'max' is in your message."},
		"a message's own text":     {"message": "Invalid content: 'set reasoning_effort to max'", "param": "messages[1].content"},
		"an effort of a person":    {"message": "The policy forbids: put more effort into it."},
	} {
		for _, wire := range []Wire{WireOpenAI, WireResponses, WireCodex, WireAnthropic} {
			ask, sent := refusingServer(t, wire, false, "", func(string) map[string]any { return said })
			_, err := ask("max")
			if wire == WireOpenAI && len(*sent) == 2 { // once more without streaming, as after every 400
				*sent = (*sent)[1:]
			}
			if err == nil || !strings.Contains(err.Error(), said["message"].(string)) || strings.Join(*sent, " ") != "max" {
				t.Errorf("%s, %s: sent %v, %v", name, wire, *sent, err)
			}
		}
	}
}

// "It takes …" names levels, not the model or the field.
func TestLevelsNamed(t *testing.T) {
	for text, want := range map[string]string{
		"Allowed values for the model 'gpt-5' are 'low'":                                         "low",
		"Allowed values for the model 'gpt-5' are 'low' and 'high' (model 'gpt-5').":             "low high",
		"Unsupported value: 'max' is not supported with the 'gpt-5' model.":                      "",
		"Unsupported value: 'max' is not supported with 'gpt-5'. Supported values are: 'turbo'.": "turbo",
		"Supported values are: 'low', 'medium', and 'high'. Learn more: https://x.example/'y'":   "low medium high",
		"reasoning_effort must be one of high, max":                                              "high",
		"'max' is not one of ['minimal', 'low'] - 'reasoning_effort'":                            "minimal low",
		"Input should be 'low' or 'high'":                                                        "low high",
		"reasoning_effort should be a string":                                                    "",
		"Supported levels: high, low.":                                                           "high low",
		"max is too high for this model":                                                         "",
	} {
		if got := strings.Join(levelsNamed(text, "max"), " "); got != want {
			t.Errorf("%s\n names %q, want %q", text, got, want)
		}
	}
}
