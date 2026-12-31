package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/account"
	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/i18n"
)

func TestGermanModels(t *testing.T) {
	inGerman(t)
	m := pickerModel(t)
	m.height = 40
	for _, width := range []int{60, 100} {
		m.width = width
		fitsAsEnglish(t, "/model", width, func() string { return m.renderModelPicker(width, 40) })
	}
	if v := stripANSI(m.renderModelPicker(100, 40)); !strings.Contains(v, "Modell wählen") || !strings.Contains(v, "Gilt: als Standard für neue Sitzungen") {
		t.Errorf("%s", v)
	}
	m.picker.sessionOnly = true
	if v := stripANSI(m.renderModelPicker(100, 40)); !strings.Contains(v, "Gilt: nur für diese Sitzung") {
		t.Errorf("%s", v)
	}
}

func TestGermanLogin(t *testing.T) {
	inGerman(t)
	m := newModel(plainOpts())
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	flow := account.Start(account.Person)
	defer flow.Close()
	for name, s := range map[string]*loginSheet{
		"asking": {asking: true}, "a browser": {opened: true}, "an address": {copied: true}, "over": {over: true, err: "No."}, "busy": {busy: true},
	} {
		s.flow, s.ctx, s.cancel = flow, ctx, cancel
		m.login = s
		for _, width := range []int{60, 100} {
			fitsAsEnglish(t, name, width, func() string { return m.renderLogin(width) })
		}
	}
	if v := m.renderLogin(100); strings.Contains(v, "esc to") {
		t.Errorf("%s", v)
	}
}

func TestGermanLeaving(t *testing.T) {
	inGerman(t)
	for _, width := range []int{60, 100} {
		fitsAsEnglish(t, "leaving", width, func() string {
			m := newModel(plainOpts())
			m.goal = &goalState{cond: "x"}
			m.queued = []string{"later"}
			m.leave()
			return m.renderLeaveSheet(width)
		})
	}
}

func TestGermanMemory(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	inGerman(t)
	o := plainOpts()
	o.Workspace = t.TempDir()
	m := newModel(o)
	m.height = 40
	m.openMemory()
	for _, width := range []int{60, 100} {
		m.width = width
		fitsAsEnglish(t, "/memory", width, func() string { return m.renderMemorySheet(width) })
	}
}

// The note of /rewind has one part that a message nobody typed changes.
func TestRewindNoteInGerman(t *testing.T) {
	inGerman(t)
	note, part := i18n.T("Rewound the conversation to before this prompt; it is back in the input. Files the agent changed are not restored."), i18n.T("this prompt; it is back in the input")
	if !strings.Contains(note, part) || part == i18n.T("that message") {
		t.Errorf("%q has no %q", note, part)
	}
}

// What a cloud provider lacks is written in internal/config.
func TestCloudNeedsInGerman(t *testing.T) {
	inGerman(t)
	for _, auth := range []string{config.AuthAWS, config.AuthGoogle, config.AuthAzure} {
		for _, short := range []bool{true, false} {
			few, all := config.CloudNeeds(auth)
			if said := cloudNeeds(&client.ProviderModels{Auth: auth}, short); said == few || said == all || said == "" {
				t.Errorf("%s: %q", auth, said)
			}
		}
	}
}

func TestEffortInGerman(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	inGerman(t)
	m := newModel(plainOpts())
	if said, failed := m.effortText("p", "x", "high --session"); failed || !strings.HasPrefix(said, "Effort-Stufe high, nur für diese Sitzung: sorgfältige Arbeit an schwierigeren Problemen.") {
		t.Errorf("%q", said)
	}
	if said, failed := m.effortText("p", "x", "so viel"); !failed || !strings.Contains(said, "Unbekannte Effort-Stufe \"so viel\". Aufruf: /effort STUFE") {
		t.Errorf("%q", said)
	}
}
