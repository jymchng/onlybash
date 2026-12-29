package store

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

func fillStore(t *testing.T, m *Memory, ids ...string) {
	t.Helper()
	ctx := context.Background()
	for _, id := range ids {
		must(t, m.CreateSession(ctx, &core.Session{ID: "ses_" + id, Status: core.SessionStopped, Version: 1}))
		must(t, m.CreateTask(ctx, &core.Task{ID: "tsk_" + id, SessionID: "ses_" + id, State: core.TaskCompleted, Input: `a "sessions":[ in ` + id, Version: 1}))
	}
}

// Card #493: the last good copy costs no second file while it is the newest one,
// and never keeps what a person deleted.
func TestTheLastGoodCopy(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "state.json")
	m, err := OpenMemoryFile(path)
	must(t, err)
	fillStore(t, m, "a", "b")
	must(t, m.Save())
	same := func() bool {
		a, err := os.Stat(path)
		must(t, err)
		b, err := os.Stat(goodPath(path))
		must(t, err)
		return os.SameFile(a, b)
	}
	if !same() {
		t.Error("another file")
	}
	fillStore(t, m, "c")
	must(t, m.Save())
	if b, _ := os.ReadFile(goodPath(path)); same() || strings.Contains(string(b), "ses_c") || !strings.Contains(string(b), "ses_b") {
		t.Error("the copy follows each save")
	}
	if _, err := m.PurgeSession(t.Context(), "ses_a"); err != nil {
		t.Fatal(err)
	}
	must(t, m.Save())
	if b, _ := os.ReadFile(goodPath(path)); strings.Contains(string(b), "ses_a") || !strings.Contains(string(b), "ses_c") {
		t.Error("the copy keeps a deleted conversation")
	}
	// Opened again, the file is a good one.
	fillStore(t, m, "d")
	must(t, m.Close())
	if !same() {
		t.Error("the stop keeps no copy")
	}
	must(t, os.Remove(goodPath(path)))
	_, err = OpenMemoryFile(path)
	if must(t, err); !same() {
		t.Error("the start keeps no copy")
	}
}

// At whatever byte a state file ends, the records before that come back, with
// what its journal says, and a kill before the first save changes nothing.
func TestRebuildOfACutFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	m, err := OpenMemoryFile(path)
	must(t, err)
	fillStore(t, m, "a", "b", "c")
	must(t, m.Save())
	whole, err := os.ReadFile(path)
	must(t, err)
	var snap memorySnapshot
	must(t, json.Unmarshal(whole, &snap))
	base, _ := json.Marshal(snap.SavedAt)
	must(t, os.Remove(goodPath(path)))
	b, _ := json.Marshal(map[string]any{"tasks": []*core.Task{{ID: "tsk_a", SessionID: "ses_a", State: core.TaskCompleted, Input: "newer", Version: 2}}})
	journal := `{"version":1,"base":` + string(base) + "}\n" + string(b) + "\nnot a line\n"
	must(t, os.MkdirAll(filepath.Join(dir, "sessions", "ses_a"), 0o700))
	for cut := 0; cut < len(whole); cut += 7 {
		must(t, os.WriteFile(path, whole[:cut], 0o600))
		must(t, os.WriteFile(journalPath(path), []byte(journal), 0o600))
		var kept string
		for range 2 { // the first is killed before it saves
			m, r, err := RebuildMemoryFile(path, filepath.Join(dir, "sessions"), 0)
			if err != nil {
				t.Fatal(cut, err)
			}
			if kept != "" && kept != r.Kept {
				t.Fatalf("%d: kept twice: %s and %s", cut, kept, r.Kept)
			}
			kept = r.Kept
			if got, _ := os.ReadFile(path); string(got) != string(whole[:cut]) {
				t.Fatalf("%d: changed before it is saved", cut)
			}
			x, err := m.GetTask(t.Context(), "tsk_a")
			if err != nil || x.Input != "newer" {
				t.Fatalf("%d: the journal does not count: %+v %v", cut, x, err)
			}
			for _, id := range []string{"b", "c"} {
				_, err := m.GetTask(t.Context(), "tsk_"+id)
				if there := strings.Contains(string(whole[:cut]), `"task_id":"tsk_`+id) && json.Valid(recordAt(whole[:cut], "tsk_"+id)); there != (err == nil) {
					t.Fatalf("%d: tsk_%s: %v, in the file: %v", cut, id, err, there)
				}
			}
			if kept != "" {
				defer os.Remove(kept)
			}
			if x != nil && kept == r.Kept && cut%2 == 0 {
				must(t, m.Save())
				if HasJournal(path) {
					t.Fatalf("%d: the journal stays", cut)
				}
				if _, err := OpenMemoryFile(path); err != nil {
					t.Fatal(cut, err)
				}
				break
			}
		}
		must(t, os.Remove(kept))
		_ = os.Remove(journalPath(kept))
		_ = os.Remove(goodPath(path))
	}
}

func recordAt(b []byte, id string) []byte {
	i := strings.Index(string(b), `{"task_id":"`+id)
	if i < 0 {
		return nil
	}
	var raw json.RawMessage
	_ = json.NewDecoder(strings.NewReader(string(b[i:]))).Decode(&raw)
	return raw
}
