package tui

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
)

func pickerModel(t *testing.T) model {
	m := agentModel()
	m.opts.Model, m.provider = "claude-sonnet-5-5", "anthropic"
	m.picker = &modelPicker{}
	m = update(t, m, modelCatalogMsg{catalog: &client.ModelCatalog{Providers: []client.ProviderModels{
		{Name: "openrouter", Title: "OpenRouter", Configured: false, KeyEnv: []string{"OPENROUTER_API_KEY"}, Models: []string{"openrouter/auto"}},
		{Name: "anthropic", Title: "Anthropic", Active: true, Configured: true, Source: "live",
			Models: []string{"claude-opus-5-5", "claude-sonnet-5-5"}},
		{Name: "ollama", Title: "Ollama", Configured: true, Local: true, Models: []string{"qwen3:8b"}},
	}}})
	return m
}

func TestModelPickerGroupsByProvider(t *testing.T) {
	t.Parallel()
	m := pickerModel(t)
	out := m.View()
	for _, want := range []string{"Select model", "Anthropic", "claude-opus-5-5", "Ollama", "qwen3:8b", "OpenRouter", "needs $OPENROUTER_API_KEY"} {
		if want == "openrouter/auto" {
			continue
		}
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in:\n%s", want, out)
		}
	}
	// Ready providers first, the active one leading; the cursor starts on
	// the current model.
	if a, o := strings.Index(out, "Anthropic"), strings.Index(out, "OpenRouter"); a > o {
		t.Fatal("unconfigured provider listed before ready ones")
	}
	if strings.Contains(out, "openrouter/auto") {
		t.Fatal("an unconfigured provider's models should stay collapsed")
	}
	if !strings.Contains(out, "❯ claude-sonnet-5-5") {
		t.Fatalf("cursor not on current model:\n%s", out)
	}
}

func TestModelPickerFilterAndChoose(t *testing.T) {
	t.Parallel()
	m := pickerModel(t)
	m = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("qwen")})
	rows := m.selectableRows()
	if len(rows) != 1 || rows[0].model != "qwen3:8b" {
		t.Fatalf("filter rows = %+v", rows)
	}
	mm, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = mm.(model)
	if cmd == nil {
		t.Fatal("enter on a ready model did not switch")
	}
	m = update(t, m, modelSetMsg{provider: "ollama", model: "qwen3:8b"})
	if m.picker != nil || m.opts.Model != "qwen3:8b" || m.provider != "ollama" {
		t.Fatalf("after switch: picker=%v model=%q provider=%q", m.picker, m.opts.Model, m.provider)
	}
}

func TestModelPickerUnconfiguredExplains(t *testing.T) {
	t.Parallel()
	m := pickerModel(t)
	m = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("openrouter")})
	m = update(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.picker == nil || !strings.Contains(m.picker.status, "OPENROUTER_API_KEY") {
		t.Fatalf("status = %+v", m.picker)
	}
	m = update(t, m, tea.KeyMsg{Type: tea.KeyEsc}) // clears filter
	m = update(t, m, tea.KeyMsg{Type: tea.KeyEsc}) // closes
	if m.picker != nil {
		t.Fatal("esc did not close the picker")
	}
}

func TestRejectedModelSelectionPreservesDefault(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	if err := config.SetModelSelection("previous", "saved"); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(config.SettingsPath())
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "unavailable", http.StatusBadRequest) }))
	defer srv.Close()
	m := pickerModel(t)
	m.opts.Client = client.New(srv.URL)
	result := m.setModel("different", "rejected", modelScopeDefault)().(modelSetMsg)
	after, err := os.ReadFile(config.SettingsPath())
	if err != nil || result.err == nil || string(after) != string(before) {
		t.Fatalf("rejected selection changed settings: %v, %v", result.err, err)
	}
}
