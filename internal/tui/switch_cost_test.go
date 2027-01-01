package tui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

const switchPrices = `{"modelPricing": {
  "gpt-5.6": {"input": 1, "output": 5, "cacheRead": 0.1},
  "claude-opus-5-6": {"input": 5, "output": 25, "cacheRead": 0.5, "cacheWrite": 6.25}}}`

// answered puts a long conversation into m whose last answer was read from
// the cache, ago; more overrides what the provider reported.
func answered(m *model, ago time.Duration, more map[string]any) {
	data := map[string]any{"context_tokens": 183000.0, "autocompact_tokens": 400000.0,
		"input_tokens": 500.0, "cache_read_tokens": 182000.0, "cache_write_tokens": 340.0,
		"provider": "openai", "model": "gpt-5.6", "effort": ""}
	for k, v := range more {
		data[k] = v
	}
	m.readContext(&core.Event{Type: "context.usage", Data: data, At: time.Now().Add(-ago)})
}

func key(t *testing.T, m model, k tea.KeyType) (model, tea.Cmd) {
	t.Helper()
	mm, cmd := m.Update(tea.KeyMsg{Type: k})
	return mm.(model), cmd
}

func shownNow(m *model) string { return strings.Join(strings.Fields(stripANSI(m.View())), " ") }

func withPicker(t *testing.T, m model, choose string) model {
	t.Helper()
	m.picker = &modelPicker{targetSession: m.sessionID}
	m = update(t, m, modelCatalogMsg{currentProvider: m.provider, currentModel: m.opts.Model, catalog: &client.ModelCatalog{Providers: []client.ProviderModels{
		{Name: "openai", Title: "OpenAI", Configured: true, Models: []string{"gpt-5.6", "gpt-6-luna"}},
		{Name: "anthropic", Title: "Anthropic", Configured: true, Models: []string{"claude-opus-5-6"}}}}})
	return update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(choose)})
}

// askingServer has every question asked, as a server does whose hooks allow
// nothing.
func askingServer(t *testing.T) *client.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Question  string
			Confirmed bool
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		w.Header().Set("Content-Type", "application/json")
		if in.Question != "" && !in.Confirmed {
			w.WriteHeader(http.StatusConflict)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": "model_switch_ask", "message": in.Question}})
			return
		}
		_, _ = w.Write([]byte("{}"))
	}))
	t.Cleanup(srv.Close)
	return client.New(srv.URL)
}

// enterAndAnswer presses Enter on the chosen model and takes the answer in.
func enterAndAnswer(t *testing.T, m model) model {
	t.Helper()
	m, cmd := key(t, m, tea.KeyEnter)
	if cmd == nil {
		t.Fatal("nothing was sent")
	}
	return update(t, m, cmd())
}

func TestModelSwitchAsks(t *testing.T) {
	m := effortModel(t, switchPrices)
	m.width, m.height, m.sessionID = 100, 30, "ses_1"
	m.opts.Client = askingServer(t)
	answered(&m, time.Minute, nil)
	m = withPicker(t, m, "opus")
	m = enterAndAnswer(t, m)
	if m.switchAsk == nil || m.opts.Model != "gpt-5.6" {
		t.Fatal("the model was changed without a question")
	}
	var cmd tea.Cmd
	// 182,340 tokens at $6.25 (Anthropic charges for writing them) and $0.10.
	wantIn(t, shownNow(&m), "Change the model to claude-opus-5-6?", "182.3k tokens", "about $1.14 instead of $0.02", "esc to keep gpt-5.6")

	if m, cmd = key(t, m, tea.KeyEnter); cmd != nil || m.switchAsk == nil {
		t.Fatal("an Enter pressed at once answered the question")
	}
	m.switchAsk.pauseEnds = time.Time{}
	yes, cmd := key(t, m, tea.KeyEnter)
	if cmd == nil || yes.switchAsk != nil {
		t.Fatal("Enter does not change the model")
	}
	if set := cmd().(modelSetMsg); set.model != "claude-opus-5-6" || set.provider != "anthropic" || set.scope != modelScopeDefault || set.err != nil {
		t.Fatalf("Enter set %+v", set)
	}
	no, cmd := key(t, m, tea.KeyEsc)
	if cmd != nil || no.switchAsk != nil || no.picker == nil || no.opts.Model != "gpt-5.6" {
		t.Fatal("esc is not back to the list with nothing changed")
	}

	// Without a price for the model no amount is said.
	m = withPicker(t, no, "")
	m.picker.filter = "luna"
	m = enterAndAnswer(t, m)
	if s := shownNow(&m); m.switchAsk == nil || strings.Contains(s, "$") {
		t.Errorf("no price: %s", s)
	}
}

func TestModelSwitchDoesNotAsk(t *testing.T) {
	m := effortModel(t, "")
	m.sessionID, m.opts.Client = "ses_1", askingServer(t)
	none := map[string]any{"cache_read_tokens": 0.0, "cache_write_tokens": 0.0}
	for name, c := range map[string]struct {
		do     func(*model)
		choose string
	}{
		"nothing answered yet": {func(*model) {}, "opus"},
		"the last answer's":    {func(m *model) { answered(m, 0, nil); m.opts.Model = "other" }, "gpt-5.6"},
		"expired":              {func(m *model) { answered(m, 5*time.Minute, nil) }, "opus"},
		"short":                {func(m *model) { answered(m, 0, map[string]any{"cache_read_tokens": 40000.0}) }, "opus"},
		"no cache reported":    {func(m *model) { answered(m, 0, none) }, "opus"},
		"older server":         {func(m *model) { answered(m, 0, map[string]any{"model": nil}) }, "opus"},
		"after /clear":         {func(m *model) { answered(m, 0, nil); m.leaveConversation() }, "opus"},
		"after compaction": {func(m *model) {
			answered(m, 0, nil)
			m.readContext(&core.Event{Type: "context.compacted", Data: map[string]any{"tokens_after": 900.0}})
		}, "opus"},
	} {
		m := m
		c.do(&m)
		m = withPicker(t, m, c.choose)
		if m := enterAndAnswer(t, m); m.switchAsk != nil {
			t.Errorf("%s: asked", name)
		}
	}
	// Another conversation's model, chosen from the hub's view of it.
	answered(&m, 0, nil)
	m = withPicker(t, m, "opus")
	m.picker.targetSession = "ses_2"
	if m := enterAndAnswer(t, m); m.switchAsk != nil {
		t.Error("asked about another conversation")
	}
}

func TestCacheLife(t *testing.T) {
	m := effortModel(t, "")
	for _, c := range []struct {
		ttl, provider string
		ago           time.Duration
		ask           bool
	}{
		{"1h", "openai", 59 * time.Minute, true}, {"1h", "openai", time.Hour, false},
		{"24h", "openai", 23 * time.Hour, true}, {"24h", "anthropic", 2 * time.Hour, false},
	} {
		t.Setenv("ONLYBASH_PROMPT_CACHE_TTL", c.ttl)
		answered(&m, c.ago, map[string]any{"provider": c.provider})
		if got := m.modelSwitchCost("xai", "grok-5") != ""; got != c.ask {
			t.Errorf("%s at %s after %s: asked %v", c.ttl, c.provider, c.ago, got)
		}
	}
}

func TestEffortSwitchAsks(t *testing.T) {
	m := effortModel(t, switchPrices)
	m.width, m.height = 100, 30
	settings := filepath.Join(os.Getenv("ONLYBASH_HOME"), "settings.json")
	answered(&m, time.Minute, nil)
	m.effortCommand("high")
	if m.switchAsk == nil || taskMetadata(&m.opts)["effort"] != "" {
		t.Fatal("the effort was changed without a question")
	}
	wantIn(t, shownNow(&m), "Change the effort to high?", "each effort level has a cache of its own", "182.3k tokens", "about $0.23 instead of $0.02", "esc to keep auto")

	no, _ := key(t, m, tea.KeyEsc)
	if b, _ := os.ReadFile(settings); no.switchAsk != nil || no.opts.EffortPicked || string(b) != switchPrices {
		t.Fatalf("esc changed something: %s", b)
	}
	wantIn(t, stripANSI(strings.Join(no.history, "")), "Not changed. Effort level: auto")

	// From the slider the same question; ultracode, moved with it, waits too.
	slid := m
	slid.switchAsk = nil
	slid.effortCommand("")
	pressInfo(&slid, "end", "tab", "enter")
	if slid.info != nil || slid.switchAsk == nil || slid.opts.ultracodeOn() {
		t.Fatal("the slider did not ask")
	}
	wantIn(t, shownNow(&slid), "Change the effort to max?")
	if kept, _ := key(t, slid, tea.KeyEsc); kept.opts.ultracodeOn() || kept.opts.EffortPicked {
		t.Error("esc changed something")
	}
	slid.switchAsk.pauseEnds = time.Time{}
	if done, _ := key(t, slid, tea.KeyEnter); !done.opts.ultracodeOn() || taskMetadata(&done.opts)["effort"] != "max" {
		t.Error("Enter does not change both")
	}

	m.switchAsk.pauseEnds = time.Time{}
	yes, _ := key(t, m, tea.KeyEnter)
	if yes.switchAsk != nil || taskMetadata(&yes.opts)["effort"] != "high" {
		t.Fatal("Enter does not change the effort")
	}
	if yes.effortCommand("auto"); yes.switchAsk != nil {
		t.Error("asked on the way back to the level of the last answer")
	}
}

func TestEffortSwitchDoesNotAsk(t *testing.T) {
	const saved = `{"modelSettings": {"gpt-5.6": {"effortLevel": "high"}}}`
	for _, c := range []struct {
		name, settings, provider, model, last, args string
		more                                        map[string]any
		ask                                         bool
	}{
		{"openai", "", "openai", "gpt-5.6", "low", "high", nil, true},
		{"claude", "", "anthropic", "claude-opus-4-8", "low", "high", nil, true},
		{"claude at a gateway", "", "openrouter", "anthropic/claude-opus-4.8", "low", "high", nil, true},
		{"gpt at a gateway", "", "openrouter", "openai/gpt-5.6", "low", "high", nil, true},
		{"back to the saved level", saved, "openai", "gpt-5.6", "low", "auto --session", nil, true},
		{"remove the saved level", saved, "openai", "gpt-5.6", "high", "auto", nil, true},

		{"same level", "", "openai", "gpt-5.6", "high", "high", nil, false},
		{"same as saved", saved, "openai", "gpt-5.6", "high", "auto --session", nil, false},
		{"runs as the same", "", "anthropic", "claude-opus-4-6", "high", "xhigh", nil, false},
		{"max", "", "openai", "gpt-5.6", "high", "max", nil, true},
		{"a level of one's own", "", "openai", "gpt-5.6", "high", "turbo", nil, true},
		{"the default by name", "", "anthropic", "claude-opus-5-6", "", "medium", nil, false},
		{"the older default by name", "", "anthropic", "claude-opus-4-8", "high", "auto", nil, false},
		{"takes no level", "", "anthropic", "claude-haiku-4-5", "", "high", nil, false},
		{"refused", "", "openai", "gpt-5.6", "low", "high", map[string]any{"effort_refused": true}, false},
		{"not known to depend on it", "", "deepseek", "deepseek-chat", "low", "high", nil, false},
		{"another model answered", "", "openai", "gpt-5.6", "low", "high", map[string]any{"model": "gpt-6-luna"}, false},
		{"no cache", "", "openai", "gpt-5.6", "low", "high", map[string]any{"cache_read_tokens": 0.0}, false},
		{"only shows it", "", "openai", "gpt-5.6", "low", "status", nil, false},
		{"unknown level", "", "openai", "gpt-5.6", "low", "hihg", nil, false},
	} {
		m := effortModel(t, c.settings)
		m.provider, m.opts.Model = c.provider, c.model
		more := map[string]any{"provider": c.provider, "model": c.model, "effort": c.last}
		for k, v := range c.more {
			more[k] = v
		}
		answered(&m, 0, more)
		m.effortCommand(c.args)
		if got := m.switchAsk != nil; got != c.ask {
			t.Errorf("%s: asked %v", c.name, got)
		}
	}
	// The variable decides, whatever /effort says.
	m := effortModel(t, "")
	t.Setenv("ONLYBASH_EFFORT_LEVEL", "low")
	answered(&m, 0, map[string]any{"effort": "low"})
	if m.effortCommand("high"); m.switchAsk != nil {
		t.Error("asked although the variable keeps the level")
	}
}
