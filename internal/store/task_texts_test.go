package store

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
)

// longTask is finished, with a prompt and an answer that are its own.
func longTask(i, size int) *core.Task {
	return &core.Task{ID: fmt.Sprintf("tsk_%05d", i), SessionID: fmt.Sprintf("ses_%d", i/10), AgentID: "agt_1", State: core.TaskCompleted, Version: 1,
		IdempotencyKey: fmt.Sprintf("key_%d", i), CreatedAt: time.Unix(1700000000+int64(i), 0).UTC(),
		Input: fmt.Sprintf("prompt %d ", i) + strings.Repeat(`"é<`, size/8), Result: fmt.Sprintf("answer %d ", i) + strings.Repeat("word ", size/10)}
}

func openTexts(t *testing.T, dir string) *Memory {
	t.Helper()
	m, err := OpenMemoryFileWithSessionLogs(filepath.Join(dir, "daemon", "state.json"), filepath.Join(dir, "sessions"), 0)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func saveNow(t *testing.T, m *Memory) {
	t.Helper()
	if err := m.Save(); err != nil {
		t.Fatal(err)
	}
}

func hasText(t *testing.T, m *Memory, i, size int) {
	t.Helper()
	want := longTask(i, size)
	got, err := m.GetTask(context.Background(), want.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Input != want.Input || got.Result != want.Result {
		t.Fatalf("task %d says %.30q, %.30q", i, got.Input, got.Result)
	}
}

func heldBytes(m *Memory) int {
	runtime.GC()
	runtime.GC()
	var s runtime.MemStats
	runtime.ReadMemStats(&s)
	runtime.KeepAlive(m)
	return int(s.HeapAlloc)
}

// The texts of finished tasks do not stay in memory, whatever the store did last,
// and can all be read.
func TestTheTextsOfFinishedTasksDoNotFillMemory(t *testing.T) {
	ctx, dir := context.Background(), t.TempDir()
	const tasks, size = 4000, 20_000 // 80 MB of texts
	before := heldBytes(nil)
	m := openTexts(t, dir)
	check := func(when string) {
		t.Helper()
		if held := (heldBytes(m) - before) >> 20; held > 40 {
			t.Errorf("%s: the store holds %d MB", when, held)
		}
		for _, i := range []int{0, 1, 999, 2500, tasks - 1} {
			hasText(t, m, i, size)
		}
	}
	for i := range tasks {
		if err := m.CreateTask(ctx, longTask(i, size)); err != nil {
			t.Fatal(err)
		}
		if i%100 == 99 {
			saveNow(t, m)
		}
	}
	check("after many turns")
	list, err := m.ListTasks(ctx, TaskFilter{SessionID: "ses_7"})
	if err != nil || len(list) != 10 || list[3].Result != longTask(73, size).Result {
		t.Fatalf("the list of a conversation: %d tasks, %v", len(list), err)
	}
	if one, err := m.FindTaskByIdempotencyKey(ctx, "key_321"); err != nil || one.Input != longTask(321, size).Input {
		t.Fatalf("by its key: %v", err)
	}

	// A deletion writes the whole file again, with the texts that are only there.
	if _, err := m.PurgeSession(ctx, "ses_3"); err != nil {
		t.Fatal(err)
	}
	saveNow(t, m)
	check("after a deletion")
	raw, err := os.ReadFile(m.path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "prompt 35 ") {
		t.Error("a deleted prompt is still in the state file")
	}
	raw = nil

	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	m = openTexts(t, dir)
	saveNow(t, m)
	check("in the next daemon")
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	// Any version can read the file, which has all.
	var all memorySnapshot
	if raw, err = os.ReadFile(m.path); err == nil {
		err = json.Unmarshal(raw, &all)
	}
	if err != nil || all.Version != snapshotVersion || len(all.Tasks) != tasks-10 {
		t.Fatalf("the file: version %d, %d tasks, %v", all.Version, len(all.Tasks), err)
	}
	for _, task := range all.Tasks {
		var i int
		if _, err := fmt.Sscanf(task.ID, "tsk_%d", &i); err != nil || task.Input != longTask(i, size).Input || task.Result != longTask(i, size).Result {
			t.Fatalf("%s says %.30q in the file (%v)", task.ID, task.Input, err)
		}
	}
}

// fewTexts makes the store keep next to nothing and have a journal from the start.
func fewTexts(t *testing.T) {
	kept, from := keptTexts, journalFrom
	keptTexts, journalFrom = 0, 1
	t.Cleanup(func() { keptTexts, journalFrom = kept, from })
}

func awayNow(m *Memory) int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.texts.away)
}

// A finished task that is changed is whole again, in memory and in the file.
func TestATaskWhoseTextsAreAwayCanBeChanged(t *testing.T) {
	fewTexts(t)
	ctx, dir := context.Background(), t.TempDir()
	m := openTexts(t, dir)
	for i := range 5 {
		if err := m.CreateTask(ctx, longTask(i, 1000)); err != nil {
			t.Fatal(err)
		}
	}
	saveNow(t, m)
	if n := awayNow(m); n != 5 {
		t.Fatalf("%d texts are away, want 5", n)
	}
	for range 3 { // in the journal, in it again, and in a new file
		one, err := m.GetTask(ctx, "tsk_00002")
		if err != nil {
			t.Fatal(err)
		}
		one.Metadata = map[string]string{"seen": fmt.Sprint(one.Version)}
		if err := m.UpdateTask(ctx, one, one.Version); err != nil {
			t.Fatal(err)
		}
		hasText(t, m, 2, 1000)
		saveNow(t, m)
		if n := awayNow(m); n != 5 {
			t.Fatalf("%d texts are away, want 5", n)
		}
		for i := range 5 {
			hasText(t, m, i, 1000)
		}
	}
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	m = openTexts(t, dir)
	defer m.Close()
	one, err := m.GetTask(ctx, "tsk_00002")
	if err != nil || one.Metadata["seen"] != "3" {
		t.Fatalf("%+v %v", one, err)
	}
	hasText(t, m, 2, 1000)
}

// Readers, writers and saves that change the files at the same time.
func TestTextsAreReadWhileTheFilesChange(t *testing.T) {
	t.Run("as here", textsWhileTheFilesChange)
	t.Run("as on Windows", func(t *testing.T) {
		defer func(was bool) { staysOpen = was }(staysOpen)
		staysOpen = false
		textsWhileTheFilesChange(t)
	})
}

func textsWhileTheFilesChange(t *testing.T) {
	fewTexts(t)
	ctx := context.Background()
	m := openTexts(t, t.TempDir())
	defer m.Close()
	for i := range 40 {
		if err := m.CreateTask(ctx, longTask(i, 1000)); err != nil {
			t.Fatal(err)
		}
	}
	saveNow(t, m)
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for r := range 4 {
		wg.Go(func() {
			for i := r; ; i++ {
				select {
				case <-stop:
					return
				default:
				}
				want := longTask(i%30, 1000)
				if got, err := m.GetTask(ctx, want.ID); err != nil || got.Input != want.Input || got.Result != want.Result {
					t.Errorf("%s: %.20q %v", want.ID, got.Input, err)
					return
				}
				list, err := m.ListTasks(ctx, TaskFilter{SessionID: "ses_1"})
				if err != nil || len(list) != 10 {
					t.Errorf("%d tasks, %v", len(list), err)
					return
				}
				for n, got := range list {
					if want := longTask(10+n, 1000); got.Input != want.Input || got.Result != want.Result {
						t.Errorf("%s in the list: %.20q", want.ID, got.Input)
						return
					}
				}
			}
		})
	}
	for n := range 60 {
		one, err := m.GetTask(ctx, fmt.Sprintf("tsk_%05d", 10+n%10))
		if err != nil {
			t.Fatal(err)
		}
		if err := m.UpdateTask(ctx, one, one.Version); err != nil {
			t.Fatal(err)
		}
		if n%20 == 19 {
			if _, err := m.PurgeSession(ctx, "ses_3"); err != nil && n < 20 {
				t.Fatal(err)
			}
		}
		saveNow(t, m)
	}
	close(stop)
	wg.Wait()
	m.texts.openMu.Lock()
	defer m.texts.openMu.Unlock()
	if m.texts.users != 0 || !staysOpen && m.texts.open != [2]*os.File{} {
		t.Errorf("%d still read, open: %v", m.texts.users, m.texts.open)
	}
}

// Somebody removes the state file under a daemon that runs: the next save puts
// all of it back.
func TestTheTextsOutliveARemovedStateFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the files do not stay open there (staysOpen)")
	}
	fewTexts(t)
	ctx := context.Background()
	m := openTexts(t, t.TempDir())
	defer m.Close()
	for i := range 20 {
		if err := m.CreateTask(ctx, longTask(i, 1000)); err != nil {
			t.Fatal(err)
		}
	}
	saveNow(t, m)
	if err := os.Remove(m.path); err != nil {
		t.Fatal(err)
	}
	hasText(t, m, 4, 1000)
	if _, err := m.PurgeSession(ctx, "ses_1"); err != nil {
		t.Fatal(err)
	}
	saveNow(t, m)
	raw, err := os.ReadFile(m.path)
	if err != nil || !strings.Contains(string(raw), "answer 4 ") {
		t.Fatalf("the new file lacks the answer (%v)", err)
	}
	hasText(t, m, 4, 1000)
}
