package teamtask

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func must(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func refused(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("got %v, want %q", err, want)
	}
}

// Many agents claim the same tasks at once: each task gets one owner, and who
// comes second hears whose it is.
func TestClaimOnce(t *testing.T) {
	t.Parallel()
	l := New(t.TempDir()).Of("ses_1")
	for i := range 20 {
		_, err := l.Create(fmt.Sprint("job ", i), "", nil)
		must(t, err)
	}
	var mu sync.Mutex
	won := map[string]string{}
	var wg sync.WaitGroup
	for a := range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			me := fmt.Sprint("agent-", a)
			for i := range 20 {
				id := fmt.Sprint(i + 1)
				if _, err := l.Update(id, me, Change{Status: InProgress}); err == nil {
					mu.Lock()
					if won[id] != "" {
						t.Errorf("task %s went to %s and %s", id, won[id], me)
					}
					won[id] = me
					mu.Unlock()
				} else if !strings.Contains(err.Error(), "belongs to agent-") {
					t.Error(err)
				}
			}
		}()
	}
	wg.Wait()
	tasks, err := l.All()
	must(t, err)
	for _, x := range tasks {
		if x.Owner == "" || x.Owner != won[x.ID] {
			t.Errorf("task %s: %q, won by %q", x.ID, x.Owner, won[x.ID])
		}
	}
}

func TestDependencies(t *testing.T) {
	t.Parallel()
	l := New(t.TempDir()).Of("ses_1")
	_, err := l.Create("design", "", nil)
	must(t, err)
	_, err = l.Create("build", "", []string{"1"})
	must(t, err)
	_, err = l.Create("lost", "", []string{"9"})
	refused(t, err, `no task "9"`)
	_, err = l.Update("2", "ann", Change{Status: InProgress})
	refused(t, err, "waits for 1")
	_, err = l.Update("1", "ann", Change{Block: []string{"2"}})
	refused(t, err, "cannot wait")
	ann := "ann"
	_, err = l.Update("2", Lead, Change{Owner: &ann}) // a blocked task may be assigned
	must(t, err)
	_, err = l.Update("1", "bob", Change{Status: InProgress})
	must(t, err)
	_, err = l.Update("1", "bob", Change{Status: Completed})
	must(t, err)
	_, err = l.Update("2", "ann", Change{Status: InProgress})
	must(t, err)
	_, err = l.Update("2", "bob", Change{Status: Completed})
	refused(t, err, "belongs to ann")

	// Who is gone gives back what was not finished.
	for who, want := range map[string]bool{"ann": true, "bob": false} {
		if gave, err := l.Release(who); err != nil || gave != want {
			t.Errorf("%s: %v %v", who, gave, err)
		}
	}
	tasks, _ := l.All()
	if tasks[0].Owner != "bob" || tasks[1].Owner != "" || tasks[1].Status != Pending {
		t.Errorf("%+v", tasks)
	}
	// A deleted task holds nobody up, and its number is not given again.
	_, err = l.Update("1", Lead, Change{Status: Deleted})
	must(t, err)
	made, err := l.Create("again", "", nil)
	must(t, err)
	tasks, _ = l.All()
	if made.ID != "3" || len(tasks) != 2 || len(tasks[0].BlockedBy) != 0 {
		t.Errorf("%+v %+v", made, tasks)
	}
}

func TestKeptOnDisk(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	_, err := New(dir).Of("ses_1").Create("one", "why", nil)
	must(t, err)
	again := New(dir).Of("ses_1")
	tasks, err := again.All()
	must(t, err)
	if len(tasks) != 1 || tasks[0].Subject != "one" || tasks[0].Description != "why" {
		t.Errorf("%+v", tasks)
	}
	// Teams do not see each other's tasks.
	if other, _ := New(dir).Of("ses_2").All(); len(other) != 0 {
		t.Errorf("%+v", other)
	}
	// A damaged file is told of, not replaced.
	path := filepath.Join(dir, "ses_1", "tasks.json")
	must(t, os.WriteFile(path, []byte(`{"tasks":[null]}`), 0o600))
	_, err = New(dir).Of("ses_1").Get("1")
	refused(t, err, "read the task list")
	must(t, os.WriteFile(path, []byte("{"), 0o600))
	_, err = New(dir).Of("ses_1").Create("two", "", nil)
	refused(t, err, "read the task list")
	if data, _ := os.ReadFile(path); string(data) != "{" {
		t.Errorf("the file was replaced: %s", data)
	}
	// What cannot be saved did not happen.
	must(t, os.RemoveAll(filepath.Join(dir, "ses_1")))
	must(t, os.WriteFile(filepath.Join(dir, "ses_1"), nil, 0o600))
	_, err = again.Create("two", "", nil)
	refused(t, err, "save the task list")
	if tasks, _ = again.All(); len(tasks) != 1 {
		t.Errorf("%+v", tasks)
	}
}

// BenchmarkClaim: 64 agents take and finish the tasks of one list of 200.
func BenchmarkClaim(b *testing.B) {
	l := New(b.TempDir()).Of("ses_1")
	for range 200 {
		_, err := l.Create("a task with a subject of common length", strings.Repeat("why ", 50), nil)
		must(b, err)
	}
	b.SetParallelism(64)
	var mu sync.Mutex
	n := 0
	b.RunParallel(func(pb *testing.PB) {
		mu.Lock()
		n++
		me := fmt.Sprint("agent-", n)
		mu.Unlock()
		for i := 0; pb.Next(); i++ {
			id := fmt.Sprint(i%200 + 1)
			if _, err := l.Update(id, me, Change{Status: InProgress}); err == nil {
				none := ""
				_, _ = l.Update(id, me, Change{Status: Pending, Owner: &none})
			}
		}
	})
}

// BenchmarkTeams: 100 teams change a list of their own at once.
func BenchmarkTeams(b *testing.B) {
	lists := New(b.TempDir())
	var teams []string
	for i := range 100 {
		teams = append(teams, fmt.Sprint("ses_", i))
		_, err := lists.Of(teams[i]).Create("job", "", nil)
		must(b, err)
	}
	b.SetParallelism(50)
	b.RunParallel(func(pb *testing.PB) {
		for i := 0; pb.Next(); i++ {
			_, err := lists.Of(teams[i%len(teams)]).Update("1", Lead, Change{Subject: "job"})
			if err != nil {
				b.Error(err)
			}
		}
	})
}
