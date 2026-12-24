package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

// offering is a server with the answers it gives, by method.
func offering(t *testing.T, answers map[string]string) *Status {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     json.RawMessage
			Method string
			Params struct{ Cursor string }
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil || len(req.ID) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		body := `"error":{"code":-32601,"message":"no such method"}`
		if a := answers[req.Method+req.Params.Cursor]; a != "" {
			body = `"result":` + a
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":` + string(req.ID) + `,` + body + `}`))
	}))
	t.Cleanup(ts.Close)
	m := &Manager{}
	t.Cleanup(func() { _ = m.Close() })
	_, st := m.Tools(context.Background(), []Entry{{Name: "docs", Config: ServerConfig{URL: ts.URL}}}, "")
	if st[0].State != StateConnected {
		t.Fatalf("%+v", st[0])
	}
	return &st[0]
}

func TestOffers(t *testing.T) {
	st := offering(t, map[string]string{
		"initialize":      `{"capabilities":{"resources":{},"prompts":{}}}`,
		"tools/list":      `{"tools":[]}`,
		"resources/list":  `{"resources":[{"uri":"file://a","name":"A\u001b[2J\n b"},{"uri":"ui://x"},{"uri":"file://with space"},{"uri":"file://\u202eevil"}],"nextCursor":"2"}`,
		"resources/list2": `{"resources":[{"uri":"file://b","description":"` + strings.Repeat("x", 5000) + `"}]}`,
		"resources/read":  `{"contents":[{"uri":"file://a","text":"alpha"},{"uri":"file://p","mimeType":"image/png","blob":"QUJD"}]}`,
		"prompts/list":    `{"prompts":[{"name":"review","arguments":[{"name":"pr","required":true},{"name":"note"}]},{"name":"two words"},{"name":"review"},{"name":"\u001b]0;x"}]}`,
		"prompts/get":     `{"messages":[{"role":"user","content":{"type":"text","text":"Review it"}},{"role":"assistant","content":{"type":"text","text":"Yes"}}]}`,
	})
	var uris []string
	for _, r := range st.Resources {
		uris = append(uris, r.URI)
		if strings.ContainsAny(r.Name+r.Description, "\x1b\n") || len(r.Description) > maxDescription+3 {
			t.Errorf("not safe to show: %q", r)
		}
	}
	if !slices.Equal(uris, []string{"file://a", "file://b"}) {
		t.Errorf("to mention: %q", uris)
	}
	if len(st.Prompts) != 1 || st.Prompts[0].Hint() != "<pr> [note]" {
		t.Fatalf("prompts %+v", st.Prompts)
	}
	ctx := context.Background()
	if text, err := st.Live.Read(ctx, "file://a"); err != nil || text != "alpha\n[file://p: image/png, 4 base64 bytes, not shown]" {
		t.Errorf("read %q %v", text, err)
	}
	if text, err := st.Live.Prompt(ctx, &st.Prompts[0], "12"); err != nil || text != "Review it\nAssistant: Yes" {
		t.Errorf("prompt %q %v", text, err)
	}
	if _, err := st.Live.Prompt(ctx, &st.Prompts[0], ""); err == nil || !strings.Contains(err.Error(), "<pr> [note]") {
		t.Errorf("without its argument: %v", err)
	}
}

// A server that says it has resources and cannot list them keeps its tools.
func TestOffersThatFail(t *testing.T) {
	st := offering(t, map[string]string{"initialize": `{"capabilities":{"resources":{},"prompts":{}}}`, "tools/list": `{"tools":[{"name":"t"}]}`})
	if len(st.Tools) != 1 || st.Resources != nil || st.Prompts != nil || !st.Live.Reads {
		t.Errorf("%+v", st)
	}
}

func TestPromptWords(t *testing.T) {
	p := Prompt{Arguments: []PromptArgument{{Name: "a", Required: true}, {Name: "b"}}}
	for words, want := range map[string]string{"x": "x|", " x  y z ": "x|y z", "x y": "x|y"} {
		if got, err := p.fill(words); err != nil || got["a"]+"|"+got["b"] != want {
			t.Errorf("%q: %v %v", words, got, err)
		}
	}
	if _, err := (&Prompt{}).fill("x"); err == nil {
		t.Error("a word for a prompt without arguments")
	}
}
