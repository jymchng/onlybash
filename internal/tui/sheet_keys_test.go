package tui

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"unsafe"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/account"
	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/skills"
	"github.com/jymchng/onlybash/internal/snapshot"
)

// everySheet opens each sheet there is; TestSheetsNeedNoMouse finds one that is missing.
func everySheet() map[string]func(*model) {
	return map[string]func(*model){
		"switchAsk": func(m *model) {
			m.askSwitch(&switchAsk{title: "Change?", keep: "a", no: func(*model) tea.Cmd { return nil }})
		},
		"themes": func(m *model) { m.themes = m.themeList() },
		"picker": func(m *model) {
			m.picker = &modelPicker{}
			m.Update(modelCatalogMsg{catalog: &client.ModelCatalog{Providers: []client.ProviderModels{{Name: "p", Title: "P", Configured: true, Models: []string{"alpha", "beta"}}}}})
		},
		"autocompact": func(m *model) { m.openAutocompactSheet() },
		"memoryPanel": func(m *model) { m.openMemory() },
		"pluginPanel": func(m *model) { m.pluginCommand("") },
		"skillsPanel": func(m *model) { m.openSkillsSheet([]skills.Skill{{Name: "a"}, {Name: "b"}}, nil) },
		"bg":          func(m *model) { m.openBackground() },
		"runs":        func(m *model) { m.openRuns("") },
		"info":        func(m *model) { m.openInfo("Config") },
		"mcpPanel":    func(m *model) { m.openMCPSheet() },
		"hooksPanel":  func(m *model) { m.openHooksSheet() },
		"permPanel":   func(m *model) { m.openPermissions() },
		"transcript":  func(m *model) { m.openTranscript() },
		"leaving":     func(m *model) { m.queued = []string{"/compact"}; m.leave() },
		"rewindPanel": func(m *model) { m.rewindPanel = &rewindSheet{plan: &snapshot.Result{}} },
		"diff": func(m *model) {
			m.diff = &diffPanel{turn: -1, repos: []string{"/shop", "/api"}, base: diffUncommitted, turns: []diffTurn{{task: "tsk_1", text: "one"}}, files: []diffFile{{path: "a.go", add: 1}, {path: "b.go", del: 1}}}
		},
		"login": func(m *model) {
			// The site is not asked here: login_test.go has the rest of its keys.
			ctx, cancel := context.WithCancel(context.Background())
			m.login = &loginSheet{flow: account.Start(account.Person), ctx: ctx, cancel: cancel}
		},
		"resumePanel": func(m *model) {
			m.resumePanel = newResumePicker(nil, "", nil, m.styles, m.errTextLater())
		},
	}
}

// Every sheet says which key closes it, and that key does, on the full
// screen and for a screen reader. The sheets are found in the model, so a new
// one has to be added here.
func TestSheetsNeedNoMouse(t *testing.T) {
	t.Parallel()
	open := everySheet()
	for i, typ := 0, reflect.TypeFor[model](); i < typ.NumField(); i++ {
		m := waitingModel()
		f := reflect.ValueOf(&m).Elem().Field(i)
		if f.Kind() != reflect.Pointer || !f.IsNil() || f.Type().Elem().Kind() != reflect.Struct {
			continue
		}
		reflect.NewAt(f.Type(), unsafe.Pointer(f.UnsafeAddr())).Elem().Set(reflect.New(f.Type().Elem()))
		if _, ok := m.openPanel(); ok && open[typ.Field(i).Name] == nil {
			t.Errorf("the sheet %s is not tried", typ.Field(i).Name)
		}
	}
	for name, show := range open {
		m := waitingModel()
		show(&m)
		if _, ok := m.openPanel(); !ok {
			t.Errorf("%s did not open", name)
			continue
		}
		s := newReaderSession(t, nil)
		show(s.m.m)
		s.send(nil)
		for where, text := range map[string]string{"full screen": m.View(), "screen reader": s.fresh()} {
			if !strings.Contains(strings.ToLower(text), "esc") {
				t.Errorf("%s, %s: no word of esc:\n%s", name, where, text)
			}
			if where == "screen reader" && strings.ContainsAny(text, "❯─▔│█") {
				t.Errorf("%s: signs for the eye in %q", name, text)
			}
		}
		m = pressKeys(t, m, kDown, kUp, tea.KeyMsg{Type: tea.KeyTab})
		for range 3 { // a page of it may close first
			if _, ok := m.openPanel(); ok {
				m = pressKeys(t, m, kEsc)
			}
		}
		if _, ok := m.openPanel(); ok {
			t.Errorf("%s: esc does not close it", name)
		}
	}
}
