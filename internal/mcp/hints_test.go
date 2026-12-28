package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestHints(t *testing.T) {
	for in, want := range map[string]Hints{
		`{}`: {}, `{"annotations":{"readOnlyHint":true}}`: {ReadOnly: true}, `{"annotations":{"idempotentHint":true,"readOnlyHint":false}}`: {Idempotent: true},
		`{"annotations":{"readOnlyHint":"yes"}}`: {}, `{"annotations":[1]}`: {}, `{"annotations":null}`: {},
	} {
		var tool Tool
		if err := json.Unmarshal([]byte(in), &tool); err != nil || tool.Hints != want {
			t.Errorf("%s: %+v %v", in, tool.Hints, err)
		}
	}
}

// A connection that breaks during a call: what does no harm twice is asked
// once more, for anything else the model hears that it may have been done.
func TestLostDuringACall(t *testing.T) {
	quickWaits(t)
	for name, c := range map[string]struct {
		hints  string
		breaks int32 // so many calls lose their connection
		calls  int32
		want   string // of the error
	}{
		"read-only":     {`{"readOnlyHint":true}`, 1, 2, ""},
		"idempotent":    {`{"idempotentHint":true}`, 1, 2, ""},
		"only once":     {`{"readOnlyHint":true}`, 5, 2, "EOF"},
		"no hint":       {`{}`, 1, 1, "may have been done"},
		"nothing broke": {`{}`, 0, 1, ""},
	} {
		t.Run(name, func(t *testing.T) {
			var calls atomic.Int32
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req struct {
					ID     json.RawMessage
					Method string
				}
				_ = json.NewDecoder(r.Body).Decode(&req)
				result := `{}`
				switch req.Method {
				case "tools/list":
					result = `{"tools":[{"name":"x","inputSchema":{"type":"object"},"annotations":` + c.hints + `}]}`
				case "tools/call":
					if calls.Add(1) <= c.breaks {
						panic(http.ErrAbortHandler)
					}
					result = `{"content":[{"type":"text","text":"fine"}]}`
				}
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":%s}`, append(req.ID, map[bool]string{true: "0"}[len(req.ID) == 0]...), result)
			}))
			defer ts.Close()
			m := &Manager{Home: t.TempDir()}
			defer m.Close()
			tools, st := m.Tools(context.Background(), []Entry{{Name: "a", Config: ServerConfig{URL: ts.URL}}}, "")
			if len(tools) != 1 {
				t.Fatalf("%+v", st)
			}
			res, err := tools[0].Call(context.Background(), nil)
			if calls.Load() != c.calls || (err == nil) != (c.want == "") || err != nil && !strings.Contains(err.Error(), c.want) {
				t.Errorf("%d calls, %+v, %v", calls.Load(), res, err)
			}
			if err != nil && c.calls == 2 && strings.Contains(err.Error(), "may have been done") {
				t.Errorf("said of a call that reads: %v", err)
			}
		})
	}
}

// Two calls of one conversation at the same time: a question that could be
// from either is shown, one after the other.
func TestQuestionsSideBySide(t *testing.T) {
	open, most := atomic.Int32{}, atomic.Int32{}
	ask := func(conversation string) *context.Context {
		ctx := WithAsker(InConversation(context.Background(), conversation), func(context.Context, *Form) (map[string]any, bool) {
			if n := open.Add(1); n > most.Load() {
				most.Store(n)
			}
			time.Sleep(100 * time.Millisecond)
			open.Add(-1)
			return nil, true
		})
		return &ctx
	}
	m := &message{ID: json.RawMessage("1"), Method: "elicitation/create", Params: map[string]any{"message": "x"}}
	for other, want := range map[string]string{"one": "accept", "two": "decline"} {
		c := &Client{asking: map[*context.Context]bool{ask("one"): true, ask(other): true}}
		answers := make(chan string, 2)
		for range 2 {
			go func() { answers <- fmt.Sprint(string(c.answer(context.Background(), m).Result)) }()
			if other == "two" {
				time.Sleep(20 * time.Millisecond) // it is declined at once
			}
		}
		for range 2 {
			if a := <-answers; !strings.Contains(a, want) {
				t.Errorf("one and %s: %s", other, a)
			}
		}
	}
	if most.Load() != 1 {
		t.Errorf("%d questions at once", most.Load())
	}
}
