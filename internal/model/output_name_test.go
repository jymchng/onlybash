package model

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

// A server that refuses the output limit by one name gets the other, then
// none; what it takes is kept in mind (card #539). The turn goes on, also when
// one refusal names several fields.
func TestRefusedOutputLimit(t *testing.T) {
	fields := []string{"max_completion_tokens", "max_tokens", "reasoning_effort", "temperature"}
	short := map[string]string{"max_completion_tokens": "new", "max_tokens": "old", "reasoning_effort": "effort", "temperature": "temp"}
	for name, c := range map[string]struct {
		provider     string
		refuses      []string
		first, again string // the fields of each request
		told         string
		words        func(refused []string) string
	}{
		"takes the new one": {"gw", nil, "new+effort", "new+effort", "", nil},
		"the old one only":  {"gw", []string{"max_completion_tokens"}, "new+effort old+effort", "old+effort", "", nil},
		"the new one only": {"deepseek", []string{"max_tokens"}, "old+effort new+effort", "new+effort", "", func([]string) string {
			return "Unsupported parameter: 'max_tokens' is not supported with this model. Use 'max_completion_tokens' instead."
		}},
		"none":             {"gw", fields[:2], "new+effort old+effort effort", "effort", LessonNoLimit, nil},
		"no effort either": {"gw", fields[:3], "new+effort old+effort effort -", "-", LessonNoLimit, nil},
		"in strict words":  {"gw", fields[:1], "new+effort old+effort", "old+effort", "", func(r []string) string { return r[0] + ": Extra inputs are not permitted" }},
	} {
		for _, stream := range []bool{false, true} {
			var sent []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				raw, _ := io.ReadAll(r.Body)
				var body map[string]any
				_ = json.Unmarshal(raw, &body)
				var has, refused []string
				for _, f := range fields {
					if body[f] != nil {
						if has = append(has, short[f]); slices.Contains(c.refuses, f) {
							refused = append(refused, f)
						}
					}
				}
				if has == nil {
					has = []string{"-"}
				}
				sent = append(sent, strings.Join(has, "+"))
				w.Header().Set("Content-Type", "application/json")
				if refused != nil {
					says := "Unsupported parameters: " + strings.Join(refused, ", ") + "."
					if c.words != nil {
						says = c.words(refused)
					}
					w.WriteHeader(http.StatusBadRequest)
					_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"type": "invalid_request_error", "message": says}})
					return
				}
				_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"pong"},"finish_reason":"stop"}]}`)
			}))
			p, err := NewFromConfig(ProviderConfig{Name: c.provider, Wire: WireOpenAI, BaseURL: srv.URL, APIKey: "key-of-the-test", Model: strings.ReplaceAll(name, " ", "-") + map[bool]string{true: "-stream"}[stream]}) // a lesson is told once a day for a model
			if err != nil {
				t.Fatal(err)
			}
			var told []string
			ctx := WithLessonTeller(t.Context(), func(l Lesson) { told = append(told, l.Kind) })
			h := StreamHandler{}
			if stream {
				h.Text = func(string) {}
			}
			for i, want := range []string{c.first, c.again} {
				sent = nil
				resp, err := p.(StreamingProvider).CompleteStream(ctx, Request{Effort: "low", MaxTokens: 1000, Messages: []Message{{Role: RoleUser, Content: "ping"}}}, h)
				if err != nil || resp.Message.Content != "pong" || strings.Join(sent, " ") != want {
					t.Errorf("%s, stream %v, request %d: sent %q, want %q; %v", name, stream, i+1, strings.Join(sent, " "), want, err)
				}
			}
			if got := strings.Join(told, " "); got != c.told {
				t.Errorf("%s, stream %v: told %q, want %q", name, stream, got, c.told)
			}
			srv.Close()
		}
	}
}

// A limit that is too high is not a name that is not known.
func TestOutputLimitTooHighKeepsItsName(t *testing.T) {
	n := 0
	_, err := withoutRefusedMax(context.Background(), ProviderConfig{Name: "size", BaseURL: "http://s"}, Request{Model: "m", MaxTokens: 100000}, func(r Request) (*Response, error) {
		n++
		return nil, statusProblem(ProviderConfig{Name: "size"}, "m", "http://s", 400, []byte(`{"error":{"message":"max_tokens is too large: 100000. This model supports at most 16384 completion tokens, whereas you provided 100000."}}`))
	})
	if _, ok := OutputLimitFrom(err, 100000); n != 1 || !ok {
		t.Errorf("%d requests, %v", n, err)
	}
}
