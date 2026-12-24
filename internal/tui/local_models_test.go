package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
)

func TestModelPickerLocalServers(t *testing.T) {
	t.Parallel()
	yes, no := true, false
	local := func(name string, reachable, detected *bool, models ...string) client.ProviderModels {
		return client.ProviderModels{Name: name, Title: strings.ToUpper(name), Local: true, Start: name + " serve",
			Reachable: reachable, Detected: detected, Configured: detected != nil && *detected, Models: models}
	}
	gw := client.ProviderModels{Name: "gw", Title: "Gateway", Active: true, Configured: true, Models: []string{"m1", "m2"}}
	hosted := client.ProviderModels{Name: "hosted", Title: "Hosted", KeyEnv: []string{"HOSTED_KEY"}}
	locked := local("locked", &yes, &yes)
	locked.Configured = false

	m := agentModel()
	m.opts.Model, m.provider = "m2", "gw"
	m.picker = &modelPicker{loading: true}
	m = update(t, m, modelCatalogMsg{picker: m.picker, catalog: &client.ModelCatalog{Detecting: true,
		Providers: []client.ProviderModels{gw, hosted, local("ollama", nil, nil)}}})
	if v := m.View(); !strings.Contains(v, "looking…") || !strings.Contains(v, "❯ m2") {
		t.Fatalf("while looking:\n%s", v)
	}

	// The answer comes in: found ones on top, and the cursor stays.
	found := modelCatalogMsg{picker: m.picker, again: 1, catalog: &client.ModelCatalog{
		Providers: []client.ProviderModels{gw, hosted, local("ollama", &yes, &yes, "qwen", "gemma"), local("one", &yes, &yes, "x"),
			local("empty", &yes, &yes), locked, local("gone", &no, &no), local("foreign", &yes, &no), local("off", nil, nil)}}}
	m = update(t, m, found)
	v := m.View()
	at := -1
	for _, want := range []string{"● running · 2 models", "qwen", "● running · 1 model", "● running · no models", "Gateway", "❯ m2",
		"asks for a key: onlybash --provider locked", "not running · start: gone serve", "another program has its address", "not looked for", "needs $HOSTED_KEY"} {
		i := strings.Index(v, want)
		if i <= at {
			t.Fatalf("%q is missing or in another place:\n%s", want, v)
		}
		at = i
	}
	if strings.Contains(strings.ToLower(v), "error") || strings.Contains(v, "failed") {
		t.Errorf("a server that does not run looks like a failure:\n%s", v)
	}

	// One Enter switches.
	m = update(t, m, tea.KeyMsg{Type: tea.KeyPgUp})
	if rows := m.selectableRows(); rows[m.picker.sel].model != "qwen" {
		t.Fatalf("the top is %q", rows[m.picker.sel].model)
	}
	if cmd := m.handlePickerKey(tea.KeyMsg{Type: tea.KeyEnter}); cmd == nil {
		t.Error("enter did not switch")
	}

	// An answer to a sheet that was closed is dropped.
	m.picker = &modelPicker{loading: true}
	if m = update(t, m, found); !m.picker.loading {
		t.Error("the new sheet took the old one's answer")
	}
}
