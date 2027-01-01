package model

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

// With a limit for the effort, ONLYBASH_EXTRA_BODY does not go around it, in
// any form that a request has. All else in it goes out as it is.
func TestExtraBodyKeepsTheEffortLimit(t *testing.T) {
	var body map[string]any
	at := func(path ...string) any {
		var v any = body
		for _, k := range path {
			m, _ := v.(map[string]any)
			v = m[k]
		}
		return v
	}
	chat, claude, open := []string{"reasoning_effort"}, []string{"output_config", "effort"}, []string{"reasoning", "effort"}
	for _, f := range []struct {
		wire Wire
		own  []string // where the request's own level is
	}{{WireOpenAI, chat}, {WireAnthropic, claude}, {WireResponses, open}, {WireCodex, open}} {
		ask := func(extra, most string) {
			t.Helper()
			t.Setenv("ONLYBASH_EXTRA_BODY", extra)
			var sent []byte
			body = nil
			_, _ = limitClient(t, f.wire, "limit", func(b []byte) (int, string) { sent = b; return http.StatusUnauthorized, "{}" }).Complete(t.Context(), Request{Model: "m", Effort: "low", EffortCap: most, Messages: []Message{{Role: RoleUser, Content: "x"}}})
			if err := json.Unmarshal(sent, &body); err != nil {
				t.Fatalf("%s: %v", f.wire, err)
			}
		}
		for _, key := range [][]string{chat, claude, open} {
			extra := func(level string) string {
				if len(key) == 1 {
					return `{"` + key[0] + `":` + level + `,"top_k":3}`
				}
				return `{"` + key[0] + `":{"` + key[1] + `":` + level + `,"summary":"auto"},"top_k":3}`
			}
			same := reflect.DeepEqual(key, f.own)
			for _, c := range []struct {
				level, most string
				want        any
			}{
				{`"max"`, "", "max"},
				{`"max"`, "medium", nil}, {`"high"`, "medium", nil}, {`"xhigh"`, "high", nil},
				{`"turbo"`, "medium", nil}, {`"MAX"`, "medium", nil}, {`null`, "medium", nil}, {`7`, "medium", nil}, {`{"a":"max"}`, "xhigh", nil},
				{`"medium"`, "medium", "medium"}, {`"medium"`, "xhigh", "medium"},
			} {
				ask(extra(c.level), c.most)
				want := c.want
				if want == nil && same {
					want = "low" // the request's own
				}
				if got := at(key...); got != want {
					t.Errorf("%s: %s with the limit %q: %v is %v, want %v", f.wire, extra(c.level), c.most, key, got, want)
				}
				if at("top_k") != 3.0 || len(key) == 2 && at(key[0], "summary") != "auto" {
					t.Errorf("%s: %s: the rest is gone: %v", f.wire, extra(c.level), body)
				}
			}
		}
		// What takes the request's own level out would leave the provider's default.
		for _, extra := range []string{`{"reasoning":{"summary":"auto"},"output_config":{"format":"x"},"reasoning_effort":""}`, `{"reasoning":null,"output_config":null,"reasoning_effort":null}`} {
			if ask(extra, "medium"); at(f.own...) != "low" {
				t.Errorf("%s: %s: %v", f.wire, extra, body)
			}
		}
	}
	for _, c := range []struct{ extra, most, want string }{
		{`{"reasoning_effort":"max"}`, "", ""}, {`{"reasoning_effort":"low"}`, "low", ""}, {"", "low", ""}, {`{"reasoning":{"summary":"auto"}}`, "low", ""}, {`[`, "low", ""},
		{`{"reasoning_effort":"max"}`, "low", "max"}, {`{"output_config":{"effort":"turbo"}}`, "xhigh", "turbo"}, {`{"reasoning":{"effort":3}}`, "low", "3"},
	} {
		t.Setenv("ONLYBASH_EXTRA_BODY", c.extra)
		if got := ExtraEffortDropped(c.most); got != c.want {
			t.Errorf("%s, limit %q: %q, want %q", c.extra, c.most, got, c.want)
		}
	}
}

// A provider that refuses the effort is asked again without one, and the
// extra body does not put it back.
func TestExtraBodyOfTheRetryKeepsTheLimit(t *testing.T) {
	t.Setenv("ONLYBASH_EXTRA_BODY", `{"reasoning_effort":"max","output_config":{"effort":"max"},"reasoning":{"effort":"max"},"top_k":3}`)
	for wire, key := range map[Wire]string{WireOpenAI: "reasoning_effort", WireAnthropic: "output_config", WireResponses: "reasoning.effort", WireCodex: "reasoning.effort"} {
		var sent []string
		p := limitClient(t, wire, "limit-retry-"+string(wire), func(b []byte) (int, string) {
			sent = append(sent, string(b))
			if len(sent) == 1 {
				return http.StatusBadRequest, `{"type":"error","error":{"type":"invalid_request_error","message":"Unsupported parameter: ` + key + `"}}`
			}
			return http.StatusUnauthorized, "{}"
		})
		_, _ = p.Complete(t.Context(), Request{Model: "m", Effort: "low", EffortCap: "low", Messages: []Message{{Role: RoleUser, Content: "x"}}})
		if len(sent) != 2 || !strings.Contains(sent[0], `"low"`) || strings.Contains(sent[1], `"low"`) || strings.Contains(strings.Join(sent, ""), `"max"`) || !strings.Contains(sent[1], `"top_k":3`) {
			t.Errorf("%s: %q", wire, sent)
		}
	}
}

func limitClient(t *testing.T, wire Wire, name string, reply func([]byte) (int, string)) Provider {
	t.Helper()
	p, err := NewFromConfig(ProviderConfig{Name: name, Wire: wire, BaseURL: "http://llm.test", APIKey: "k", Model: "m",
		TokenSource: func(context.Context) (string, string, error) { return "tok", "acc", nil },
		HTTPClient: &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
			b, err := io.ReadAll(r.Body)
			if err != nil {
				return nil, err
			}
			status, body := reply(b)
			return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
		})}})
	if err != nil {
		t.Fatal(err)
	}
	return p
}
