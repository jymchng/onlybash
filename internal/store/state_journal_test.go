package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
)

func openJournaled(t *testing.T, dir string) *Memory {
	t.Helper()
	m, err := OpenMemoryFileWithSessionLogs(filepath.Join(dir, "state.json"), filepath.Join(dir, "sessions"), 0)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// withJournal lets files of any size have a journal.
func withJournal(t *testing.T) {
	was := journalFrom
	journalFrom = 1
	t.Cleanup(func() { journalFrom = was })
}

func addTurn(t *testing.T, m *Memory, i int) {
	t.Helper()
	id := fmt.Sprint(i)
	now := core.Now()
	if err := errors.Join(
		m.CreateSession(t.Context(), &core.Session{ID: "ses_" + id, Title: "Conversation " + id, CreatedAt: now}),
		m.CreateTask(t.Context(), &core.Task{ID: "tsk_" + id, SessionID: "ses_" + id, State: core.TaskCompleted, Input: strings.Repeat("words ", 50), CreatedAt: now}),
		m.AppendEvent(t.Context(), &core.Event{TaskID: "tsk_" + id, SessionID: "ses_" + id, Type: "task.completed", At: now})); err != nil {
		t.Fatal(err)
	}
}

func save(t *testing.T, m *Memory) {
	t.Helper()
	if err := m.Save(); err != nil {
		t.Fatal(err)
	}
}

// records is all that a state file with its journal says, in a fixed order.
func records(t *testing.T, dir string) string {
	t.Helper()
	snap, _, err := readSnapshot(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	all := map[string]any{"seq": snap.EventSeq}
	add := func(kind, id string, r any) { all[kind+id] = r }
	for _, r := range snap.Agents {
		add("agent ", r.ID, r)
	}
	for _, r := range snap.Sessions {
		add("session ", r.ID, r)
	}
	for _, r := range snap.Tasks {
		add("task ", r.ID, r)
	}
	for _, r := range snap.Artifacts {
		add("artifact ", r.ID, r)
	}
	for _, r := range snap.Checkpoints {
		add("checkpoint ", r.ID, r)
	}
	for _, r := range snap.WorkflowRuns {
		add("run ", r.ID, r)
	}
	for _, r := range snap.Schedules {
		add("schedule ", r.ID, r)
	}
	b, err := json.MarshalIndent(all, "", " ")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// What a save costs does not grow with the turns before it.
func TestSaveWritesWhatChanged(t *testing.T) {
	was := journalFrom
	journalFrom = 100 << 10
	defer func() { journalFrom = was }()
	dir := t.TempDir()
	m := openJournaled(t, dir)
	state := filepath.Join(dir, "state.json")
	written := func(from, to int) (n int64) {
		var last [2]os.FileInfo
		for i := from; i < to; i++ {
			addTurn(t, m, i)
			save(t, m)
			for k, path := range []string{state, state + ".journal"} {
				fi, err := os.Stat(path)
				if err != nil {
					last[k] = nil
					continue
				}
				switch {
				case k == 0 && (last[k] == nil || !os.SameFile(fi, last[k]) || !fi.ModTime().Equal(last[k].ModTime())):
					n += fi.Size()
				case k == 1 && last[k] != nil && fi.Size() > last[k].Size():
					n += fi.Size() - last[k].Size()
				}
				last[k] = fi
			}
		}
		return n / int64(to-from)
	}
	early := written(0, 200)
	written(200, 1800)
	late := written(1800, 2000)
	fi, err := os.Stat(state)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d bytes for a save at the start, %d after 1,800 turns; the file has %d", early, late, fi.Size())
	if late > fi.Size()/10 {
		t.Errorf("a save writes %d bytes, the file has %d", late, fi.Size())
	}
}

// The state file and its journal say after every save what the store holds:
// new records, changed ones and deleted ones, also after a kill.
func TestJournalReplay(t *testing.T) {
	withJournal(t)
	dir, plain := t.TempDir(), t.TempDir()
	m := openJournaled(t, dir)
	at := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
	steps := []func() error{
		func() error { return m.CreateAgent(t.Context(), &core.Agent{ID: "agt_1", Name: "one", Version: 1}) },
		func() error { addTurn(t, m, 1); addTurn(t, m, 2); addTurn(t, m, 3); return nil },
		func() error {
			a, _ := m.GetAgent(t.Context(), "agt_1")
			a.Name = "other"
			return m.UpdateAgent(t.Context(), a, a.Version)
		},
		func() error { return m.PutArtifact(t.Context(), &core.Artifact{ID: "art_1", TaskID: "tsk_1"}) },
		func() error {
			return m.PutCheckpoint(t.Context(), &core.Checkpoint{ID: "ckp_1", TaskID: "tsk_1", SessionID: "ses_1"})
		},
		func() error { _, err := m.PurgeSession(t.Context(), "ses_2"); return err },
		func() error {
			return m.AppendEvent(t.Context(), &core.Event{TaskID: "tsk_3", SessionID: "ses_3", Type: "note", At: core.Now()})
		},
		func() error {
			return m.CreateSchedule(t.Context(), &core.Schedule{ID: "sch_1", Status: core.ScheduleActive, NextAt: &at})
		},
		func() error { return m.DeleteAgent(t.Context(), "agt_1") },
		func() error { return m.DeleteSchedule(t.Context(), "sch_1") },
	}
	journals := 0
	for i, step := range steps {
		if err := step(); err != nil {
			t.Fatalf("step %d: %v", i, err)
		}
		m.saved = "" // events alone change nothing that a save looks at
		save(t, m)
		if _, err := os.Stat(filepath.Join(dir, "state.json.journal")); err == nil {
			journals++
		}
		// The same store written whole.
		whole := &Memory{path: filepath.Join(plain, "state.json"), logs: m.logs, agents: m.agents, sessions: m.sessions, tasks: map[string]*core.Task{},
			eventSeq: m.eventSeq, artifacts: m.artifacts, checkpoints: m.checkpoints, workflowRuns: m.workflowRuns, schedules: m.schedules, eventsByTask: map[string][]*core.Event{}}
		all, err := m.ListTasks(t.Context(), TaskFilter{})
		if err != nil {
			t.Fatal(err)
		}
		for _, one := range all {
			whole.tasks[one.ID] = one
		}
		save(t, whole)
		if got, want := records(t, dir), records(t, plain); got != want {
			t.Fatalf("after step %d: %s\nwant %s", i, got, want)
		}
	}
	if b, err := os.ReadFile(filepath.Join(dir, "state.json")); err != nil || bytes.Contains(b, []byte("ses_2")) {
		t.Errorf("a deleted conversation is still in the file: %v", err)
	}
	if journals < 3 {
		t.Errorf("only %d saves used the journal", journals)
	}
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "state.json.journal")); err == nil {
		t.Error("a closed store leaves a journal, which older versions do not read")
	}
}

// A journal that a crash cut off, that belongs to another state file or that is
// damaged.
func TestOddJournals(t *testing.T) {
	withJournal(t)
	dir := t.TempDir()
	m := openJournaled(t, dir)
	for i := range 20 {
		addTurn(t, m, i)
	}
	save(t, m)
	addTurn(t, m, 20)
	save(t, m)
	before := records(t, dir)
	addTurn(t, m, 21)
	save(t, m)
	after := records(t, dir)
	state, journal := filepath.Join(dir, "state.json"), filepath.Join(dir, "state.json.journal")
	data, err := os.ReadFile(journal)
	if err != nil || before == after {
		t.Fatalf("no journal: %v", err)
	}
	put := func(b []byte) {
		t.Helper()
		if err := os.WriteFile(journal, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	put(data[:len(data)-10])
	if records(t, dir) != before {
		t.Error("a line cut off by a crash takes others with it, or counts")
	}
	lines := bytes.SplitAfter(data, []byte("\n"))
	put(bytes.Replace(data, lines[1], []byte("{odd\n"), 1))
	if _, err := OpenMemoryFile(state); !errors.Is(err, ErrDamaged) || !strings.Contains(err.Error(), "new-state") {
		t.Errorf("damaged: %v", err)
	}
	aside, err := SetDamagedAside(state)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{aside, aside + ".journal"} {
		if _, err := os.Stat(p); err != nil {
			t.Error(err)
		}
	}
	// A first line that no journal has, or that another version wrote.
	whole, err := os.ReadFile(aside)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(state, whole, 0o600); err != nil {
		t.Fatal(err)
	}
	for head, want := range map[string]string{
		"{odd\n": "damaged", "{}\n": "damaged", "\n": "damaged",
		`{"version":9,"base":"2026-12-28T10:00:00Z"}` + "\n": "newer onlybash",
	} {
		bad := append([]byte(head), bytes.Join(lines[1:], nil)...)
		put(bad)
		if _, err := OpenMemoryFile(state); err == nil || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), "nothing was changed") {
			t.Errorf("first line %q: %v", head, err)
		}
		if _, _, err := FoldJournal(state); err == nil {
			t.Errorf("first line %q: folded", head)
		}
		now, _ := os.ReadFile(journal)
		if b, _ := os.ReadFile(state); !bytes.Equal(b, whole) || !bytes.Equal(now, bad) {
			t.Errorf("first line %q: the files changed", head)
		}
	}
}

// The journal of another state file is kept under another name, never used or
// deleted without a word.
func TestJournalOfAnotherFile(t *testing.T) {
	withJournal(t)
	for name, change := range map[string]func(state string) error{
		"an older version wrote the file": func(state string) error {
			b, err := os.ReadFile(state)
			b = bytes.Replace(b, []byte(`"saved_at":"2`), []byte(`"saved_at":"3`), 1)
			return errors.Join(err, os.WriteFile(state, b, 0o600))
		},
		"the file is gone": os.Remove,
	} {
		t.Run(name, func(t *testing.T) {
			for what, open := range map[string]func(state string) (string, error){
				"start": func(state string) (string, error) {
					m, err := OpenMemoryFile(state)
					if err != nil {
						return "", err
					}
					if s, _ := m.GetSession(t.Context(), "ses_2"); s != nil {
						t.Error("the journal of another state file counts")
					}
					return m.KeptJournal(), nil
				},
				"update": func(state string) (string, error) {
					_, kept, err := FoldJournal(state)
					return kept, err
				},
			} {
				dir := t.TempDir()
				state := filepath.Join(dir, "state.json")
				m := openJournaled(t, dir)
				addTurn(t, m, 1)
				save(t, m)
				addTurn(t, m, 2)
				save(t, m)
				was, err := os.ReadFile(state + ".journal")
				if err != nil {
					t.Fatal(err)
				}
				if err := change(state); err != nil {
					t.Fatal(err)
				}
				kept, err := open(state)
				if err != nil {
					t.Fatalf("%s: %v", what, err)
				}
				if b, err := os.ReadFile(kept); err != nil || !bytes.Equal(b, was) {
					t.Errorf("%s: %v", what, err)
				}
				if got := KeptJournals(state); len(got) != 1 || got[0] != kept {
					t.Errorf("%s: %v, not %s", what, got, kept)
				}
				if _, err := os.Stat(state + ".journal"); err == nil {
					t.Errorf("%s: it is still there", what)
				}
			}
		})
	}
}

// checkKilled looks at what a daemon that is killed leaves in dir, which has to
// be one of want, for this version, for `onlybash update` and for older ones,
// which read a file that is marked 1 and know no journal.
func checkKilled(t *testing.T, dir, what string, want ...string) {
	t.Helper()
	state := filepath.Join(dir, "state.json")
	b, err := os.ReadFile(state)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(state + ".journal")
	if err == nil && fi.Size() > 0 && !bytes.HasPrefix(b, []byte(`{"version":2,`)) {
		t.Errorf("%s: a journal beside a file that older versions read", what)
	}
	got := records(t, dir)
	if !slices.Contains(want, got) {
		t.Errorf("%s: %s\nwant one of %s", what, got, want)
	}
	if _, kept, err := FoldJournal(state); err != nil || kept != "" {
		t.Errorf("%s: fold: %q %v", what, kept, err)
	}
	b, err = os.ReadFile(state)
	if _, gone := os.Stat(state + ".journal"); err != nil || gone == nil || !bytes.HasPrefix(b, []byte(`{"version":1,`)) {
		t.Errorf("%s: folded, but not for older versions: %.20s %v", what, b, err)
	}
	if now := records(t, dir); now != got {
		t.Errorf("%s: folding changed %s\nto %s", what, got, now)
	}
}

func copyState(t *testing.T, from string) (dir string) {
	t.Helper()
	dir = t.TempDir()
	for _, name := range []string{"state.json", "state.json.journal"} {
		b, err := os.ReadFile(filepath.Join(from, name))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err := errors.Join(err, os.WriteFile(filepath.Join(dir, name), b, 0o600)); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// A kill at any step of a save loses at most that save, and an older version
// never reads a file without what is in its journal: it would bring back a
// permission mode, a schedule or a conversation.
func TestKillAtEveryStep(t *testing.T) {
	withJournal(t)
	dir := t.TempDir()
	m := openJournaled(t, dir)
	var shots []string
	stateStep = func() { shots = append(shots, copyState(t, dir)) }
	defer func() { stateStep = func() {} }()
	at := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
	mode := func(to string) func() error {
		return func() error {
			s, err := m.GetSession(t.Context(), "ses_1")
			if err != nil {
				return err
			}
			s.Title = "mode " + to
			return m.UpdateSession(t.Context(), s, s.Version)
		}
	}
	filler := func() error { // makes the journal longer than the file
		s, err := m.GetSession(t.Context(), "ses_1")
		if err != nil {
			return err
		}
		s.Title = strings.Repeat("long ", 400)
		return m.UpdateSession(t.Context(), s, s.Version)
	}
	steps := []func() error{
		func() error { addTurn(t, m, 1); return nil }, // begin
		mode("bypassPermissions"),
		mode("manual"),
		func() error {
			return m.CreateSchedule(t.Context(), &core.Schedule{ID: "sch_1", Status: core.ScheduleActive, NextAt: &at})
		},
		func() error { return m.DeleteSchedule(t.Context(), "sch_1") },
		filler, filler, filler, // whole again, with a new journal
		func() error { addTurn(t, m, 2); return nil },
		func() error { _, err := m.PurgeSession(t.Context(), "ses_2"); return err },
		func() error { addTurn(t, m, 3); return nil },
		m.Close, // whole, without a journal
	}
	before, cuts, wholes := "", 0, 0
	for i, step := range steps {
		last := copyState(t, dir)
		if err := step(); err != nil {
			t.Fatalf("step %d: %v", i, err)
		}
		save(t, m)
		after := records(t, dir)
		for k, shot := range shots {
			checkedJournal, _ := os.ReadFile(filepath.Join(shot, "state.json.journal"))
			state, _ := os.ReadFile(filepath.Join(shot, "state.json"))
			old, _ := os.ReadFile(filepath.Join(last, "state.json"))
			was, _ := os.ReadFile(filepath.Join(last, "state.json.journal"))
			if bytes.Equal(state, old) && len(checkedJournal) > len(was) {
				for n := len(was); n < len(checkedJournal); n += 13 { // cut off in the middle
					cut := copyState(t, last)
					if err := os.WriteFile(filepath.Join(cut, "state.json.journal"), checkedJournal[:n], 0o600); err != nil {
						t.Fatal(err)
					}
					checkKilled(t, cut, fmt.Sprintf("step %d, %d bytes of the journal", i, n), before)
					cuts++
				}
			} else {
				wholes++
			}
			checkKilled(t, shot, fmt.Sprintf("step %d, kill %d", i, k), before, after)
		}
		shots, before = nil, after
	}
	if cuts < 50 || wholes < 6 {
		t.Errorf("only %d cuts and %d whole files were looked at", cuts, wholes)
	}
	b, err := os.ReadFile(filepath.Join(dir, "state.json"))
	if err != nil || !bytes.HasPrefix(b, []byte(`{"version":1,`)) {
		t.Errorf("a closed store leaves %.20s %v", b, err)
	}
}

// Without room for the whole file, the old one and its journal stay as they
// were.
func TestNoRoomForTheWholeFile(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a folder that cannot be written to")
	}
	withJournal(t)
	dir := t.TempDir()
	m := openJournaled(t, dir)
	addTurn(t, m, 1)
	save(t, m)
	addTurn(t, m, 2)
	save(t, m)
	before := records(t, dir)
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o700)
	if _, err := m.PurgeSession(t.Context(), "ses_2"); err != nil {
		t.Fatal(err)
	}
	if err := m.Save(); err == nil {
		t.Error("no error")
	}
	if _, _, err := FoldJournal(filepath.Join(dir, "state.json")); err == nil {
		t.Error("folded without room")
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	checkKilled(t, copyState(t, dir), "no room", before)
	save(t, m)
	if got := records(t, dir); strings.Contains(got, "ses_2") {
		t.Error("with room again the deleted conversation is still there")
	}
}

// When the journal cannot be written the state file is, whole.
func TestJournalThatCannotBeWritten(t *testing.T) {
	withJournal(t)
	dir := t.TempDir()
	m := openJournaled(t, dir)
	for i := range 5 {
		addTurn(t, m, i)
	}
	save(t, m)
	if err := os.MkdirAll(filepath.Join(dir, "state.json.journal", "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	addTurn(t, m, 5)
	save(t, m)
	b, err := os.ReadFile(filepath.Join(dir, "state.json"))
	if err != nil || !bytes.Contains(b, []byte("ses_5")) {
		t.Errorf("the new conversation is not saved: %v", err)
	}
}
