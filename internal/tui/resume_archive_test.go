package tui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/client"
)

// Card #432: ctrl+e archives the highlighted conversation or brings it back,
// ctrl+s shows and hides the archived ones.
func TestResumePickerArchives(t *testing.T) {
	var asked []string
	status := http.StatusOK
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in map[string]any
		_ = json.NewDecoder(r.Body).Decode(&in)
		on := "off"
		if in["archived"] == true {
			on = "on"
		}
		asked = append(asked, r.Method+" "+r.URL.Path+" "+on)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer ts.Close()
	p := newResumePicker(client.New(ts.URL), "/w", pickerRows(), plainStyles, new(model).errText)
	p.Hide(map[string]bool{"ses_a": true})
	press := func(k tea.KeyType) {
		t.Helper()
		cmd, action := p.Update(tea.KeyMsg{Type: k})
		if action != ResumeStay {
			t.Fatalf("%v closed the picker", k)
		}
		settle(p, cmd)
	}
	shown := func(want, selected string) {
		t.Helper()
		if got := strings.Join(p.Shown(), " "); got != want || p.Selected() != selected {
			t.Fatalf("shown %q, on %q; want %q, on %q\n%s", got, p.Selected(), want, selected, pickerView(p, 100))
		}
	}
	shown("ses_b ses_c ses_d", "ses_b")
	press(tea.KeyDown)
	press(tea.KeyCtrlE)
	shown("ses_b ses_d", "ses_d")
	press(tea.KeyCtrlE)
	shown("ses_b", "ses_b")
	press(tea.KeyCtrlS)
	shown("ses_a ses_b ses_c ses_d", "ses_b")
	press(tea.KeyDown)
	wantView(t, pickerView(p, 100), "Release notes · archived", "❯ Gateway fix · archived · 3 hours ago", "ctrl+e bring back", "ctrl+s hide archived")
	press(tea.KeyCtrlE)
	shown("ses_a ses_b ses_c ses_d", "ses_c")
	press(tea.KeyCtrlS)
	shown("ses_b ses_c", "ses_c")
	if got := strings.Join(asked, ", "); got != "PATCH /v1/sessions/ses_c on, PATCH /v1/sessions/ses_d on, PATCH /v1/sessions/ses_c off" {
		t.Fatalf("asked %s", got)
	}
	status = http.StatusBadRequest // an older daemon
	press(tea.KeyCtrlE)
	shown("ses_b ses_c", "ses_c")
	wantView(t, pickerView(p, 100), "Could not archive it.")
	for _, l := range strings.Split(p.View(60, 24), "\n") {
		if ansi.StringWidth(l) > 60 || strings.HasSuffix(l, "…") {
			t.Errorf("cut at 60 columns: %q", l)
		}
	}
	p.Hide(map[string]bool{"ses_b": true, "ses_c": true})
	shown("", "")
	wantView(t, pickerView(p, 100), "Every conversation here is archived.", "ctrl+s show archived")
}
