package tui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
)

// ←/→ in the list of /model choose the effort; Enter applies and saves both,
// ctrl+s keeps both to this session.
func TestModelPickerEffort(t *testing.T) {
	for _, key := range []string{"enter", "ctrl+s"} {
		t.Setenv("ONLYBASH_HOME", t.TempDir())
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"ses_1"}`))
		}))
		saved, err := config.LoadEffort(nil)
		if err != nil {
			t.Fatal(err)
		}
		m := newModel(plainOpts())
		m.width, m.height, m.opts.Client, m.sessionID = 100, 40, client.New(srv.URL), "ses_1"
		m.opts.SavedEffort = saved
		m.picker = &modelPicker{targetSession: "ses_1", catalog: &client.ModelCatalog{Providers: []client.ProviderModels{
			{Name: "p", Title: "P", Configured: true, Models: []string{"one", "two"}}}}}
		see := func(what string) {
			t.Helper()
			if v := stripANSI(m.View()); !strings.Contains(v, what) {
				t.Fatalf("%s: %q is not there:\n%s", key, what, v)
			}
		}
		see("Effort: auto · ←/→ to adjust")
		m, _ = strike(t, m, "down", "right")
		see("Effort: high")
		m, _ = strike(t, m, "left", "left", "left", "left")
		see("Effort: low")
		m, _ = strike(t, m, "right", "right", "right", "right", "right", "right")
		see("Effort: max, this session only")
		m, _ = strike(t, m, "left")
		see("Effort: xhigh")
		m, cmd := strike(t, m, key)
		if cmd == nil {
			t.Fatal("nothing is applied")
		}
		m = update(t, m, cmd())
		if m.picker != nil || m.opts.Model != "two" || m.opts.EffortLevel() != "xhigh" || !strings.Contains(m.toast, "effort xhigh") {
			t.Errorf("%s: model %q, effort %q, said %q", key, m.opts.Model, m.opts.EffortLevel(), m.toast)
		}
		want := "xhigh"
		if key == "ctrl+s" {
			want = ""
		}
		if got := m.opts.SavedEffort.For("two").Level; got != want {
			t.Errorf("%s: saved %q, want %q", key, got, want)
		}
		srv.Close()
	}
}

// A level that the variable sets is not chosen here.
func TestModelPickerEffortOfTheVariable(t *testing.T) {
	t.Setenv("ONLYBASH_EFFORT_LEVEL", "low")
	m := pickerModel(t)
	m, _ = strike(t, m, "right")
	if v := stripANSI(m.View()); strings.Contains(v, "Effort:") {
		t.Error(v)
	}
}
