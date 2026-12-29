package tui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

// A stricter mode that does not reach the server is not taken back on the
// screen, where the next prompt would send the looser one: it is sent again
// until it arrives (card #500).
func TestStricterModeIsSentAgain(t *testing.T) {
	m, _ := modeModel(t, core.PermBypass)
	var fails, taken int
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fails < 2 {
			fails++
			http.Error(w, `{"error":{"code":"internal","message":"the database is gone"}}`, http.StatusInternalServerError)
			return
		}
		taken++
		_, _ = w.Write([]byte(`{}`))
	}))
	defer s.Close()
	m.opts.Client, m.opts.Permission = client.New(s.URL), core.PermBypass
	push := m.choosePermission(core.PermManual)
	for try := range 2 {
		mm, again := m.Update(push())
		m = mm.(model)
		if m.opts.Permission != core.PermManual || again == nil {
			t.Fatalf("try %d: footer %q", try, m.opts.Permission)
		}
		mm, push = m.Update(permissionAgainMsg{push: permissionPush{m.sessionID, core.PermManual, true}, gen: m.permGen})
		m = mm.(model)
		if push == nil {
			t.Fatal("it is not sent again")
		}
	}
	m = update(t, m, push())
	if taken != 1 || m.opts.Permission != core.PermManual || m.permWas != core.PermManual {
		t.Fatalf("taken %d times, footer %q", taken, m.opts.Permission)
	}
	if said := strings.Count(saidErrors(&m), "is sent again until"); said != 1 {
		t.Errorf("said %d times", said)
	}
	// Another choice since then ends it.
	if cmd := m.pushPermissionAgain(permissionAgainMsg{push: permissionPush{m.sessionID, core.PermPlan, true}, gen: m.permGen - 1}); cmd != nil {
		t.Error("an old choice is sent again")
	}
}

// What the server says about a mode it could not store is on the screen.
func TestUnstoredModeIsSaid(t *testing.T) {
	m, _ := modeModel(t, core.PermBypass)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"permission_mode":"manual","permission_mode_unsaved":"It could not be stored: the disk is full."}`))
	}))
	defer s.Close()
	m.opts.Client = client.New(s.URL)
	m = update(t, m, m.choosePermission(core.PermManual)())
	if m.opts.Permission != core.PermManual || !strings.Contains(saidErrors(&m), "the disk is full") {
		t.Fatalf("footer %q, history %q", m.opts.Permission, m.history)
	}
}

func saidErrors(m *model) (all string) {
	for _, s := range m.errTexts {
		all += s + "\n"
	}
	return all
}
