package tui

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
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

// The models that --settings leaves out stay out when the list is asked for
// again, with what the look at this computer found.
func TestModelPickerRefreshKeepsTheFilter(t *testing.T) {
	config.UseFlag(&config.Settings{AvailableModels: []string{"m1", "qwen"}})
	defer config.UseFlag(nil)
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		asked = append(asked, r.URL.RawQuery)
		gw := `{"name":"gw","title":"Gateway","active":true,"configured":true,"models":["m1","m2"]}`
		if len(asked) == 1 {
			fmt.Fprintf(w, `{"detecting":true,"providers":[%s]}`, gw)
			return
		}
		fmt.Fprintf(w, `{"providers":[%s,{"name":"ollama","title":"Ollama","local":true,"configured":true,"reachable":true,"detected":true,"models":["gemma","qwen"]}]}`, gw)
	}))
	defer srv.Close()
	m := agentModel()
	m.opts.Client, m.opts.Model, m.provider = client.New(srv.URL), "m1", "gw"
	listed := func() string {
		var ids []string
		for _, r := range m.selectableRows() {
			ids = append(ids, r.model)
		}
		return strings.Join(ids, " ")
	}

	next, again := m.Update(m.openModelPicker()())
	m = next.(model)
	if got := listed(); got != "m1" || again == nil {
		t.Fatalf("at first: %q, asks again: %t", got, again != nil)
	}
	next, again = m.Update(again())
	m = next.(model)
	if got := listed(); got != "qwen m1" || again != nil {
		t.Errorf("after the refresh: %q, asks again: %t", got, again != nil)
	}
	if strings.Join(asked, " ") != "detect=now " {
		t.Errorf("asked with %q", asked)
	}
}
