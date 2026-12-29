package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/i18n"
)

func TestGermanBackground(t *testing.T) {
	m, sent := tasksModel(t)
	inGerman(t)
	code := 3
	m.shells = []client.Shell{{ID: "sh_1", Command: "make all", State: "exited", ExitCode: &code, Background: true, StartedAt: time.Now(), Output: "one\ntwo"}}
	for _, width := range []int{60, 100} {
		m.width = width
		for _, earlier := range []bool{false, true} {
			m.bg = &bgSheet{copies: m.bg.copies, earlier: earlier}
			fitsAsEnglish(t, "the list", width, func() string { return m.renderBackgroundSheet(width) })
		}
		m.bg.detail = "sh_1"
		fitsAsEnglish(t, "a shell", width, func() string { return m.renderBackgroundSheet(width) })
		m.bg.detail = ""
		for _, o := range m.otherRows() {
			for _, ask := range []bool{false, true} {
				m.bg.other, m.bg.ask = &o, ask
				fitsAsEnglish(t, o.kind, width, func() string { return m.renderBackgroundSheet(width) })
			}
		}
		m.bg.other = nil
	}
	// The keys do what they do in English.
	m.bg = &bgSheet{copies: m.bg.copies}
	i := 0
	for rows, _, _ := m.bgRows(); rows[i].other == nil || rows[i].other.kind != bgReminder; i++ {
	}
	m.bg.cursor = i
	m, _ = pressBg(t, m, "x")
	if v := stripANSI(m.renderBackgroundSheet(100)); !strings.Contains(v, "Erinnerung entfernen?") || !strings.Contains(v, "❯ Nein, behalten") {
		t.Errorf("%s", v)
	}
	m, cmd := pressBg(t, m, "y")
	drain(t, cmd)
	if got := strings.Join(sent(), ""); got != "DELETE /v1/schedules/sch_day" {
		t.Errorf("asked the server %q", got)
	}
}

func TestGermanWorkflowRuns(t *testing.T) {
	inGerman(t)
	run := demoRun("running")
	killed := demoRun("killed")
	killed.ID = "sh_0"
	m := runsModel(t, killed, run)
	for _, width := range []int{60, 100} {
		m.width = width
		draw := func() string { return m.renderRunsSheet(width) }
		m.openRuns("")
		fitsAsEnglish(t, "runs", width, draw)
		all := m.shells
		m.shells = nil
		fitsAsEnglish(t, "no runs", width, draw)
		m.shells = all
		for _, s := range []client.Shell{run, killed} {
			m.openRuns(s.ID)
			m.runs.loaded = &s
			fitsAsEnglish(t, "a run", width, draw)
			m.runs.inside, m.runs.phase = true, "Read"
			fitsAsEnglish(t, "a phase", width, draw)
			m.runs.agent = 1
			fitsAsEnglish(t, "an agent", width, draw)
		}
	}
	for _, state := range []string{"completed", "failed", "killed"} {
		run.State = state
		english, german := core.Notice{}, core.Notice{}
		i18n.Use("en")
		english = runNotice(&run)
		i18n.Use("de")
		if german = runNotice(&run); german.State != english.State || german.Text == english.Text || !strings.Contains(german.Text, `"triage"`) {
			t.Errorf("%+v, in English %+v", german, english)
		}
	}
}

func TestGermanResume(t *testing.T) {
	inGerman(t)
	c, _ := lookServer(t, nil)
	p := newResumePicker(c, "/work", pickerRows(), newStyles(true), nil)
	settle(p, p.Start())
	name := "a name"
	for _, width := range []int{60, 100} {
		draw := func() string { return p.View(width, 40) }
		fitsAsEnglish(t, "the picker", width, draw)
		p.look.name = &name
		fitsAsEnglish(t, "a new name", width, draw)
		p.look.name = nil
		pressPicker(p, "space")
		fitsAsEnglish(t, "preview", width, draw)
		pressPicker(p, "esc")
	}
}

func TestGermanHub(t *testing.T) {
	inGerman(t)
	m := newModel(plainOpts())
	m.overlay = &overlayState{loaded: true}
	draw := func(width int) func() string { return func() string { return m.renderAgentHub(width, 40) } }
	for _, width := range []int{60, 100} {
		m.overlay.sessions = nil
		fitsAsEnglish(t, "empty", width, draw(width))
		m.overlay.sessions = []hubSession{
			{SessionID: "ses_1", Name: "one", State: core.TaskWaitingApproval, Brief: "asks"},
			{SessionID: "ses_2", Name: "two", State: core.TaskRunning, Brief: "works"},
			{SessionID: "ses_3", Name: "three", State: core.TaskCompleted, Brief: "is through", Started: time.Now(), Finished: time.Now()},
			{SessionID: "ses_4", Current: true},
		}
		fitsAsEnglish(t, "sessions", width, draw(width))
		m.overlay.shortcuts = true
		fitsAsEnglish(t, "shortcuts", width, draw(width))
		m.overlay.shortcuts, m.overlay.replying = false, true
		fitsAsEnglish(t, "a reply", width, draw(width))
		m.overlay.replying = false
	}
	// The groups come in the same order, each with its own sessions.
	want := []string{"Braucht dich", "Bei der Arbeit", "Fertig"}
	for i, g := range m.overlay.groups() {
		if i18n.Look(g.name) != want[i] {
			t.Errorf("group %d is %q", i, g.name)
		}
	}
}

func TestGermanAgents(t *testing.T) {
	inGerman(t)
	st := newStyles(true)
	now := time.Now()
	for _, e := range []subagentEntry{{Brief: "count words"}, {Teammate: "ann"}} {
		for _, state := range []core.TaskState{core.TaskCompleted, core.TaskFailed, core.TaskCancelled} {
			e.State, e.Error, e.Started, e.Finished = state, "it broke", now, now
			fitsAsEnglish(t, string(state), 100, func() string { return renderAgentNotice(st, e, now) })
			if v := e.label(); state != core.TaskCompleted && !strings.HasPrefix(v, "Gescheitert: ") && !strings.HasPrefix(v, "Beendet · ") {
				t.Errorf("%s: %q", state, v)
			}
		}
	}
	// A result that the program wrote is translated, the output of a command is not.
	for content, want := range map[string]string{
		`{"shell_id":"sh_1"}`: "Läuft im Hintergrund", `{"stdout":"Running in the background"}`: "Running in the background\n", `{"stdout":"Stopped"}`: "Stopped",
	} {
		v := renderTranscriptEntries(&Options{Plain: true}, st, []map[string]any{
			{"role": "assistant", "tool_calls": []any{map[string]any{"id": "c", "name": "bash", "arguments": `{"command":"x"}`}}},
			{"role": "tool", "tool_call_id": "c", "name": "bash", "content": content}}, 100)
		if !strings.Contains(v, want) {
			t.Errorf("%s: %s", content, v)
		}
	}
	if w := lipgloss.Width(padCells("für ", 6)); w != 6 {
		t.Errorf("%d cells", w)
	}
}
