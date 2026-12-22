package model

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// A model that refuses "temperature" is asked again without it, and from
// then on is not sent one. Any other refusal is final.
func TestRefusedTemperature(t *testing.T) {
	for _, wire := range []string{"anthropic", "openai"} {
		for _, stream := range []bool{false, true} {
			message := "Unsupported parameters: temperature."
			var sent []bool // whether each request had a temperature
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				raw, _ := io.ReadAll(r.Body)
				var body map[string]any
				_ = json.Unmarshal(raw, &body)
				_, has := body["temperature"]
				sent = append(sent, has)
				w.Header().Set("Content-Type", "application/json")
				if has || message != "Unsupported parameters: temperature." {
					w.WriteHeader(http.StatusBadRequest)
					_ = json.NewEncoder(w).Encode(map[string]any{"type": "error", "error": map[string]any{"type": "invalid_request_error", "message": message}})
					return
				}
				_, _ = io.WriteString(w, `{"content":[{"type":"text","text":"pong"}],"stop_reason":"end_turn","choices":[{"message":{"role":"assistant","content":"pong"},"finish_reason":"stop"}]}`)
			}))
			cfg := ProviderConfig{Name: "gw", BaseURL: srv.URL, APIKey: "k", Model: "m"}
			var p interface {
				CompleteStream(context.Context, Request, StreamHandler) (*Response, error)
			}
			var err error
			if wire == "openai" {
				p, err = NewOpenAI(cfg)
			} else {
				p, err = NewAnthropic(cfg)
			}
			if err != nil {
				t.Fatal(err)
			}
			h := StreamHandler{}
			if stream {
				h.Text = func(string) {}
			}
			ask := func(temperature float64) error {
				resp, err := p.CompleteStream(context.Background(), Request{Temperature: temperature, Messages: []Message{{Role: RoleUser, Content: "ping"}}}, h)
				if err == nil && resp.Message.Content != "pong" {
					t.Errorf("%s: %+v", wire, resp)
				}
				return err
			}
			if err := ask(0.7); err != nil {
				t.Fatalf("%s, stream %v: %v", wire, stream, err)
			}
			if sent[len(sent)-1] {
				t.Errorf("%s: the accepted request had a temperature", wire)
			}
			sent = nil
			if err := ask(0.7); err != nil || len(sent) != 1 || sent[0] {
				t.Errorf("%s: the refusal was not remembered: %v %v", wire, sent, err)
			}
			message, sent = "bad tools", nil
			if err := ask(0.7); !errors.Is(err, ErrInvalidRequest) {
				t.Errorf("%s: %v", wire, err)
			}
			srv.Close()
		}
	}
}
