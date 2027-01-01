package model

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestReadEffort(t *testing.T) {
	for word, want := range map[string]string{
		"low": "low", "MAX": "max", " xhigh ": "xhigh", "turbo": "turbo", "Minimal": "Minimal", "none": "none", "deep_think-2.5": "deep_think-2.5", "max2": "max2",
		"hihg": "?high", "hig": "?high", "meduim": "?medium", "med": "?medium", "x-high": "?xhigh", "lwo": "?low", "maxx": "?max", "highh": "?high",
		"": "", "very high": "", "-x": "", "auto": "", "Ultracode": "", "off": "", "a/b": "", "é": "", "a\"b": "", "a\nb": "", strings.Repeat("a", 65): "", strings.Repeat("a", 64): strings.Repeat("a", 64),
	} {
		level, meant := ReadEffort(word)
		if meant != "" {
			level += "?" + meant
		}
		if level != want {
			t.Errorf("%q is read as %q, want %q", word, level, want)
		}
	}
}

// effortServer answers what takes allows and refuses the rest with what refuse
// says; sent are the levels it got, "-" for none.
func effortServer(t *testing.T, wire Wire, efforts []string, takes func(level string) bool, refuse func(level string) string) (ask func(level string) *Response, sent *[]string) {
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
		level := body.Effort + body.Config.Effort + body.Reasoning.Effort
		w.Header().Set("Content-Type", "application/json")
		if level == "" {
			*sent = append(*sent, "-")
		} else if *sent = append(*sent, level); !takes(level) {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"type": "invalid_request_error", "message": refuse(level)}})
			return
		}
		_, _ = io.WriteString(w, `{"content":[{"type":"text","text":"pong"}],"stop_reason":"end_turn","choices":[{"message":{"role":"assistant","content":"pong"},"finish_reason":"stop"}],"output":[{"type":"message","content":[{"type":"output_text","text":"pong"}]}]}`)
	}))
	t.Cleanup(srv.Close)
	p, err := NewFromConfig(ProviderConfig{Name: "gw", Wire: wire, BaseURL: srv.URL, APIKey: "k", Model: "m", Reasoning: ReasoningConfig{Efforts: efforts},
		TokenSource: func(context.Context) (string, string, error) { return "t", "a", nil }})
	if err != nil {
		t.Fatal(err)
	}
	return func(level string) *Response {
		t.Helper()
		*sent = nil
		resp, err := p.(StreamingProvider).CompleteStream(t.Context(), Request{Effort: level, Messages: []Message{{Role: RoleUser, Content: "ping"}}}, StreamHandler{Text: func(string) {}})
		if err != nil || resp.Message.Content != "pong" {
			t.Fatalf("%s: %+v, %v", level, resp, err)
		}
		return resp
	}, sent
}

// Card #539: a provider whose levels nobody told gets what a person chose, max
// and a level of its own too.
func TestChosenEffortIsSentAsItIs(t *testing.T) {
	for _, wire := range []Wire{WireOpenAI, WireResponses, WireCodex} {
		all := func(string) bool { return true }
		ask, sent := effortServer(t, wire, nil, all, nil)
		for _, level := range []string{"low", "xhigh", "max", "Turbo_2"} {
			if r := ask(level); strings.Join(*sent, " ") != level || r.EffortRefused != nil {
				t.Errorf("%s, %s: sent %v, %+v", wire, level, *sent, r.EffortRefused)
			}
		}
		// What the settings say of it goes before that.
		ask, sent = effortServer(t, wire, []string{"max", "turbo"}, all, nil)
		for level, want := range map[string]string{"max": "max", "xhigh": "high", "turbo": "turbo", "other": "-"} {
			if ask(level); strings.Join(*sent, " ") != want {
				t.Errorf("%s with efforts, %s: sent %v, want %s", wire, level, *sent, want)
			}
		}
	}
}

// A refused level: the next lower one, never a higher; the field refused: none
// at once. Both are kept in mind.
func TestRefusedLevelFalls(t *testing.T) {
	among := func(levels ...string) func(string) bool {
		return func(l string) bool { return strings.Contains(" "+strings.Join(levels, " ")+" ", " "+l+" ") }
	}
	openAI := func(l string) string {
		return "Unsupported value: 'reasoning_effort' does not support '" + l + "' with this model. Supported values are: 'low', 'medium', and 'high'."
	}
	for name, c := range map[string]struct {
		wire         Wire
		takes        func(string) bool
		refuse       func(string) string
		level        string
		first, again string
		used, named  string
		byLevel      bool
	}{
		"OpenAI names them":    {WireOpenAI, among("low", "medium", "high"), openAI, "max", "max high", "high", "high", "low medium high", true},
		"says no more":         {WireOpenAI, among("low", "medium"), func(l string) string { return "reasoning_effort " + l + " is bad" }, "max", "max xhigh high medium", "medium", "medium", "", true},
		"Codex":                {WireCodex, among("low", "medium", "high", "xhigh"), func(l string) string { return "Invalid value: '" + l + "'. reasoning.effort" }, "max", "max xhigh", "xhigh", "xhigh", "", true},
		"Anthropic":            {WireAnthropic, among("low", "high"), func(l string) string { return "output_config.effort: Input should be 'low' or 'high'" }, "max", "max high", "high", "high", "low high", true},
		"nothing below":        {WireOpenAI, among("high", "max"), func(l string) string { return "reasoning_effort must be one of high, max" }, "medium", "medium -", "-", "", "high max", true},
		"a level of one's own": {WireOpenAI, among("low", "medium", "high"), openAI, "turbo", "turbo -", "-", "", "low medium high", true},
		"its own, no reason":   {WireResponses, among("low"), func(string) string { return "bad reasoning.effort" }, "turbo", "turbo -", "-", "", "", true},
		"the field":            {WireOpenAI, among(), func(string) string { return "Unsupported parameters: max_tokens2, reasoning_effort." }, "max", "max -", "-", "", "", false},
		"the field, Anthropic": {WireAnthropic, among(), func(string) string { return "This model does not support the effort parameter." }, "max", "max -", "-", "", "", false},
		"the field, strict":    {WireAnthropic, among(), func(string) string { return "output_config: Extra inputs are not permitted" }, "turbo", "turbo -", "-", "", "", false},
	} {
		ask, sent := effortServer(t, c.wire, nil, c.takes, c.refuse)
		for i, want := range []string{c.first, c.again} {
			r := ask(c.level).EffortRefused
			if got := strings.Join(*sent, " "); got != want {
				t.Errorf("%s, request %d: sent %s, want %s", name, i+1, got, want)
			}
			if r == nil || r.Effort != c.level || r.Used != c.used || r.Level != c.byLevel || strings.Join(r.Takes, " ") != c.named {
				t.Errorf("%s, request %d: %+v", name, i+1, r)
			}
		}
	}
	// A level below the refused one is not touched, and the field refused
	// counts for every level.
	ask, sent := effortServer(t, WireOpenAI, nil, among("low", "medium", "high"), openAI)
	if ask("xhigh"); ask("high").EffortRefused != nil || strings.Join(*sent, " ") != "high" {
		t.Errorf("high after a refused xhigh: %v", *sent)
	}
	// The level it took is refused later: that is kept in mind as well.
	most := []string{"low", "medium", "high"}
	ask, sent = effortServer(t, WireOpenAI, nil, func(l string) bool { return among(most...)(l) }, func(l string) string { return "invalid value for reasoning_effort: " + l })
	ask("xhigh")
	most = most[:1]
	if ask("xhigh"); strings.Join(*sent, " ") != "high medium low" {
		t.Errorf("fewer levels than before: %v", *sent)
	}
	if ask("xhigh"); strings.Join(*sent, " ") != "low" {
		t.Errorf("fewer levels, once more: %v", *sent)
	}
	ask, sent = effortServer(t, WireOpenAI, nil, among(), func(string) string { return "Unknown parameter: reasoning_effort" })
	if ask("max"); ask("low").EffortRefused == nil || strings.Join(*sent, " ") != "-" {
		t.Errorf("low after the field was refused: %v", *sent)
	}
}

// The server's other refusal is told, and nothing is learned from the way there.
func TestRefusedEffortThenAnotherRefusal(t *testing.T) {
	cfg, n := ProviderConfig{Name: "other", BaseURL: "http://o"}, 0
	_, err := withoutRefusedEffort(context.Background(), cfg, Request{Model: "m", Effort: "max"}, func(r Request) (*Response, error) {
		if n++; r.Effort == "max" {
			return nil, fmt.Errorf("invalid value for reasoning_effort: %w", ErrInvalidRequest)
		}
		return nil, fmt.Errorf("messages are wrong: %w", ErrInvalidRequest)
	})
	if n != 2 || err == nil || !strings.Contains(err.Error(), "messages are wrong") {
		t.Errorf("%d requests, %v", n, err)
	}
	if _, ok := otherEffort.Of(context.Background(), "other\x00http://o\x00m\x00max"); ok {
		t.Error("a level was learned from a failed request")
	}
}
